package usecase

import (
	"context"
	"time"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/domain/repository"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type RefundService struct {
	// Cabang — terisi untuk salinan dari DiCabang (Tahap 2b). Kosong =
	// service tanpa cabang (jalur lama / toko online).
	Cabang      string
	Log         *zerolog.Logger
	DB          *gorm.DB
	Repo        *repository.RefundRepository
	OrderRepo   *repository.OrderRepository
	ProductRepo *repository.ProductRepository
}

func NewRefundService(ctx context.Context, db *gorm.DB) *RefundService {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	return &RefundService{
		Log:         logger,
		DB:          db,
		Repo:        repository.NewRefundRepository(ctx, db),
		OrderRepo:   repository.NewOrderRepository(ctx, db),
		ProductRepo: repository.NewProductRepository(ctx, db),
	}
}

func (s *RefundService) Create(req dto.CreateRefundRequest, userID string) (*dto.RefundResponse, *dto.ApiError) {
	order, err := s.OrderRepo.FindByID(req.OrderID)
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order not found"}
	}

	// Temuan peninjau 5 Des 2026: dulu product_id dari body dipakai apa
	// adanya lewat tx tanpa penyaring, jadi refund pesanan Bekasi bisa
	// menambah stok produk cabang mana pun, berapa pun jumlahnya, tanpa
	// jejak Pergerakan Stok, dan pesanan yang sudah di-refund bisa di-refund
	// lagi. Sekarang: hanya pesanan selesai, hanya barang yang memang ada di
	// pesanan itu, jumlah dibatasi yang terjual, dan setiap pengembalian
	// tercatat sebagai movement reason='refund'.
	if order.Status != "completed" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Hanya pesanan selesai yang bisa di-refund"}
	}
	terjual := map[string]int{} // product_id|unit_type → qty di pesanan
	for _, it := range order.Items {
		if it.ProductID == "" || it.RedeemedWithPoints {
			continue
		}
		ut := it.UnitType
		if ut == "" {
			ut = "individual"
		}
		terjual[it.ProductID+"|"+ut] += it.Quantity
	}

	refund := &entity.Refund{
		ID:        uuid.New().String(),
		OrderID:   req.OrderID,
		Amount:    req.Amount,
		Reason:    req.Reason,
		CreatedBy: userID,
	}

	type kembali struct {
		productID, unitType string
		qty, delta          int
		harga               float64
	}
	var pulih []kembali
	for _, item := range req.Items {
		ut := item.UnitType
		if ut == "" {
			ut = "individual"
		}
		kunci := item.ProductID + "|" + ut
		if item.Quantity <= 0 || item.Quantity > terjual[kunci] {
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest,
				Message: "Barang " + item.Name + " tidak ada di pesanan ini atau jumlahnya melebihi yang terjual"}
		}
		terjual[kunci] -= item.Quantity
		refund.Items = append(refund.Items, entity.RefundItem{
			ID:           uuid.New().String(),
			RefundID:     refund.ID,
			ProductID:    item.ProductID,
			Name:         item.Name,
			Quantity:     item.Quantity,
			UnitType:     ut,
			UnitPrice:    item.UnitPrice,
			RefundAmount: item.RefundAmount,
		})
		delta := item.Quantity
		if ut == "box" {
			if p, err := s.ProductRepo.FindByID(item.ProductID); err == nil && p.QtyPerBox > 0 {
				delta = item.Quantity * p.QtyPerBox
			}
		}
		pulih = append(pulih, kembali{item.ProductID, ut, item.Quantity, delta, item.UnitPrice})
	}

	tx := s.DB.Begin()
	for _, k := range pulih {
		if err := tx.Model(&entity.Product{}).Where("id = ?", k.productID).
			Update("stock", gorm.Expr("stock + ?", k.delta)).Error; err != nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal mengembalikan stok"}
		}
		if err := tx.Create(&entity.StockMovement{
			ID:        uuid.New().String(),
			BranchID:  order.BranchID,
			ProductID: k.productID,
			Type:      "in",
			Quantity:  k.delta,
			UnitType:  k.unitType,
			UnitPrice: k.harga,
			Location:  TempatProduk(tx, k.productID),
			Reason:    "refund",
			Note:      "Refund (Order #" + order.ID + ")",
			CreatedBy: userID,
			CreatedAt: time.Now(),
		}).Error; err != nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal mencatat pergerakan stok"}
		}
	}

	if err := tx.Create(refund).Error; err != nil {
		tx.Rollback()
		s.Log.Error().Err(err).Msg("Failed to create refund")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to create refund"}
	}

	// Update parsial dalam tx yang sama, bukan tx.Save(order): order masih
	// membawa Items/Payments hasil Preload, dan Save akan meng-upsert ulang
	// semuanya (lihat CLAUDE.md "GORM Save + HasMany dalam TX").
	res := tx.Model(&entity.Order{}).Where("id = ? AND status = ?", order.ID, "completed").
		Update("status", "refunded")
	if res.Error != nil {
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to create refund"}
	}
	if res.RowsAffected == 0 { // refund lain untuk pesanan ini keburu masuk
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrConflict, Message: "Pesanan ini sudah di-refund"}
	}

	if err := tx.Commit().Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to create refund"}
	}
	resp := s.toResponse(refund)
	return &resp, nil
}

func (s *RefundService) GetByOrderID(orderID string) ([]dto.RefundResponse, *dto.ApiError) {
	refunds, err := s.Repo.FindByOrderID(orderID)
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to fetch refunds"}
	}

	var result []dto.RefundResponse
	for _, r := range refunds {
		result = append(result, s.toResponse(&r))
	}
	return result, nil
}

func (s *RefundService) toResponse(r *entity.Refund) dto.RefundResponse {
	resp := dto.RefundResponse{
		ID:        r.ID,
		OrderID:   r.OrderID,
		Amount:    r.Amount,
		Reason:    r.Reason,
		CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt.Format(time.RFC3339),
	}

	for _, item := range r.Items {
		resp.Items = append(resp.Items, dto.RefundItemResponse{
			ID:           item.ID,
			ProductID:    item.ProductID,
			Name:         item.Name,
			Quantity:     item.Quantity,
			UnitType:     item.UnitType,
			UnitPrice:    item.UnitPrice,
			RefundAmount: item.RefundAmount,
		})
	}
	return resp
}
