package midtrans

import (
	"crypto/sha512"
	"encoding/hex"
	"testing"
)

// Kunci rekaan. Jangan pernah menaruh kunci sungguhan di berkas tes.
func tandaTangan(orderID, status, gross, key string) string {
	s := sha512.Sum512([]byte(orderID + status + gross + key))
	return hex.EncodeToString(s[:])
}

func TestVerifySignature(t *testing.T) {
	const oid, st, gross = "2a3d8523-7d68-4ec2-af27-e2022c4c4944", "200", "28000.00"
	c := NewClient("SB-server-rekaan", "sig-rekaan", false)

	if !c.VerifySignature(oid, st, gross, tandaTangan(oid, st, gross, "sig-rekaan")) {
		t.Error("tanda tangan dengan signature key harus diterima")
	}
	if !c.VerifySignature(oid, st, gross, tandaTangan(oid, st, gross, "SB-server-rekaan")) {
		t.Error("tanda tangan dengan server key (akun lama) harus diterima")
	}
	if c.VerifySignature(oid, st, gross, tandaTangan(oid, st, gross, "kunci-lain")) {
		t.Error("tanda tangan dengan kunci lain harus ditolak")
	}
	// Nominal diubah: tanda tangan lama tidak boleh lolos.
	if c.VerifySignature(oid, st, "1000.00", tandaTangan(oid, st, gross, "sig-rekaan")) {
		t.Error("tanda tangan untuk nominal lain harus ditolak")
	}

	// Akun tanpa signature key terpisah tetap bekerja seperti dulu.
	lama := NewClient("SB-server-rekaan", "", false)
	if !lama.VerifySignature(oid, st, gross, tandaTangan(oid, st, gross, "SB-server-rekaan")) {
		t.Error("tanpa signature key, server key harus dipakai")
	}
}
