package repository

import (
	"errors"

	"gorm.io/gorm"
)

// Penyaring cabang di lapisan repository (Tahap 2b, 5 Des 2026).
//
// Aturan CLAUDE.md: "penyaring cabang hidup di lapisan repository, bukan di
// tiap query". DiCabang mengembalikan *gorm.DB yang SUDAH tersaring, dan
// dipakai sebagai titik awal setiap query data per cabang:
//
//	r.DiCabang(cabangID).Find(&produk)
//
// Kenapa bentuk, bukan disiplin: dengan satu database, satu query yang lupa
// `WHERE branch_id = ?` berarti cabang A membaca data cabang B, dan itu
// baru ketahuan setelah ada yang melapor.
//
// Sifat yang sengaja:
//   - cabangID kosong → query GAGAL (ErrTanpaCabang), bukan membaca semua.
//     Rute yang lupa memasang middleware CabangAktif gagal keras.
//   - Update/Delete lewat DB ini ikut tersaring: mengubah baris milik cabang
//     lain menghasilkan 0 baris, bukan menimpa data cabang lain.
//   - Kolom ditulis lengkap dengan nama tabel, supaya tidak ambigu di JOIN.
//   - Session baru: kondisi tidak menumpuk antar pemanggilan.

var ErrTanpaCabang = errors.New("query data cabang tanpa cabang aktif")

func diCabang(db *gorm.DB, tabel, cabangID string) *gorm.DB {
	if cabangID == "" {
		bad := db.Session(&gorm.Session{NewDB: true})
		_ = bad.AddError(ErrTanpaCabang)
		return bad
	}
	return db.Session(&gorm.Session{NewDB: true}).
		Where(tabel+".branch_id = ?", cabangID).
		Session(&gorm.Session{})
}

// diCabangLewat — untuk tabel tanpa branch_id yang milik cabangnya
// ditentukan induknya (stock_batches → products, refunds → orders, dst).
// `kondisi` memakai satu placeholder untuk id cabang.
func diCabangLewat(db *gorm.DB, kondisi, cabangID string) *gorm.DB {
	if cabangID == "" {
		bad := db.Session(&gorm.Session{NewDB: true})
		_ = bad.AddError(ErrTanpaCabang)
		return bad
	}
	return db.Session(&gorm.Session{NewDB: true}).Where(kondisi, cabangID).Session(&gorm.Session{})
}
