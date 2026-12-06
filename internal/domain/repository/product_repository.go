package repository

import (
	"context"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"gorm.io/gorm"
)

type ProductRepository struct {
	DB *gorm.DB
	// Cabang — terisi untuk salinan dari DiCabang. DB salinan itu sudah
	// tersaring `products.branch_id`, jadi FindByID/Update/Delete untuk
	// produk cabang lain otomatis tidak menemukan apa-apa.
	Cabang string
	// SemuaJenis — ikut melihat produk khusus online (lihat DenganOnline).
	SemuaJenis bool
}

func NewProductRepository(ctx context.Context, db *gorm.DB) *ProductRepository {
	return &ProductRepository{DB: db}
}

// DiCabang — salinan repository yang hanya melihat produk satu cabang.
// Titik masuk WAJIB untuk semua jalur POS (lihat repository/cabang.go).
func (r *ProductRepository) DiCabang(cabangID string) *ProductRepository {
	return &ProductRepository{DB: diCabang(r.DB, "products", cabangID), Cabang: cabangID, SemuaJenis: r.SemuaJenis}
}

// DenganOnline — salinan yang JUGA melihat produk khusus online. Hanya
// untuk panel toko online; jalur kasir tidak boleh memakainya.
func (r *ProductRepository) DenganOnline() *ProductRepository {
	c := *r
	c.SemuaJenis = true
	return &c
}

// sembunyikanOnline — repository bercabang (jalur kasir) tidak melihat
// produk khusus online: tidak di daftar, pencarian, stok tipis, maupun
// FindByID, jadi transaksi kasir yang menyebut id-nya ditolak "not found".
func (r *ProductRepository) sembunyikanOnline() bool { return r.Cabang != "" && !r.SemuaJenis }

// katalog — basis query daftar produk. Salinan DiCabang: cabang itu saja.
// Repository tanpa cabang (cron, jalur lama) tetap memakai aturan lama
// `location = 'store'` supaya produk toko rumah tidak ikut; jalur itu
// dipindah ke DiCabang satu per satu.
func (r *ProductRepository) katalog() *gorm.DB {
	if r.Cabang != "" {
		if r.sembunyikanOnline() {
			return r.DB.Model(&entity.Product{}).Where("products.online_only = 0")
		}
		return r.DB.Model(&entity.Product{})
	}
	return r.DB.Model(&entity.Product{}).Where("location = ?", "store")
}

func (r *ProductRepository) FindAll(search, categoryID, supplierID string, limit, offset int) ([]entity.Product, int64, error) {
	var products []entity.Product
	var total int64

	// Katalog POS = produk Bekasi saja. Produk toko rumah dikelola dari
	// panel rumah dan TIDAK boleh terlihat di sini — kasir tidak boleh bisa
	// menjual barang yang fisiknya ada di rumah.
	query := r.katalog()
	if search != "" {
		query = query.Where("name LIKE ? OR name_id LIKE ? OR sku LIKE ?", "%"+search+"%", "%"+search+"%", "%"+search+"%")
	}
	if categoryID != "" {
		query = query.Where("category_id = ?", categoryID)
	}
	if supplierID != "" {
		query = query.Where("supplier_id = ?", supplierID)
	}
	query.Count(&total)

	if err := query.Preload("Category").Preload("Supplier").Order("created_at DESC").Limit(limit).Offset(offset).Find(&products).Error; err != nil {
		return nil, 0, err
	}
	return products, total, nil
}

func (r *ProductRepository) FindByID(id string) (*entity.Product, error) {
	var product entity.Product
	q := r.DB.Preload("Category").Preload("Supplier").Where("id = ?", id)
	if r.sembunyikanOnline() {
		q = q.Where("products.online_only = 0")
	}
	if err := q.First(&product).Error; err != nil {
		return nil, err
	}
	return &product, nil
}

// FindBySKU — sejak migration 000087 SKU unik PER CABANG, jadi pencarian
// SKU hanya bermakna lewat DiCabang. Tanpa cabang, yang ditemukan bisa
// produk cabang mana saja.
func (r *ProductRepository) FindBySKU(sku string) (*entity.Product, error) {
	var product entity.Product
	if err := r.DB.Preload("Category").Preload("Supplier").Where("sku = ?", sku).First(&product).Error; err != nil {
		return nil, err
	}
	return &product, nil
}

func (r *ProductRepository) FindLowStock() ([]entity.Product, error) {
	var products []entity.Product
	// Peringatan stok menipis di Beranda POS — rak Bekasi saja. Produk rumah
	// ikut di sini akan memunculkan alarm untuk tumpukan yang salah.
	if err := r.katalog().Preload("Category").Preload("Supplier").
		Where("stock <= min_stock AND is_active = 1").Find(&products).Error; err != nil {
		return nil, err
	}
	return products, nil
}

