package usecase

import "testing"

// Pesanan ambil di toko tidak pernah lewat kurir, dan pesanan kirim tidak
// pernah "siap diambil". Kalau dua jalur ini tercampur, customer datang ke
// toko untuk paket yang sedang di jalan, atau sebaliknya.
func TestIsValidTransitionPickup(t *testing.T) {
	cases := []struct {
		from, to string
		pickup   bool
		want     bool
	}{
		{"paid", "ready_pickup", true, true},
		{"processing", "ready_pickup", true, true},
		{"ready_pickup", "completed", true, true},
		{"ready_pickup", "cancelled", true, true},
		{"paid", "shipped", true, false},
		{"processing", "shipped", true, false},
		{"ready_pickup", "delivered", true, false},
		{"pending_payment", "ready_pickup", true, false},
		// Pesanan kirim tidak boleh masuk jalur pickup.
		{"paid", "ready_pickup", false, false},
		{"processing", "ready_pickup", false, false},
		{"processing", "shipped", false, true},
		{"shipped", "delivered", false, true},
	}
	for _, c := range cases {
		if got := isValidTransition(c.from, c.to, c.pickup); got != c.want {
			t.Errorf("%s → %s (pickup=%v) = %v, mau %v", c.from, c.to, c.pickup, got, c.want)
		}
	}
}
