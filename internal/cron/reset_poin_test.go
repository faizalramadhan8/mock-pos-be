package cron

import (
	"testing"
	"time"
)

func TestBerikutnyaResetPoin(t *testing.T) {
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	tgl := func(y int, m time.Month, d, h, mi int) time.Time {
		return time.Date(y, m, d, h, mi, 0, 0, jkt)
	}
	kasus := []struct {
		nama     string
		sekarang time.Time
		mau      time.Time
	}{
		// Hari ini, saat aturan diganti: tahun 2026 tetap ditutup 1 Januari.
		{"26 Nov 2026", tgl(2026, 11, 26, 15, 0), tgl(2027, 1, 1, 0, 1)},
		{"awal Jan, sebelum 00:01", tgl(2027, 1, 1, 0, 0), tgl(2027, 1, 1, 0, 1)},
		{"tepat saat reset Jan", tgl(2027, 1, 1, 0, 1), tgl(2027, 7, 1, 0, 1)},
		{"Maret", tgl(2027, 3, 15, 10, 0), tgl(2027, 7, 1, 0, 1)},
		{"30 Juni malam", tgl(2027, 6, 30, 23, 59), tgl(2027, 7, 1, 0, 1)},
		{"tepat saat reset Jul", tgl(2027, 7, 1, 0, 1), tgl(2028, 1, 1, 0, 1)},
		{"Desember", tgl(2027, 12, 31, 23, 0), tgl(2028, 1, 1, 0, 1)},
	}
	for _, k := range kasus {
		dapat := berikutnyaResetPoin(k.sekarang, jkt)
		if !dapat.Equal(k.mau) {
			t.Errorf("%s: dapat %v, mau %v", k.nama, dapat, k.mau)
		}
	}
}
