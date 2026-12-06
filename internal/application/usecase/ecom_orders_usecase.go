package usecase

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/midtrans"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type EcomOrdersService struct {
	DB       *gorm.DB
	Log      *zerolog.Logger
	Cfg      *config.Config
	Midtrans *midtrans.Client
	Admin    *EcomAdminOrdersService // untuk reuse SendOrderStatusEmail
}

func NewEcomOrdersService(ctx context.Context, db *gorm.DB) *EcomOrdersService {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	cfg := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	return &EcomOrdersService{
		DB:       db,
		Log:      logger,
		Cfg:      cfg,
		Midtrans: midtrans.NewClient(cfg.MidtransServerKey, cfg.MidtransSignatureKey, cfg.MidtransIsProd),
		Admin:    NewEcomAdminOrdersService(ctx, db),
	}
}

// isStubToken — penanda yang dipakai saat Midtrans belum dikonfigurasi.
// Pesanan dengan nilai ini dianggap mode manual: FE tidak menampilkan
// tombol "Bayar Sekarang" untuknya.
//
// Pembangun URL Snap dari token sengaja tidak ada: redirect_url datang
// langsung dari Midtrans dan disimpan apa adanya di payment_url. Menyusun
// URL sendiri berarti menebak format halaman Snap, dan tebakan itu diam-diam
// salah begitu Midtrans mengganti versinya.
func isStubToken(t string) bool {
	return len(t) >= 5 && t[:5] == "stub-"
}

func (s *EcomOrdersService) List(userID string) ([]dto.CustomerOrderListItem, *dto.ApiError) {
	var orders []entity.Order
	if err := s.DB.Preload("Items").
		Where("ecom_user_id = ? AND deleted_at IS NULL", userID).
		Order("created_at DESC").
		Find(&orders).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to fetch orders"}
	}

	// Self-heal pending_payment orders — ping PG untuk yang recent (< 24 jam,
	// cegah ping expired trx). Cap 5 per request supaya list load tidak lambat
	// kalau customer punya banyak order pending (rare). Serial call di
	// goroutine paralel tidak perlu — 5-order latency masih < 5s worst case.
	pendingCount := 0
	for i := range orders {
		if orders[i].EcomStatus == nil || *orders[i].EcomStatus != "pending_payment" {
			continue
		}
		if time.Since(orders[i].CreatedAt) > 24*time.Hour {
			continue
		}
		s.syncPaymentStatusFromGateway(&orders[i])
		pendingCount++
		if pendingCount >= 5 {
			break
		}
	}

	out := make([]dto.CustomerOrderListItem, 0, len(orders))
	for _, o := range orders {
		ecomStatus := ""
		if o.EcomStatus != nil {
			ecomStatus = *o.EcomStatus
		}
		firstItem := ""
		if len(o.Items) > 0 {
			firstItem = o.Items[0].Name
		}
		row := dto.CustomerOrderListItem{
			ID:         o.ID,
			Total:      o.Total,
			EcomStatus: ecomStatus,
			ItemCount:  len(o.Items),
			FirstItem:  firstItem,
			CreatedAt:  o.CreatedAt.Format(time.RFC3339),
			StoreName:  NamaToko(s.DB, TempatDariOrderSource(o.OrderSource)),
		}
		if o.CheckoutGroupID != nil && *o.CheckoutGroupID != "" {
			row.CheckoutGroupID = *o.CheckoutGroupID
		}
		if o.PaymentPaidAt != nil {
			s := o.PaymentPaidAt.Format(time.RFC3339)
			row.PaymentPaidAt = &s
		}
		out = append(out, row)
	}
	return out, nil
}

