package usecase

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/googleauth"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// Login Google (6 Des 2026). Bu Santi: customer malas mengetik email dan
// kata sandi. HANYA untuk customer (role user): akun karyawan tetap memakai
// email + kata sandi, supaya Gmail pribadi kasir yang dibobol tidak menjadi
// pintu masuk ke kasir.
//
// - Email belum terdaftar → akun customer baru (tanpa kata sandi yang bisa
//   dipakai; kalau kelak mau, lewat "Lupa kata sandi").
// - Email terdaftar sebagai customer → masuk ke akun itu, riwayat pesanan
//   tetap. Hanya kalau Google BERWENANG atas email itu (Gmail / Workspace);
//   lihat googleauth.Profil.Berwenang.

var errBukanCustomer = &dto.ApiError{StatusCode: fiber.ErrForbidden,
	Message: "Akun karyawan masuk memakai email dan kata sandi, bukan Google."}

// GoogleClientID untuk halaman login (publik). Kosong = tombol disembunyikan.
func (s *AuthService) GoogleClientID() string {
	return strings.TrimSpace(s.Configs.GoogleClientID)
}

func (s *AuthService) LoginGoogle(req dto.GoogleLoginRequest, userAgent, baseURL string) (*dto.LoginResponse, *dto.DevicePendingResponse, *dto.ApiError) {
	profil, err := s.Google.Periksa(req.Credential)
	if err != nil {
		switch {
		case errors.Is(err, googleauth.ErrBelumDiatur):
			return nil, nil, &dto.ApiError{StatusCode: fiber.ErrServiceUnavailable, Message: "Login Google belum tersedia."}
		case errors.Is(err, googleauth.ErrKunciTakTersedia):
			s.Log.Error().Err(err).Msg("LoginGoogle: kunci Google tidak terjangkau")
			return nil, nil, &dto.ApiError{StatusCode: fiber.ErrServiceUnavailable, Message: "Google sedang tidak bisa dihubungi. Coba lagi sebentar."}
		case errors.Is(err, googleauth.ErrEmailBelumDicek):
			return nil, nil, &dto.ApiError{StatusCode: fiber.ErrUnauthorized, Message: "Email akun Google ini belum terverifikasi."}
		}
		s.Log.Warn().Err(err).Msg("LoginGoogle: token ditolak")
		return nil, nil, &dto.ApiError{StatusCode: fiber.ErrUnauthorized, Message: "Login Google gagal. Coba lagi."}
	}

	user, err := s.Repo.FindByEmail(profil.Email)
	if err != nil {
		// Belum terdaftar → akun customer baru.
		user, fail := s.buatCustomerGoogle(profil)
		if fail != nil {
			return nil, nil, fail
		}
		return s.selesaikanLogin(user, req.DeviceFingerprint, userAgent, baseURL)
	}

	if user.Role != enum.RoleUser {
		return nil, nil, errBukanCustomer
	}
	if !profil.Berwenang {
		// Contoh: akun Google dibuat dengan alamat Yahoo. Google pernah
		// memverifikasinya, tapi tidak menjamin alamat itu masih milik orang
		// yang sama. Menautkannya bisa menyerahkan akun lama ke orang lain.
		return nil, nil, &dto.ApiError{StatusCode: fiber.ErrConflict,
			Message: "Email ini sudah terdaftar. Masuk dengan email dan kata sandi, atau pakai \"Lupa kata sandi\"."}
	}
	if !user.IsActive {
		return nil, nil, &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Account is deactivated"}
	}
	return s.selesaikanLogin(user, req.DeviceFingerprint, userAgent, baseURL)
}

func (s *AuthService) buatCustomerGoogle(p *googleauth.Profil) (*entity.User, *dto.ApiError) {
	acak := make([]byte, 32)
	if _, err := rand.Read(acak); err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal membuat akun"}
	}
	// Kata sandi acak yang tidak diketahui siapa pun: kolomnya NOT NULL, dan
	// akun Google tidak boleh bisa dimasuki lewat form kata sandi.
	hash, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(acak)), bcrypt.DefaultCost)
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal membuat akun"}
	}
	user := &entity.User{
		ID:       uuid.New().String(),
		Email:    p.Email,
		FullName: namaDariGoogle(p),
		Password: string(hash),
		Role:     enum.RoleUser,
		IsActive: true,
	}
	if err := s.Repo.Create(user); err != nil {
		// Dua klik bersamaan: yang kedua kalah di indeks unik email. Ambil
		// akun yang baru dibuat yang pertama.
		if lama, e2 := s.Repo.FindByEmail(p.Email); e2 == nil && lama.Role == enum.RoleUser {
			return lama, nil
		}
		// Email milik akun yang sudah dihapus (indeks unik ikut menghitungnya).
		s.Log.Error().Err(err).Str("email", p.Email).Msg("LoginGoogle: gagal membuat akun")
		return nil, &dto.ApiError{StatusCode: fiber.ErrConflict, Message: "Email ini tidak bisa dipakai. Hubungi toko."}
	}
	s.Log.Info().Str("email", p.Email).Msg("LoginGoogle: akun customer baru")
	return user, nil
}

// namaDariGoogle — nama lengkap wajib ≥ 3 karakter dan ≤ 100. Akun Google
// boleh tanpa nama; jatuh ke bagian depan email.
func namaDariGoogle(p *googleauth.Profil) string {
	nama := strings.TrimSpace(p.Nama)
	if utf8.RuneCountInString(nama) < 3 {
		nama = strings.SplitN(p.Email, "@", 2)[0]
	}
	if utf8.RuneCountInString(nama) > 100 {
		nama = string([]rune(nama)[:100])
	}
	return nama
}

// selesaikanLogin — sama dengan ekor Login(): gerbang perangkat lalu token.
func (s *AuthService) selesaikanLogin(user *entity.User, fingerprint, userAgent, baseURL string) (*dto.LoginResponse, *dto.DevicePendingResponse, *dto.ApiError) {
	if IsGatedRole(user.Role) {
		dev, approved, fail := s.Device.EnsureApproved(user, fingerprint, userAgent, baseURL)
		if fail != nil {
			return nil, nil, fail
		}
		if !approved {
			return nil, &dto.DevicePendingResponse{DeviceID: dev.ID, Fingerprint: dev.Fingerprint, Status: string(dev.Status)}, nil
		}
	}
	claims := &dto.JWTClaims{
		ID: user.ID, Email: user.Email, Fullname: user.FullName,
		Phone: user.PhoneNumber, Role: string(user.Role), Session: user.ID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: &jwt.NumericDate{Time: time.Now().Add(s.Configs.JwtAccessTokenExpiresIn)},
			IssuedAt:  &jwt.NumericDate{Time: time.Now()},
		},
	}
	token, err := util.MarshalClaims(s.Configs.JwtSecret, claims)
	if err != nil {
		return nil, nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: err.Error()}
	}
	return &dto.LoginResponse{
		AccessToken: token.TokenString,
		ExpiresIn:   int64(s.Configs.JwtAccessTokenExpiresIn.Seconds()),
		User:        s.toUserResponse(user),
	}, nil, nil
}
