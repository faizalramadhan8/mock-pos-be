package usecase

import (
	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/gofiber/fiber/v2"
)

// Aturan akun karyawan per cabang (Tahap 2a, 2 Des 2026).
//
// Satu cabang per karyawan. Role kasir/staf/admin WAJIB punya cabang, dan
// cabangnya harus punya toko fisik: cabang online saja tidak punya kasir,
// jadi karyawannya tidak akan pernah bisa membuka POS mana pun.
//
// Siapa boleh mengelola siapa:
//   superadmin → semua akun, semua cabang
//   admin      → HANYA kasir & staf di cabangnya sendiri
//
// Sebelum 2 Des 2026 admin bisa membuat akun superadmin, me-reset password
// superadmin, atau menghapusnya — admin bisa mengambil alih akun pemilik
// dan membuka Keuangan yang Bu Santi batasi untuk dirinya sendiri. Endpoint
// publik /auth/register juga menerima role apa pun tanpa login; rutenya
// dihapus.

func perluCabang(role string) bool {
	return role == "admin" || role == "staff" || role == "cashier"
}

// cabangKaryawan — memeriksa cabang untuk role karyawan. Mengembalikan
// pointer id yang disimpan (nil untuk role tanpa cabang).
func (s *AuthService) cabangKaryawan(role, branchID string) (*string, *dto.ApiError) {
	if !perluCabang(role) {
		return nil, nil
	}
	if branchID == "" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Pilih cabang tempat karyawan ini bekerja"}
	}
	var b entity.Branch
	if err := s.Repo.DB.Where("id = ? AND is_active = 1", branchID).First(&b).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Cabang tidak ditemukan"}
	}
	if b.Type == "online" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: b.Area + " tidak punya toko fisik, jadi tidak punya kasir"}
	}
	return &b.ID, nil
}

// pelaku — akun yang sedang memakai endpoint /users.
func (s *AuthService) pelaku(actor *dto.JWTClaims) (*entity.User, *dto.ApiError) {
	if actor == nil || actor.ID == "" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrUnauthorized, Message: "Sesi tidak valid"}
	}
	u, err := s.Repo.FindByID(actor.ID)
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrUnauthorized, Message: "Sesi tidak valid"}
	}
	return u, nil
}

// bolehKelola — admin hanya boleh menyentuh kasir/staf cabangnya sendiri.
func bolehKelola(actor, target *entity.User) *dto.ApiError {
	if string(actor.Role) == "superadmin" {
		return nil
	}
	// Pelaku harus admin SEKARANG (role dari database). Dulu cukup "bukan
	// superadmin", jadi admin yang sudah diturunkan jadi kasir tetap bisa
	// mengelola karyawan dengan token lamanya.
	if string(actor.Role) != "admin" {
		return &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Hanya admin yang bisa mengelola karyawan"}
	}
	tr := string(target.Role)
	if tr != "staff" && tr != "cashier" {
		return &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Admin hanya bisa mengelola kasir dan staf"}
	}
	if actor.BranchID == nil || target.BranchID == nil || *actor.BranchID != *target.BranchID {
		return &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Karyawan ini bukan dari cabangmu"}
	}
	return nil
}

// bolehMemberiRole — admin hanya boleh membuat/mengubah ke kasir atau staf,
// dan hanya di cabangnya sendiri.
func bolehMemberiRole(actor *entity.User, role string, branchID *string) *dto.ApiError {
	if string(actor.Role) == "superadmin" {
		return nil
	}
	if string(actor.Role) != "admin" {
		return &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Hanya admin yang bisa mengelola karyawan"}
	}
	if role != "staff" && role != "cashier" {
		return &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Admin hanya bisa membuat akun kasir atau staf"}
	}
	if actor.BranchID == nil || branchID == nil || *actor.BranchID != *branchID {
		return &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Admin hanya bisa menambah karyawan di cabangnya sendiri"}
	}
	return nil
}

// isiCabang — slug & nama cabang untuk respons user/sesi.
func (s *AuthService) isiCabang(branchID *string) (id, slug, nama string) {
	if branchID == nil || *branchID == "" {
		return "", "", ""
	}
	var b entity.Branch
	if err := s.Repo.DB.Select("id", "slug", "area").Where("id = ?", *branchID).First(&b).Error; err != nil {
		return *branchID, "", ""
	}
	return b.ID, b.Slug, b.Area
}

// BolehKelolaAkun — pemeriksaan yang sama dengan endpoint /users, dipakai
// endpoint perangkat (/users/:id/devices). Tanpa ini admin cabang A bisa
// melihat, mencabut, dan menyetujui perangkat karyawan cabang B atau
// superadmin cukup dengan mengetahui id-nya.
func (s *AuthService) BolehKelolaAkun(actor *dto.JWTClaims, targetID string) *dto.ApiError {
	p, fail := s.pelaku(actor)
	if fail != nil {
		return fail
	}
	t, err := s.Repo.FindByID(targetID)
	if err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Akun tidak ditemukan"}
	}
	return bolehKelola(p, t)
}