// CancelPending — customer batalkan sendiri order yang masih pending_payment
// (belum bayar). Marketplace pattern: cegah customer harus WA admin kalau
// ganti pikiran sebelum bayar. Restore stok yang di-reserve saat
// CreateOrder. Post-paid orders TIDAK bisa cancel via endpoint ini (admin
// yang handle refund flow terpisah).
func (s *EcomOrdersService) CancelPending(userID, orderID string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	var order entity.Order
	if err := s.DB.Preload("Items").
		Where("id = ? AND ecom_user_id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID, userID).
		First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Pesanan tidak ditemukan"}
	}
	current := ""
	if order.EcomStatus != nil {
		current = *order.EcomStatus
	}
	if current != "pending_payment" {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrBadRequest,
			Message:    "Pesanan tidak bisa dibatalkan karena sudah " + current,
		}
	}

	tx := s.DB.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Kembalikan stok yang di-reserve saat checkout. Sejak migration 000073
	// pool-nya sama dengan stok toko, jadi barangnya langsung bisa dijual
	// kasir lagi — dan pergerakannya dicatat supaya tidak muncul sebagai
	// "stok naik sendiri" di tab Pergerakan Stok.
	for _, it := range order.Items {
		if it.ProductID == "" {
			continue
		}
		if err := tx.Model(&entity.Product{}).Where("id = ?", it.ProductID).
			Update("stock", gorm.Expr("stock + ?", it.Quantity)).Error; err != nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal restore stok"}
		}
		if err := tx.Create(&entity.StockMovement{
			ID:        uuid.New().String(),
			ProductID: it.ProductID,
			Type:      "in",
			Quantity:  it.Quantity,
			UnitType:  "individual",
			Location:  TempatProduk(tx, it.ProductID),
			UnitPrice: it.UnitPrice,
			Reason:    "cancel",
			Note:      fmt.Sprintf("Pesanan online dibatalkan customer (Order #%s)", orderID[:8]),
			CreatedBy: userID,
		}).Error; err != nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal catat pergerakan stok"}
		}
	}
	updates := map[string]interface{}{
		"ecom_status": "cancelled",
		"status":      "cancelled",
	}
	if err := tx.Model(&entity.Order{}).Where("id = ?", orderID).Updates(updates).Error; err != nil {
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal simpan pembatalan"}
	}
	if err := tx.Commit().Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal commit"}
	}
	s.Log.Info().Str("order_id", orderID).Str("user_id", userID).Msg("customer cancelled pending order")
	return s.GetDetail(userID, orderID)
}

