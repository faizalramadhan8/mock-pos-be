package entity

import (
	"sync"

	"gorm.io/gorm"
)

// Tahap 2a multi-cabang (2 Des 2026, migration 000086).
//
// Kode masih menulis `location` / `order_source` di puluhan tempat. Supaya
// branch_id tidak ketinggalan di baris baru tanpa menyentuh semua tempat itu,
// entity yang bertanda tempat mengisinya sendiri di BeforeCreate dari
// `location` lama. Begitu Tahap 2b memindahkan kode ke branch_id, kode yang
// mengisinya langsung; hook ini hanya mengisi kalau masih kosong.
//
// Pemetaan sama dengan migration 000086. Ubah keduanya bersamaan.

var (
	cabangMu    sync.RWMutex
	cabangCache = map[string]string{} // legacy_location → branches.id
)

// cabangUntukTempat — id cabang untuk `location` lama ('store'/'home'), atau
// nil kalau tabel branches belum punya barisnya (mis. database uji). Di-cache
// per proses: pemetaannya tidak pernah berubah setelah cabang dibuat.
func cabangUntukTempat(tx *gorm.DB, location string) *string {
	if location != "home" {
		location = "store"
	}
	cabangMu.RLock()
	id, ada := cabangCache[location]
	cabangMu.RUnlock()
	if ada {
		return &id
	}
	var b Branch
	// Session NewDB: jangan mewarisi klausa WHERE/Model dari query pemicu.
	if err := tx.Session(&gorm.Session{NewDB: true}).
		Select("id").Where("legacy_location = ?", location).First(&b).Error; err != nil {
		return nil
	}
	cabangMu.Lock()
	cabangCache[location] = b.ID
	cabangMu.Unlock()
	return &b.ID
}

// tempatDariSumber — order_source → location lama. pos/ecom = Bekasi.
func tempatDariSumber(src string) string {
	if src == "home" {
		return "home"
	}
	return "store"
}

func (p *Product) BeforeCreate(tx *gorm.DB) error {
	if p.BranchID == nil {
		p.BranchID = cabangUntukTempat(tx, p.Location)
	}
	return nil
}

// StockMovement — cabang pergerakan = cabang PRODUKNYA (Tahap 2b). Lebih
// tepat daripada menebak dari `location`: produk cabang baru tetap
// ber-location 'store', dan tebakan dari situ akan menaruh pergerakannya di
// Bekasi.
func (m *StockMovement) BeforeCreate(tx *gorm.DB) error {
	if m.BranchID != nil {
		return nil
	}
	var p struct{ BranchID *string }
	if m.ProductID != "" && tx.Session(&gorm.Session{NewDB: true}).Table("products").
		Select("branch_id").Where("id = ?", m.ProductID).Scan(&p).Error == nil && p.BranchID != nil {
		m.BranchID = p.BranchID
		return nil
	}
	m.BranchID = cabangUntukTempat(tx, m.Location)
	return nil
}

func (a *BankAccount) BeforeCreate(tx *gorm.DB) error {
	if a.BranchID == nil {
		a.BranchID = cabangUntukTempat(tx, a.Location)
	}
	return nil
}

func (v *EcomVoucher) BeforeCreate(tx *gorm.DB) error {
	if v.BranchID == nil {
		loc := v.Location
		if loc == "" {
			loc = "home" // default kolom voucher
		}
		v.BranchID = cabangUntukTempat(tx, loc)
	}
	return nil
}

func (o *Order) BeforeCreate(tx *gorm.DB) error {
	if o.BranchID == nil {
		o.BranchID = cabangUntukTempat(tx, tempatDariSumber(o.OrderSource))
	}
	return nil
}

// Member — semua member sekarang member kasir Bekasi. Tahap 2b mengisinya
// dari cabang kasir yang mendaftarkan.
func (m *Member) BeforeCreate(tx *gorm.DB) error {
	if m.BranchID == nil {
		m.BranchID = cabangUntukTempat(tx, "store")
	}
	return nil
}
