package usecase

import (
	"testing"

	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
)

func akun(role string, cabang string) *entity.User {
	u := &entity.User{Role: enum.Role(role)}
	if cabang != "" {
		c := cabang
		u.BranchID = &c
	}
	return u
}

// Admin tidak boleh menyentuh superadmin, admin lain, maupun karyawan
// cabang lain. Sebelum 2 Des 2026 admin bisa me-reset password pemilik.
func TestBolehKelola(t *testing.T) {
	adminBekasi := akun("admin", "bekasi")
	cases := []struct {
		nama   string
		actor  *entity.User
		target *entity.User
		boleh  bool
	}{
		{"superadmin ke siapa saja", akun("superadmin", ""), akun("admin", "bekasi"), true},
		{"admin ke kasir cabangnya", adminBekasi, akun("cashier", "bekasi"), true},
		{"admin ke staf cabangnya", adminBekasi, akun("staff", "bekasi"), true},
		{"admin ke superadmin", adminBekasi, akun("superadmin", ""), false},
		{"admin ke admin lain", adminBekasi, akun("admin", "bekasi"), false},
		{"admin ke kasir cabang lain", adminBekasi, akun("cashier", "depok"), false},
		{"admin ke customer", adminBekasi, akun("user", ""), false},
	}
	for _, c := range cases {
		if got := bolehKelola(c.actor, c.target) == nil; got != c.boleh {
			t.Errorf("%s: boleh=%v, mau %v", c.nama, got, c.boleh)
		}
	}
}

func TestBolehMemberiRole(t *testing.T) {
	adminBekasi := akun("admin", "bekasi")
	bekasi, depok := "bekasi", "depok"
	cases := []struct {
		nama   string
		role   string
		cabang *string
		boleh  bool
	}{
		{"kasir di cabangnya", "cashier", &bekasi, true},
		{"staf di cabangnya", "staff", &bekasi, true},
		{"superadmin baru", "superadmin", nil, false},
		{"admin baru", "admin", &bekasi, false},
		{"kasir di cabang lain", "cashier", &depok, false},
	}
	for _, c := range cases {
		if got := bolehMemberiRole(adminBekasi, c.role, c.cabang) == nil; got != c.boleh {
			t.Errorf("%s: boleh=%v, mau %v", c.nama, got, c.boleh)
		}
	}
	if bolehMemberiRole(akun("superadmin", ""), "superadmin", nil) != nil {
		t.Error("superadmin harus boleh membuat superadmin")
	}
}

// Admin yang sudah diturunkan (role di DB kini kasir) tidak boleh lagi
// mengelola karyawan, walau tokennya dulu diterbitkan sebagai admin.
func TestBekasAdminTidakBolehKelola(t *testing.T) {
	kasir := akun("cashier", "bekasi")
	b := "bekasi"
	if bolehKelola(kasir, akun("cashier", "bekasi")) == nil {
		t.Error("kasir tidak boleh mengelola kasir lain")
	}
	if bolehMemberiRole(kasir, "cashier", &b) == nil {
		t.Error("kasir tidak boleh membuat akun")
	}
}