// SubmitPaymentProof — customer melampirkan bukti transfer ke pesanannya.
// Berkasnya sendiri sudah di-upload lewat POST /upload?type=payment-proof;
// fungsi ini cuma menautkan URL-nya ke order setelah memastikan pemiliknya.
//
// Hanya untuk pesanan yang masih `pending_payment`. Boleh di-upload ulang
// (mis. salah foto) selama belum dikonfirmasi admin — URL lama ditimpa.
// Status TIDAK otomatis jadi `paid`: yang memutuskan uang sudah masuk tetap
// Bu Santi setelah mencocokkan dengan mutasi rekening.
func (s *EcomOrdersService) SubmitPaymentProof(userID, orderID, proofURL string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	proofURL = strings.TrimSpace(proofURL)
	if proofURL == "" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Bukti transfer belum dipilih"}
	}
	// Terima hanya path internal hasil endpoint upload kita. Tanpa ini,
	// customer bisa menautkan URL mana pun — termasuk gambar dari situs lain
	// yang isinya bisa berubah setelah admin memeriksanya.
	if !strings.HasPrefix(proofURL, "/storage/payment-proof/") {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Bukti transfer tidak sah"}
	}

	var order entity.Order
	if err := s.DB.Where("id = ? AND ecom_user_id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID, userID).
		First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Pesanan tidak ditemukan"}
	}
	current := ""
	if order.EcomStatus != nil {
		current = *order.EcomStatus
	}
	if current != "pending_payment" {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrBadRequest,
			Message:    "Pesanan ini sudah tidak menunggu pembayaran",
		}
	}

	// Satu transfer menutup SEMUA pesanan dari satu kali checkout: keranjang
	// berisi dua toko menghasilkan dua pesanan, tapi customer hanya mentransfer
	// sekali. Jadi buktinya ditautkan ke seluruh grup — kalau hanya ke satu
	// pesanan, pesanan satunya terlihat belum dibayar dan akan dibatalkan cron
	// expire-unpaid padahal uangnya sudah masuk.
	//
	// Pesanan grup yang sudah tidak `pending_payment` tidak ikut ditimpa:
	// bukti baru tidak boleh mengubah apa yang sudah dikonfirmasi admin.
	q := s.DB.Model(&entity.Order{}).Where("ecom_status = ?", "pending_payment")
	if order.CheckoutGroupID != nil && *order.CheckoutGroupID != "" {
		q = q.Where("checkout_group_id = ? AND ecom_user_id = ?", *order.CheckoutGroupID, userID)
	} else {
		q = q.Where("id = ?", orderID)
	}
	if err := q.Update("payment_proof", proofURL).Error; err != nil {
		s.Log.Error().Err(err).Str("order_id", orderID).Msg("gagal simpan bukti transfer")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal menyimpan bukti transfer"}
	}
	s.Log.Info().Str("order_id", orderID).Str("user_id", userID).Msg("customer mengirim bukti transfer")
	// Kasir/admin cabang yang memeriksa mutasi lalu mengonfirmasi — tanpa
	// kabar ini, bukti baru ketahuan kalau ada yang kebetulan membuka daftar.
	if s.Admin != nil {
		go KabariKaryawanPesananOnline(s.Admin.Push, s.DB, orderID, "Bukti transfer masuk",
			fmt.Sprintf("#%s · %s. Cek mutasi rekening, lalu konfirmasi.", potongID(orderID), ringkasNominal(order.Total)))
	}
	return s.GetDetail(userID, orderID)
}

