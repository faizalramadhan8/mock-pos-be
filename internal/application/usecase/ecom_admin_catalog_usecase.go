package usecase

import (
	"context"
	"errors"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Katalog produk toko rumah — dibuat dan dikelola dari panel admin rumah.
//
// Sebelum 21 Okt 2026 produk hanya bisa lahir di POS; panel ecom cuma bisa
// mengubah kolom `ecom_*`. Begitu tiap tempat punya katalognya sendiri
// (migration 000075), panel rumah harus bisa membuat produknya sendiri —
// kalau tidak, Bu Santi harus membuat produk rumah di POS lalu produknya
// langsung lenyap dari sana, dan nama atau harganya tidak bisa diubah lagi
// dari mana pun.
//
// Logika pembuatan/pengubahannya SENGAJA memakai ProductService yang sama
// dengan POS. Menyalinnya berarti dua tempat yang harus diingat setiap kali
// aturan produk berubah — riwayat harga, movement stok awal, validasi SKU.
type EcomAdminCatalogService struct {
	DB        *gorm.DB
	Product   *ProductService
	Inventory *InventoryService
}

func NewEcomAdminCatalogService(ctx context.Context, db *gorm.DB) *EcomAdminCatalogService {
	// Keduanya dibangun dengan ctx SUNGGUHAN. NewInventoryService menegaskan
	// tipe logger dari ctx (`ctx.Value(LoggerCtxKey).(*zerolog.Logger)`),
	// jadi memanggilnya dengan context.Background() akan panic — bukan error
	// yang bisa ditangani, tapi backend mati — pada percobaan pertama
	// menyesuaikan stok rumah.
	return &EcomAdminCatalogService{
		DB:        db,
		Product:   NewProductService(ctx, db),
		Inventory: NewInventoryService(ctx, db),
	}
}

// produk / stok — service POS cabang pemilik toko online (Bekasi), yang
// JUGA melihat produk khusus online (DenganOnline). Lewat DiCabang supaya
// kategori/supplier dan SKU tetap diperiksa per cabang.
func (s *EcomAdminCatalogService) produk() *ProductService {
	return s.Product.DiCabang(cabangUntukTempatLama(s.DB, TempatPanel)).DenganOnline()
}

func (s *EcomAdminCatalogService) stok() *InventoryService {
	return s.Inventory.DiCabang(cabangUntukTempatLama(s.DB, TempatPanel)).DenganOnline()
}

// pastikanKhususOnline — panel toko online hanya boleh mengubah KATALOG
// (nama, harga, stok, harga grosir, hapus) produk khusus online, yaitu
// produk yang memang tidak ada di kasir (6 Des 2026, migration 000092).
// Produk kasir Bekasi diatur di kasir: kalau panel boleh mengubahnya, admin
// toko online bisa mengubah harga & stok kasir, dan tier yang disimpan dari
// panel dipaksa "semua customer" sehingga merusak tier member. Tampilan
// online produk kasir (tayang, harga online, foto) tetap lewat
// PATCH /ecom-fields.
func (s *EcomAdminCatalogService) pastikanKhususOnline(id string) *dto.ApiError {
	var p entity.Product
	if err := s.DB.Select("id", "location", "online_only").
		Where("id = ? AND deleted_at IS NULL", id).First(&p).Error; err != nil || p.Location != TempatPanel {
		return &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Produk tidak ditemukan"}
	}
	if !p.OnlineOnly {
		return diKasir()
	}
	return nil
}

func diKasir() *dto.ApiError {
	return &dto.ApiError{StatusCode: fiber.ErrBadRequest,
		Message: "Produk ini dari kasir: nama, harga, stok, dan harga grosirnya diatur di kasir (menu Stok)"}
}

// KategoriRumahID — kategori POS penampung untuk produk khusus online.
//
// `products.category_id` NOT NULL dengan FK ke `categories`, jadi tiap
// produk wajib punya kategori POS, padahal produk khusus online tidak pernah
// tampil di kasir. Backend mengisinya sendiri dengan satu kategori
// penampung, dan formnya menanyakan kategori ETALASE (`ecom_category_id`)
// yang menentukan kelompoknya di toko online. Dibuat sekali, dipakai ulang.
func (s *EcomAdminCatalogService) KategoriRumahID() (string, *dto.ApiError) {
	const nama = "Khusus Online"
	cabang := cabangUntukTempatLama(s.DB, TempatPanel)
	if cabang == "" {
		return "", &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Cabang toko online belum ada"}
	}
	var c entity.Category
	err := s.DB.Where("name = ? AND branch_id = ?", nama, cabang).First(&c).Error
	if err == nil {
		return c.ID, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal menyiapkan kategori produk khusus online"}
	}
	c = entity.Category{ID: uuid.New().String(), Name: nama, NameID: nama, BranchID: cabang}
	if err := s.DB.Create(&c).Error; err != nil {
		return "", &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal membuat kategori produk khusus online"}
	}
	return c.ID, nil
}

// Create — produk baru di panel = produk KHUSUS ONLINE milik cabang toko
// online. Dipaksa, bukan dibaca dari request.
func (s *EcomAdminCatalogService) Create(req dto.CreateProductRequest, userID string) (*dto.ProductResponse, *dto.ApiError) {
	req.OnlineOnly = true
	return s.produk().Create(req, userID)
}

// Update — ubah produk rumah. `location` tidak ikut berubah: memindahkan
// produk antar katalog sama dengan memindahkan stok antar tempat tanpa
// jejak, dan itu harus lewat opname di masing-masing tempat.
func (s *EcomAdminCatalogService) Update(id string, req dto.UpdateProductRequest, userID string) (*dto.ProductResponse, *dto.ApiError) {
	if fail := s.pastikanKhususOnline(id); fail != nil {
		return nil, fail
	}
	return s.produk().Update(id, req, userID)
}

func (s *EcomAdminCatalogService) Delete(id string) *dto.ApiError {
	if fail := s.pastikanKhususOnline(id); fail != nil {
		return fail
	}
	return s.produk().Delete(id)
}

// AdjustStock — satu-satunya jalur ubah stok rumah, sama seperti di POS:
// wajib alasan, set absolut, menulis `stock_movements`. Tempatnya diambil
// dari produknya sendiri, jadi tidak ada pilihan yang bisa salah.
func (s *EcomAdminCatalogService) AdjustStock(id string, req dto.StockAdjustmentRequest, userID string) (*dto.StockMovementResponse, *dto.ApiError) {
	if fail := s.pastikanKhususOnline(id); fail != nil {
		return nil, fail
	}
	return s.stok().AdjustStock(id, req, userID)
}

// ─── Harga grosir (tier) produk rumah ─────────────────────────────────────
//
// Layar pengelola tier sebelumnya hanya ada di POS, dan POS kini menyaring
// produk rumah keluar — jadi produk rumah tidak bisa diberi harga kartonan
// sama sekali. Padahal storefront SUDAH menerapkannya
// (`computeEcomLinePrice`), dan Bu Santi menyebut pembelian kartonan sebagai
// tujuan toko rumah.
//
// Semua jalur di bawah memakai ProductService yang sama dengan POS, jadi
// riwayat perubahan tier (`product_price_tier_history`) tetap tercatat.
// Yang ditambahkan hanya penjaga kepemilikan.

// tierMilikRumah — resolusi tier → produk → tempat.
//
// Update dan Delete menerima tierID, bukan productID, jadi kepemilikannya
// harus ditelusuri lewat tiernya. Tanpa ini panel rumah bisa mengubah atau
// menghapus tier milik produk Bekasi kalau id tiernya diketahui — dan
// perubahannya langsung mengubah harga di konter kasir.
func (s *EcomAdminCatalogService) tierMilikRumah(tierID string) *dto.ApiError {
	var t entity.ProductPriceTier
	if err := s.DB.Select("id", "product_id").
		Where("id = ?", tierID).First(&t).Error; err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Tier tidak ditemukan"}
	}
	return s.pastikanKhususOnline(t.ProductID)
}

