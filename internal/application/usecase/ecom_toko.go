package usecase

import (
	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"gorm.io/gorm"
)

// Toko online per alamat cabang (Tahap 3, 5 Des 2026).
//
//	bekasi.tbksanti.id/shop    → HANYA toko Bekasi
//	cilangkap.tbksanti.id/shop → HANYA toko Cilangkap (rumah)
//	tbksanti.id/shop           → halaman akun & pesanan (lintas cabang);
//	                             katalog dialihkan FE ke landing page
//
// Alamat MEMAKSA tokonya: parameter `location` dari browser diabaikan di
// alamat cabang. Kalau tidak, customer di bekasi.tbksanti.id bisa memasukkan
// barang Cilangkap ke checkout Bekasi dan membayar ke rekening yang salah.
//
// Toko masih dikenali lewat `location` lama (store/home) karena seluruh
// storefront ditulis per location. Cabang baru tanpa legacy_location belum
// bisa berjualan online (lihat CLAUDE.md "Tahap 4").

// TokoTidakAda — nilai location yang tidak cocok dengan produk mana pun:
// alamat cabang yang tidak punya toko online melayani katalog kosong,
// bukan jatuh ke "semua toko".
const TokoTidakAda = "-"

// TokoDariHost — ("store"/"home", true) untuk alamat cabang bertoko online,
// (TokoTidakAda, true) untuk alamat cabang tanpa toko online, ("", false)
// untuk domain utama / localhost (tidak dipaksa).
func TokoDariHost(db *gorm.DB, host string) (string, bool) {
	slug := util.SlugDariHost(host)
	if slug == "" {
		return "", false
	}
	var b entity.Branch
	if err := db.Select("type", "legacy_location", "is_active").
		Where("slug = ?", slug).First(&b).Error; err != nil {
		return TokoTidakAda, true
	}
	if !b.IsActive || b.Type == "offline" || b.LegacyLocation == nil {
		return TokoTidakAda, true
	}
	return *b.LegacyLocation, true
}

// tokoSah — location yang dipakai sebuah permintaan: paksaan alamat kalau
// ada, selain itu pilihan browser (domain utama, perilaku lama).
func tokoSah(paksa, diminta string) string {
	if paksa != "" {
		return paksa
	}
	return diminta
}

// IsiRekeningTujuan — rekening transfer milik toko pesanan (lihat dto).
// Dicari lewat branch_id pesanan, dengan location sebagai cadangan.
func IsiRekeningTujuan(db *gorm.DB, order *entity.Order, detail *dto.CustomerOrderDetail) {
	if db == nil || order == nil || detail == nil {
		return
	}
	detail.Location = TempatDariOrderSource(order.OrderSource)
	detail.RekeningTujuan = []dto.RekeningPublik{}
	var wa struct{ WAContactNumber *string }
	db.Table("ecom_settings").Select("wa_contact_number").
		Where("location = ?", TempatDariOrderSource(order.OrderSource)).Scan(&wa)
	if wa.WAContactNumber != nil {
		detail.KontakWA = *wa.WAContactNumber
	}
	var akun []entity.BankAccount
	q := db.Order("created_at ASC")
	if order.BranchID != nil && *order.BranchID != "" {
		q = q.Where("branch_id = ?", *order.BranchID)
	} else {
		q = q.Where("branch_id = (SELECT id FROM branches WHERE legacy_location = ? LIMIT 1)", TempatDariOrderSource(order.OrderSource))
	}
	if q.Find(&akun).Error != nil {
		return
	}
	for _, a := range akun {
		detail.RekeningTujuan = append(detail.RekeningTujuan, dto.RekeningPublik{
			BankName: a.BankName, AccountNumber: a.AccountNumber, AccountHolder: a.AccountHolder,
		})
	}
}