// RetryPayment — buat ulang link bayar Midtrans untuk pesanan pending_payment
// yang link-nya sudah kedaluwarsa (24 jam dari CreateOrder).
//
// Statusnya ditanyakan dulu ke Midtrans: kalau ternyata sudah lunas, yang
// dilakukan cuma sinkronisasi, bukan membuat link baru — kalau tidak,
// customer bisa membayar dua kali untuk pesanan yang sama.
func (s *EcomOrdersService) RetryPayment(userID, orderID string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	var order entity.Order
	if err := s.DB.Preload("Items").
		Where("id = ? AND ecom_user_id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID, userID).
		First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Pesanan tidak ditemukan"}
	}
	current := ""
	if order.EcomStatus != nil {
		current = *order.EcomStatus
	}
	if current != "pending_payment" {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrBadRequest,
			Message:    "Retry hanya untuk pesanan menunggu pembayaran",
		}
	}
	if !s.Midtrans.IsConfigured() {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Gateway pembayaran belum siap"}
	}

	// Cek status di Midtrans dulu. Kalau ternyata sudah lunas (webhooknya
	// tidak sampai), tinggal disinkronkan — membuat link baru di keadaan
	// itu berisiko ditagih dua kali.
	statusCtx, statusCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer statusCancel()
	if st, err := s.Midtrans.GetStatus(statusCtx, MidtransOrderID(&order)); err == nil && st != nil &&
		midtrans.Lunas(st.TransactionStatus, st.FraudStatus) {
		s.Log.Info().Str("order_id", orderID).Msg("RetryPayment: Midtrans sudah lunas, sinkronkan saja")
		s.syncPaymentStatusFromGateway(&order)
		return s.GetDetail(userID, orderID)
	}

	// Ambil user info untuk billing.
	var user entity.User
	if err := s.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "User tidak ditemukan"}
	}
	billingName := user.FullName
	billingPhone := user.PhoneNumber
	if order.ShippingAddressSnapshot != nil {
		var snap map[string]interface{}
		if json.Unmarshal([]byte(*order.ShippingAddressSnapshot), &snap) == nil {
			if v, ok := snap["recipient_name"].(string); ok && v != "" {
				billingName = v
			}
			if v, ok := snap["recipient_phone"].(string); ok && v != "" {
				billingPhone = v
			}
		}
	}

	// Satu pembayaran menutup SELURUH grup, jadi link barunya harus senilai
	// grup, bukan pesanan yang kebetulan dibuka. Versi lama memakai
	// `order.Total` — yang pada keranjang dua toko menagih sebagian saja,
	// lalu pesanan satunya menggantung belum bayar dan dihanguskan cron.
	pesananGrup := []entity.Order{order}
	if order.CheckoutGroupID != nil && *order.CheckoutGroupID != "" {
		var g []entity.Order
		if err := s.DB.Preload("Items").
			Where("checkout_group_id = ? AND ecom_user_id = ? AND ecom_status = ? AND deleted_at IS NULL",
				*order.CheckoutGroupID, userID, "pending_payment").
			Find(&g).Error; err == nil && len(g) > 0 {
			pesananGrup = g
		}
	}

	totalGrup := 0.0
	snapItems := make([]midtrans.ItemDetail, 0, 8)
	for i := range pesananGrup {
		o := pesananGrup[i]
		totalGrup += o.Total
		for _, it := range o.Items {
			snapItems = append(snapItems, midtrans.ItemDetail{
				ID:       potongTeks(it.ProductID, 50),
				Name:     potongTeks(it.Name+" x"+strconv.Itoa(it.Quantity), 50),
				Price:    math.Round(it.UnitPrice * float64(it.Quantity)),
				Quantity: 1,
			})
		}
		if o.ShippingCost > 0 {
			snapItems = append(snapItems, midtrans.ItemDetail{
				ID: "shipping", Name: "Ongkir", Price: math.Round(o.ShippingCost), Quantity: 1,
			})
		}
	}
	jumlahBaris := 0.0
	for _, it := range snapItems {
		jumlahBaris += it.Price * float64(it.Quantity)
	}
	if selisih := math.Round(totalGrup) - jumlahBaris; selisih != 0 {
		snapItems = append(snapItems, midtrans.ItemDetail{
			ID: "adjustment", Name: "Penyesuaian", Price: selisih, Quantity: 1,
		})
	}

	// Midtrans menolak order_id yang masih dipakai transaksi aktif, jadi
	// percobaan kedua wajib memakai id baru. Akhirannya dibuang lagi saat
	// webhook masuk (RefPembayaranAsli), supaya pesanannya tetap ketemu.
	//
	// Detik Unix (10 digit), BUKAN "20060102150405" (14 digit): order_id
	// Midtrans dibatasi 50 karakter, dan id kita UUID 36 karakter. 36 + 2 +
	// 14 = 52 akan ditolak "order_id is too long" pada SETIAP retry, sedang
	// 36 + 2 + 10 = 48 masih muat. Diuji langsung ke sandbox 24 Nov 2026:
	// 50 lolos, 51 ditolak.
	retryTrxID := TrxIDPembayaran(&order) + "-r" + strconv.FormatInt(time.Now().Unix(), 10)

	snapResp, err := s.Midtrans.CreateSnapToken(midtrans.SnapRequest{
		TransactionDetails: midtrans.TransactionDetails{
			OrderID:     retryTrxID,
			GrossAmount: math.Round(totalGrup),
		},
		ItemDetails: snapItems,
		CustomerDetails: &midtrans.CustomerDetail{
			FirstName: potongTeks(billingName, 50),
			Email:     user.Email,
			Phone:     potongTeks(billingPhone, 20),
		},
		Expiry: &midtrans.SnapExpiry{
			StartTime: time.Now().Format("2006-01-02 15:04:05 -0700"),
			Unit:      "hour",
			Duration:  24,
		},
	})
	if err != nil {
		s.Log.Error().Err(err).Str("order_id", orderID).Msg("RetryPayment: Midtrans gagal")
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadGateway, Message: "Gagal buat link bayar baru: " + err.Error()}
	}
	if snapResp == nil || snapResp.RedirectURL == "" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadGateway, Message: "Gateway tidak mengirim URL bayar"}
	}

	// payment_reference diisi retryTrxID, bukan token Snap: itu yang dipakai
	// MidtransOrderID untuk menanyakan status transaksi yang sedang hidup.
	newExpired := time.Now().Add(24 * time.Hour)
	updates := map[string]interface{}{
		"payment_url":        snapResp.RedirectURL,
		"payment_reference":  retryTrxID,
		"payment_expired_at": newExpired,
	}
	// Link baru berlaku untuk SELURUH grup — satu pembayaran menutup semua
	// pesanan di dalamnya, jadi menyimpannya cuma di satu pesanan membuat
	// pesanan satunya menampilkan tautan lama yang sudah kedaluwarsa.
	q := s.DB.Model(&entity.Order{})
	if order.CheckoutGroupID != nil && *order.CheckoutGroupID != "" {
		q = q.Where("checkout_group_id = ? AND ecom_user_id = ? AND ecom_status = ?",
			*order.CheckoutGroupID, userID, "pending_payment")
	} else {
		q = q.Where("id = ?", orderID)
	}
	if err := q.Updates(updates).Error; err != nil {
		s.Log.Error().Err(err).Str("order_id", orderID).Msg("RetryPayment: save url failed")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Link bayar dibuat tapi gagal simpan"}
	}
	s.Log.Info().Str("order_id", orderID).Str("retry_trx", retryTrxID).Msg("RetryPayment: URL regenerated")
	return s.GetDetail(userID, orderID)
}

