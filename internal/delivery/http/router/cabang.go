package router

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"gorm.io/gorm"
)

// dbCabang — *gorm.DB untuk middleware CabangAktif. Semua grup rute POS
// (produk, pesanan, stok, member, sesi kas, pengaturan, dst.) memasang
// middleware itu SETELAH auth; lihat middleware/cabang.go.
//
// Kalau menambah grup rute POS baru yang menyentuh data per cabang, pasang
// middleware.CabangAktif juga. Tanpanya CabangID kosong dan repository
// menolak query (ErrTanpaCabang): gagal keras, bukan bocor.
func dbCabang(ctx context.Context) *gorm.DB {
	return ctx.Value(enum.GormCtxKey).(*gorm.DB)
}
