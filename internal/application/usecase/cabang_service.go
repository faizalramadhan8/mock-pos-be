package usecase

import "gorm.io/gorm"

// DiCabang untuk setiap service POS (Tahap 2b, 5 Des 2026).
//
// Service dibangun SEKALI saat router dipasang, jadi cabang tidak bisa
// disimpan di dalamnya. Handler membuat salinan per permintaan:
//
//	ctrl.Service.DiCabang(middleware.CabangID(c)).GetAll(...)
//
// Salinan itu memakai repository yang sudah tersaring cabang, jadi semua
// query lewat s.Repo otomatis hanya melihat data cabang aktif. Yang TIDAK
// otomatis: query langsung lewat s.DB / tx. Di jalur tulis, baris induknya
// (produk, pesanan, member) selalu dimuat dulu lewat repository tersaring,
// lalu id-nya dipakai untuk update — jadi id cabang lain berhenti di tahap
// muat dengan "tidak ditemukan".

func (s *ProductService) DiCabang(cabang string) *ProductService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	c.MemberRepo = s.MemberRepo.DiCabang(cabang)
	return &c
}

// DenganOnline — salinan untuk panel toko online: ikut melihat produk
// khusus online. Panggil SETELAH DiCabang.
func (s *ProductService) DenganOnline() *ProductService {
	c := *s
	c.Repo = s.Repo.DenganOnline()
	return &c
}

// DenganOnline — sama untuk penyesuaian stok dari panel toko online.
func (s *InventoryService) DenganOnline() *InventoryService {
	c := *s
	c.ProductRepo = s.ProductRepo.DenganOnline()
	return &c
}

func (s *CategoryService) DiCabang(cabang string) *CategoryService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	return &c
}

func (s *SupplierService) DiCabang(cabang string) *SupplierService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	return &c
}

func (s *OrderService) DiCabang(cabang string) *OrderService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	c.ProductRepo = s.ProductRepo.DiCabang(cabang)
	c.BatchRepo = s.BatchRepo.DiCabang(cabang)
	c.MemberRepo = s.MemberRepo.DiCabang(cabang)
	c.PointMoveRepo = s.PointMoveRepo.DiCabang(cabang)
	return &c
}

func (s *InventoryService) DiCabang(cabang string) *InventoryService {
	c := *s
	c.Cabang = cabang
	c.MoveRepo = s.MoveRepo.DiCabang(cabang)
	c.BatchRepo = s.BatchRepo.DiCabang(cabang)
	c.ProductRepo = s.ProductRepo.DiCabang(cabang)
	return &c
}

func (s *RefundService) DiCabang(cabang string) *RefundService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	c.OrderRepo = s.OrderRepo.DiCabang(cabang)
	c.ProductRepo = s.ProductRepo.DiCabang(cabang)
	return &c
}

func (s *PurchaseInvoiceService) DiCabang(cabang string) *PurchaseInvoiceService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	c.ProductRepo = s.ProductRepo.DiCabang(cabang)
	return &c
}

func (s *RedeemableItemService) DiCabang(cabang string) *RedeemableItemService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	return &c
}

func (s *MemberService) DiCabang(cabang string) *MemberService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	c.OrderRepo = s.OrderRepo.DiCabang(cabang)
	c.PointMoveRepo = s.PointMoveRepo.DiCabang(cabang)
	return &c
}

func (s *CashSessionService) DiCabang(cabang string) *CashSessionService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	return &c
}

func (s *SettingsService) DiCabang(cabang string) *SettingsService {
	c := *s
	c.Cabang = cabang
	return &c
}

func (s *DashboardService) DiCabang(cabang string) *DashboardService {
	c := *s
	c.Cabang = cabang
	c.OrderRepo = s.OrderRepo.DiCabang(cabang)
	c.ProductRepo = s.ProductRepo.DiCabang(cabang)
	c.BatchRepo = s.BatchRepo.DiCabang(cabang)
	c.Produk = s.Produk.DiCabang(cabang)
	c.Pesanan = s.Pesanan.DiCabang(cabang)
	return &c
}

// cabangPtr — untuk kolom *string BranchID di entity bertanda tempat lama.
func cabangPtr(c string) *string {
	if c == "" {
		return nil
	}
	return &c
}

// milikCabang — baris `id` di `tabel` milik cabang aktif. Tanpa cabang
// (jalur lama) dianggap boleh. Untuk rujukan yang dipilih dari request
// (supplier di faktur, dst): id dari cabang lain ditolak.
func milikCabang(db *gorm.DB, tabel, id, cabang string) bool {
	if cabang == "" {
		return true
	}
	var n int64
	db.Table(tabel).Where("id = ? AND branch_id = ?", id, cabang).Count(&n)
	return n > 0
}

// cabangUntukTempatLama — id cabang untuk `location` lama ('store'/'home').
// Untuk jalur yang masih berpikir per location (toko online) dan harus
// menulis ke tabel yang branch_id-nya wajib.
func cabangUntukTempatLama(db *gorm.DB, location string) string {
	var id string
	db.Table("branches").Select("id").Where("legacy_location = ?", TempatSah(location)).Scan(&id)
	return id
}

// tempatCabang — kebalikan cabangUntukTempatLama: location lama untuk
// sebuah cabang. Cabang baru (tanpa legacy_location) = "store", nilai yang
// memang dipakai POS untuk katalog toko fisik.
func tempatCabang(db *gorm.DB, cabang string) string {
	var row struct{ LegacyLocation *string }
	db.Session(&gorm.Session{NewDB: true}).Table("branches").Select("legacy_location").Where("id = ?", cabang).Scan(&row)
	if row.LegacyLocation != nil && *row.LegacyLocation != "" {
		return *row.LegacyLocation
	}
	return "store"
}

// CabangTempat — versi ekspor cabangUntukTempatLama untuk handler toko online.
func CabangTempat(db *gorm.DB, location string) string {
	return cabangUntukTempatLama(db, location)
}

// ─── Keuangan (Tahap 4) ───────────────────────────────────────────────────

func (s *ExpenseService) DiCabang(cabang string) *ExpenseService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	c.OrderRepo = s.OrderRepo.DiCabang(cabang)
	c.InvoiceRepo = s.InvoiceRepo.DiCabang(cabang)
	return &c
}

func (s *CashbookService) DiCabang(cabang string) *CashbookService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	return &c
}

func (s *CapitalInjectionService) DiCabang(cabang string) *CapitalInjectionService {
	c := *s
	c.Cabang = cabang
	c.Repo = s.Repo.DiCabang(cabang)
	return &c
}