// ConfirmReceived — customer klik "Barang Diterima" di app. Transisi
// shipped|delivered → completed. Cegah customer transisi status yang bukan
// haknya (mis. mark cancelled) dengan hardcode target = "completed" di sini.
//
// Marketplace pattern (Tokopedia/Shopee/Blibli): dana toko dilepas dari escrow
// baru setelah customer konfirmasi. Di kita dana Midtrans langsung masuk
// rekening Bu Santi jadi tidak ada escrow, tapi flow ini masih guna:
//   - Gate review (cuma yang sudah konfirmasi terima yang bisa review)
//   - Confirmation window untuk customer complain sebelum "final"
//   - Audit data akurat: terima ≠ kurir tag delivered
func (s *EcomOrdersService) ConfirmReceived(userID, orderID string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	var order entity.Order
	if err := s.DB.Where("id = ? AND ecom_user_id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID, userID).
		First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order tidak ditemukan"}
	}
	current := ""
	if order.EcomStatus != nil {
		current = *order.EcomStatus
	}
	if current != "shipped" && current != "delivered" {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrBadRequest,
			Message:    "Belum bisa konfirmasi terima — status saat ini: " + current,
		}
	}
	updates := map[string]interface{}{
		"ecom_status": "completed",
		"status":      "completed", // sync POS-side (mirror UpdateStatus admin)
	}
	if err := s.DB.Model(&entity.Order{}).Where("id = ?", orderID).Updates(updates).Error; err != nil {
		s.Log.Error().Err(err).Str("order_id", orderID).Msg("customer confirm received: update failed")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal simpan konfirmasi"}
	}
	s.Log.Info().Str("order_id", orderID).Str("user_id", userID).Str("from", current).Msg("customer confirmed order received")
	// Fire email "pesanan selesai + tulis ulasan" — async, best-effort.
	go s.Admin.SendOrderStatusEmail(orderID, "completed")
	return s.GetDetail(userID, orderID)
}

