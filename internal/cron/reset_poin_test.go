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
		{"27 Nov 2026", tgl(2026, 11, 27, 15, 0), tgl(2027, 1, 1, 0, 1)},
		{"awal Jan, sebelum 00:01", tgl(2027, 1, 1, 0, 0), tgl(2027, 1, 1, 0, 1)},
		{"tepat saat reset", tgl(2027, 1, 1, 0, 1), tgl(2028, 1, 1, 0, 1)},
		// Tidak ada lagi reset tengah tahun.
		{"30 Juni malam", tgl(2027, 6, 30, 23, 59), tgl(2028, 1, 1, 0, 1)},
		{"1 Juli", tgl(2027, 7, 1, 0, 1), tgl(2028, 1, 1, 0, 1)},
		{"Desember", tgl(2027, 12, 31, 23, 0), tgl(2028, 1, 1, 0, 1)},
	}
	for _, k := range kasus {
		dapat := berikutnyaResetPoin(k.sekarang, jkt)
		if !dapat.Equal(k.mau) {
			t.Errorf("%s: dapat %v, mau %v", k.nama, dapat, k.mau)
		}
	}
}
