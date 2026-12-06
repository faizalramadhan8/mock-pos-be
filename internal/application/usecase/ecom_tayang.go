package usecase

import "github.com/faizalramadhan/pos-be/internal/domain/entity"

// Syarat produk boleh TAMPIL dan DIJUAL di toko online — satu-satunya tempat
// aturan ini ditulis (6 Des 2026). Dipakai daftar produk, kategori, detail,
// produk terkait, sitemap, keranjang, dan checkout.
//
// Keputusan Fai 6 Des 2026: toko online HANYA menjual produk khusus online
// (online_only = 1), dengan katalog + stok terpisah dari kasir. Produk kasir
// tidak pernah tampil online, apa pun nilai ecom_is_available-nya. Insiden
// yang melahirkannya: kolom ecom_is_available bawaannya 1, jadi begitu toko
// Bekasi ditayangkan, 276 produk kasir ikut tampil — termasuk 8 produk Rp 0
// bertuliskan "jangan dijual" yang bisa dipesan gratis.
//
// Harga online harus > 0: ecom_price kalau diisi (termasuk 0), kalau tidak
// harga jual — sama dengan ecomBasePrice. Stok tidak termasuk di sini karena
// halaman detail sengaja tetap bisa dibuka saat habis (langganan restock).

// SQLTayangOnline — potongan WHERE. alias = nama/alias tabel products ("" kalau tanpa alias).
func SQLTayangOnline(alias string) string {
	a := ""
	if alias != "" {
		a = alias + "."
	}
	return a + "is_active = 1 AND " + a + "ecom_is_available = 1 AND " + a + "online_only = 1 AND COALESCE(" +
		a + "ecom_price, " + a + "selling_price) > 0"
}

// BolehDijualOnline — padanan SQLTayangOnline untuk produk yang sudah dimuat.
func BolehDijualOnline(p *entity.Product) bool {
	return p != nil && p.IsActive && p.EcomIsAvailable && p.OnlineOnly && ecomBasePrice(p) > 0
}