// syncPaymentStatusFromGateway — best-effort re-sync status dari Midtrans.
//
// Dipanggil tiap customer membuka halaman detail pesanan. Webhook adalah
// jalur utama, tapi ia bisa gagal sampai (server sedang restart, jaringan,
// URL salah), dan akibatnya pesanan yang sudah dibayar tetap tertulis
// "belum bayar" lalu dihanguskan cron 24 jam. Pembacaan ini menambalnya
// pada saat yang paling mungkin diperhatikan: ketika customernya sendiri
// membuka pesanannya.
//
// Hanya untuk pesanan yang masih pending_payment. Kegagalan di sini tidak
// menghalangi tampilan pesanan, sekadar log.
func (s *EcomOrdersService) syncPaymentStatusFromGateway(order *entity.Order) {
	if order.EcomStatus == nil || *order.EcomStatus != "pending_payment" {
		return
	}
	if !s.Midtrans.IsConfigured() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := s.Midtrans.GetStatus(ctx, MidtransOrderID(order))
	if err != nil {
		s.Log.Warn().Err(err).Str("order_id", order.ID).Msg("Sinkronisasi status Midtrans gagal")
		return
	}
	if st == nil || !midtrans.Lunas(st.TransactionStatus, st.FraudStatus) {
		return
	}
	now := time.Now()
	updates := map[string]interface{}{
		"ecom_status":     "paid",
		"status":          "completed",
		"payment_paid_at": now,
	}
	if st.PaymentType != "" {
		updates["payment_channel"] = st.PaymentType
	}
	// Satu pembayaran menutup SEMUA pesanan dalam grupnya. Menandai lunas
	// cuma satu pesanan akan membuat pesanan satunya tetap "belum bayar",
	// lalu dibatalkan cron expire-unpaid padahal uangnya sudah diterima.
	q := s.DB.Model(&entity.Order{}).Where("ecom_status = ?", "pending_payment")
	if order.CheckoutGroupID != nil && *order.CheckoutGroupID != "" {
		q = q.Where("checkout_group_id = ?", *order.CheckoutGroupID)
	} else {
		q = q.Where("id = ?", order.ID)
	}
	if err := q.Updates(updates).Error; err != nil {
		s.Log.Error().Err(err).Str("order_id", order.ID).Msg("Sinkronisasi Midtrans: gagal simpan")
		return
	}
	s.Log.Info().Str("order_id", order.ID).Str("status", st.TransactionStatus).
		Msg("Sinkronisasi Midtrans: pesanan ditandai lunas")
	// Reflect ke local struct supaya response fresh — cegah customer lihat
	// stale "pending_payment" di refresh berikutnya.
	paidStatus := "paid"
	order.EcomStatus = &paidStatus
	order.Status = "completed"
	order.PaymentPaidAt = &now
}