func (s *EcomAdminCatalogService) ListTiers(productID string) ([]dto.ProductPriceTierResponse, *dto.ApiError) {
	if fail := s.pastikanKhususOnline(productID); fail != nil {
		return nil, fail
	}
	return s.produk().ListPriceTiers(productID)
}

// paksaTargetSemuaCustomer — toko rumah tidak punya konsep member POS.
//
// `member_specific` menunjuk id di tabel `members` (member kasir Bekasi),
// sementara customer storefront adalah baris `users` dengan role 'user' —
// dua himpunan yang sama sekali berbeda. Tier member_specific pada produk
// rumah karena itu tidak akan pernah cocok dengan siapa pun, dan storefront
// memang hanya membaca `all_customers`. Dipaksa di sini supaya tidak ada
// tier yang tersimpan tapi tidak pernah berlaku.
func paksaTargetSemuaCustomer(req dto.SavePriceTierRequest) dto.SavePriceTierRequest {
	req.TargetType = "all_customers"
	req.MemberIDs = nil
	return req
}

func (s *EcomAdminCatalogService) CreateTier(productID string, req dto.SavePriceTierRequest, by *string) (*dto.ProductPriceTierResponse, *dto.ApiError) {
	if fail := s.pastikanKhususOnline(productID); fail != nil {
		return nil, fail
	}
	return s.produk().CreatePriceTier(productID, paksaTargetSemuaCustomer(req), by)
}

func (s *EcomAdminCatalogService) UpdateTier(tierID string, req dto.SavePriceTierRequest, by *string) (*dto.ProductPriceTierResponse, *dto.ApiError) {
	if fail := s.tierMilikRumah(tierID); fail != nil {
		return nil, fail
	}
	return s.produk().UpdatePriceTier(tierID, paksaTargetSemuaCustomer(req), by)
}

func (s *EcomAdminCatalogService) DeleteTier(tierID string, by *string) *dto.ApiError {
	if fail := s.tierMilikRumah(tierID); fail != nil {
		return fail
	}
	return s.produk().DeletePriceTier(tierID, by)
}

// PergerakanStok — riwayat stok produk khusus online untuk panel toko
// online. Produk kasir punya riwayatnya di kasir (Stok → Pergerakan Stok).
func (s *EcomAdminCatalogService) PergerakanStok(jenis string, page, limit int) ([]dto.StockMovementResponse, int64, *dto.ApiError) {
	inv := *s.Inventory
	inv.MoveRepo = s.Inventory.MoveRepo.HanyaOnline()
	return inv.GetAllMovements(jenis, TempatPanel, page, limit)
}