func (r *ProductRepository) Create(product *entity.Product) error {
	return r.DB.Create(product).Error
}

func (r *ProductRepository) Update(product *entity.Product) error {
	// CRITICAL #1: nil-kan preloaded association objects sebelum Save.
	// FindByID Preload("Category") + Preload("Supplier"), jadi product struct
	// punya 2 representasi FK: (1) CategoryID string, (2) Category pointer ke
	// object lama. GORM Save akan auto-resync FK dari association object,
	// menimpa CategoryID baru yang sudah di-set di usecase. Hasilnya update
	// kategori (atau supplier) tampak sukses ke FE tapi DB tetap nilai lama.
	// Nil-out di sini memastikan GORM hanya pakai FK string yang sudah diset.
	product.Category = nil
	product.Supplier = nil
	product.EcomCategory = nil

	// CRITICAL #2 (Bu Santi 26 Jul 2026 — insiden Sunbay Evaporasi):
	// JANGAN pernah update kolom `stock` via path ini. Stock hanya boleh
	// mutate via 4 flow atomic:
	//   1. Order Create/MarkAsPaid → `gorm.Expr("stock - ?", delta)`
	//   2. Order Cancel/Refund → `gorm.Expr("stock + ?", delta)`
	//   3. AdjustStock endpoint (Sesuaikan Stok, audit trail wajib)
	//   4. Storefront checkout/cancel/refund — memotong `stock`, BUKAN
	//      `stock`. Sejak migration 000075 toko rumah punya rak sendiri.
	// Kalau admin buka Edit Produk saat kasir lagi jual, form FE punya nilai
	// stock lama. Save() overwrite stok yang sudah decrement → stok bocor,
	// movement record tetap ada (double-truth). Skip kolom stock cegah bug.
	// `stock_ecom` tetap di-Omit walau sekarang konstan 0 — cegah Save()
	// menulis balik nilai lama kalau ada entity yang masih membawanya.
	// `stock` ikut di-Omit dengan alasan yang sama persis seperti
	// `stock`: kalau Bu Santi membuka Edit Produk sementara ada customer
	// online checkout, Save() akan menulis balik stok rumah yang sudah
	// dipotong. Insidennya akan terlihat identik dengan Sunbay 26 Jul 2026,
	// cuma di rak yang berbeda.
	// branch_id (Tahap 2a): cabang produk tidak pernah berubah lewat Edit
	// Produk, sama seperti `location`. Form yang dibangun tanpa kolom itu
	// tidak boleh mengosongkannya.
	return r.DB.Select("*").Omit("stock", "stock_ecom", "created_at", "branch_id").Save(product).Error
}

func (r *ProductRepository) AdjustStock(id string, delta int) error {
	return r.DB.Model(&entity.Product{}).Where("id = ?", id).
		Update("stock", gorm.Expr("stock + ?", delta)).Error
}

func (r *ProductRepository) CountActive() (int64, error) {
	var count int64
	err := r.katalog().Where("is_active = 1").Count(&count).Error
	return count, err
}

// ExistsBySKU — lewat DiCabang: SKU unik per cabang (migration 000087).
// Unscoped: indeks unik ikut menghitung produk yang sudah dihapus.
func (r *ProductRepository) ExistsBySKU(sku string) (bool, error) {
	var count int64
	err := r.DB.Unscoped().Model(&entity.Product{}).Where("sku = ?", sku).Count(&count).Error
	return count > 0, err
}

// Delete performs a soft delete (sets deleted_at) so order history can still
// reference the product by id + cached name snapshot.
func (r *ProductRepository) Delete(id string) error {
	return r.DB.Delete(&entity.Product{}, "id = ?", id).Error
}

// FindMaxSKUNumberByPrefix returns the highest numeric suffix among SKUs that
// start with "<prefix>-". Pakai Unscoped() supaya ikut hitung soft-deleted
// rows — penting karena unique constraint di tabel cek SEMUA row termasuk
// yang ke-soft-delete. Tanpa Unscoped, FE auto-gen bisa balikkan number yang
// "stuck" di soft-deleted row → 1062 duplicate entry error.
func (r *ProductRepository) FindMaxSKUNumberByPrefix(prefix string) (int, error) {
	var maxNum struct{ MaxNum *int }
	pattern := prefix + "-%"
	// Extract numeric part after the "-": CAST(SUBSTRING_INDEX(sku, '-', -1) AS UNSIGNED)
	err := r.DB.
		Unscoped().
		Model(&entity.Product{}).
		Where("sku LIKE ?", pattern).
		Select("MAX(CAST(SUBSTRING_INDEX(sku, '-', -1) AS UNSIGNED)) as max_num").
		Scan(&maxNum).Error
	if err != nil {
		return 0, err
	}
	if maxNum.MaxNum == nil {
		return 0, nil
	}
	return *maxNum.MaxNum, nil
}
