package usecase

import (
	"regexp"
	"strings"

	"github.com/faizalramadhan/pos-be/internal/domain/entity"
)

// potongTeks — Midtrans menolak nama item dan nama customer di atas 50
// karakter dengan menggagalkan SELURUH transaksi, bukan dengan memotongnya
// sendiri. Nama produk Bu Santi sering lebih panjang dari itu
// ("Anchor Processed Cheddar Cheese 2 Kg" plus akhiran qty), jadi
// pemotongannya harus kita lakukan di sini.
func potongTeks(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n]))
}

// polaRetry — akhiran yang ditambahkan saat link bayar dibuat ulang.
// Midtrans menolak order_id yang sudah dipakai transaksi aktif, jadi retry
// wajib memakai id baru.
//
// Aman dipotong: id grup dan id pesanan kita UUID, dan 'r' bukan karakter
// heksadesimal, jadi urutan "-r" diikuti angka tidak mungkin muncul di
// dalam UUID itu sendiri.
var polaRetry = regexp.MustCompile(`-r\d{8,}$`)

// RefPembayaranAsli — kembalikan id grup/pesanan dari order_id Midtrans,
// membuang akhiran retry kalau ada.
//
// Tanpa ini, pembayaran yang berhasil pada percobaan kedua tidak akan
// pernah ketemu pesanannya: webhook membawa "<grup>-r20261124…" sementara
// kolom checkout_group_id berisi "<grup>" saja.
func RefPembayaranAsli(orderID string) string {
	return polaRetry.ReplaceAllString(orderID, "")
}

// MidtransOrderID — order_id yang dikenal Midtrans untuk sebuah pesanan.
//
// Biasanya id grup checkout. Tapi setelah link bayar dibuat ulang, yang
// hidup di Midtrans adalah id ber-akhiran retry, dan itu yang disimpan di
// payment_reference. Menanyakan status dengan id grup yang lama akan
// menjawab transaksi yang sudah kedaluwarsa, bukan yang sedang ditunggu.
func MidtransOrderID(order *entity.Order) string {
	dasar := TrxIDPembayaran(order)
	if order.PaymentReference != nil {
		ref := *order.PaymentReference
		if strings.HasPrefix(ref, dasar+"-r") {
			return ref
		}
	}
	return dasar
}