func (s *EcomOrdersService) GetDetail(userID, orderID string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	var order entity.Order
	if err := s.DB.Preload("Items").
		Where("id = ? AND ecom_user_id = ? AND deleted_at IS NULL", orderID, userID).
		First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order tidak ditemukan"}
	}

	// Self-heal: kalau pesanan masih pending_payment, tanyakan statusnya ke
	// Midtrans. Menutup kasus customer sudah bayar tapi webhooknya tidak
	// sampai (browser ditutup, jaringan putus, backend sedang restart).
	s.syncPaymentStatusFromGateway(&order)

	ecomStatus := ""
	if order.EcomStatus != nil {
		ecomStatus = *order.EcomStatus
	}

	detail := &dto.CustomerOrderDetail{
		ID:           order.ID,
		Subtotal:     order.Subtotal,
		ShippingCost: order.ShippingCost,
		Total:        order.Total,
		EcomStatus:   ecomStatus,
		CreatedAt:    order.CreatedAt.Format(time.RFC3339),
	}
	if order.EcomDeliveredAt != nil {
		dstr := order.EcomDeliveredAt.Format(time.RFC3339)
		detail.EcomDeliveredAt = &dstr
	}

	// Items
	for _, it := range order.Items {
		detail.Items = append(detail.Items, dto.CustomerOrderItemDetail{
			ProductID: it.ProductID,
			Name:      it.Name,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			Subtotal:  it.UnitPrice * float64(it.Quantity),
		})
	}

	// Shipping — prefer *_name (display friendly) untuk FE, fallback ke
	// code kalau kolom baru NULL (order lama pre-migration 000061).
	if order.ShippingCourierName != nil && *order.ShippingCourierName != "" {
		detail.Shipping.Courier = *order.ShippingCourierName
	} else if order.ShippingCourier != nil {
		detail.Shipping.Courier = *order.ShippingCourier
	}
	if order.ShippingServiceName != nil && *order.ShippingServiceName != "" {
		detail.Shipping.ServiceName = *order.ShippingServiceName
	} else if order.ShippingService != nil {
		detail.Shipping.ServiceName = *order.ShippingService
	}
	if order.ShippingETD != nil {
		detail.Shipping.ETD = *order.ShippingETD
	}
	if order.ShippingAWB != nil {
		detail.Shipping.AWB = *order.ShippingAWB
	}
	if order.ShippingTrackingURL != nil {
		detail.Shipping.TrackingURL = *order.ShippingTrackingURL
	}
	if order.BiteshipOrderID != nil {
		detail.Shipping.BiteshipOrderID = *order.BiteshipOrderID
	}

	// Address snapshot (decode JSON)
	if order.ShippingAddressSnapshot != nil {
		var snap map[string]interface{}
		if err := json.Unmarshal([]byte(*order.ShippingAddressSnapshot), &snap); err == nil {
			get := func(k string) string {
				if v, ok := snap[k].(string); ok {
					return v
				}
				return ""
			}
			detail.Shipping.Address.Label = get("label")
			detail.Shipping.Address.RecipientName = get("recipient_name")
			detail.Shipping.Address.RecipientPhone = get("recipient_phone")
			detail.Shipping.Address.StreetAddress = get("street_address")
			detail.Shipping.Address.Subdistrict = get("subdistrict")
			detail.Shipping.Address.District = get("district")
			detail.Shipping.Address.City = get("city")
			detail.Shipping.Address.Province = get("province")
			detail.Shipping.Address.Zipcode = get("zipcode")
			detail.Shipping.Address.Notes = get("notes")
		}
	}

	// Kalau payment_url terisi dan bukan stub, tampil sebagai mode="pg"
	// dengan tautan ke halaman Midtrans. Kalau kosong atau stub, mode
	// manual: customer transfer ke rekening lalu mengunggah bukti.
	if order.PaymentURL != nil && *order.PaymentURL != "" && !isStubToken(*order.PaymentURL) {
		detail.Payment.Mode = "pg"
		detail.Payment.PaymentURL = *order.PaymentURL
	} else {
		detail.Payment.Mode = "manual"
	}
	if order.PaymentChannel != nil {
		detail.Payment.Channel = *order.PaymentChannel
	}
	if order.PaymentChannelCategory != nil {
		detail.Payment.ChannelCategory = *order.PaymentChannelCategory
	}
	if order.PaymentReference != nil {
		detail.Payment.Reference = *order.PaymentReference
	}
	if order.PaymentPaidAt != nil {
		s := order.PaymentPaidAt.Format(time.RFC3339)
		detail.Payment.PaidAt = &s
	}
	if order.PaymentExpiredAt != nil {
		s := order.PaymentExpiredAt.Format(time.RFC3339)
		detail.Payment.ExpiredAt = &s
	}

	IsiInfoGrupCheckout(s.DB, &order, detail)
	IsiInfoAmbil(s.DB, &order, detail)
	IsiRekeningTujuan(s.DB, &order, detail)
	return detail, nil
}
