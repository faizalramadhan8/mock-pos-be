package usecase

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/domain/repository"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/database"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/email"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/googleauth"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type AuthService struct {
	Log     *zerolog.Logger
	Configs *config.Config
	Repo    *repository.AuthRepository
	Redis   *redis.Client
	Device  *DeviceService
	Email   *email.Client
	// Google — verifikator ID token login Google. Satu per service supaya
	// cache kunci publik Google bertahan antar permintaan.
	Google *googleauth.Verifikator
}

func NewAuthService(ctx context.Context, db *gorm.DB) *AuthService {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	redisInstance := ctx.Value(enum.RedisCtxKey).(*database.Redis)
	return &AuthService{
		Log:     logger,
		Repo:    repository.NewAuthRepository(ctx, db),
		Configs: configs,
		Redis:   redisInstance.GetRedisClient(ctx),
		Device:  NewDeviceService(ctx, db),
		Email:   email.NewClient(configs.BrevoAPIKey, configs.BrevoSenderEmail, configs.BrevoSenderName),
		Google:  googleauth.Baru(configs.GoogleClientID),
	}
}

// RegisterCustomer — public register untuk customer ecom (Bu Santi 21 Jul 2026).
// Force role='user' (ignore req.role kalau ada). Auto-login setelah register:
// return LoginResponse dengan JWT langsung supaya FE bisa redirect ke storefront
// tanpa 2nd request.
func (s *AuthService) RegisterCustomer(req dto.CustomerRegisterRequest) (*dto.LoginResponse, *dto.ApiError) {
	// Email + phone dedup check.
	exists, err := s.Repo.ExistsByEmail(req.Email)
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to check email"}
	}
	if exists {
		return nil, &dto.ApiError{StatusCode: fiber.ErrConflict, Message: "Email sudah terdaftar"}
	}
	if req.PhoneNumber != "" {
		exists, err = s.Repo.ExistsByPhone(req.PhoneNumber)
		if err != nil {
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to check phone"}
		}
		if exists {
			return nil, &dto.ApiError{StatusCode: fiber.ErrConflict, Message: "Nomor HP sudah terdaftar"}
		}
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to hash password"}
	}

	user := &entity.User{
		ID:          uuid.New().String(),
		Email:       req.Email,
		FullName:    req.FullName,
		PhoneNumber: req.PhoneNumber,
		Password:    string(hashedPassword),
		Role:        enum.RoleUser, // hardcode 'user' — cegah escalation via public endpoint
		IsActive:    true,
	}

	if err := s.Repo.Create(user); err != nil {
		s.Log.Error().Err(err).Msg("RegisterCustomer create failed")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to create user"}
	}

	// Issue JWT langsung (auto-login).
	claims := &dto.JWTClaims{
		ID: user.ID, Email: user.Email, Fullname: user.FullName,
		Phone: user.PhoneNumber, Role: string(user.Role), Session: user.ID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: &jwt.NumericDate{Time: time.Now().Add(s.Configs.JwtAccessTokenExpiresIn)},
			IssuedAt:  &jwt.NumericDate{Time: time.Now()},
		},
	}
	accessToken, err := util.MarshalClaims(s.Configs.JwtSecret, claims)
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: err.Error()}
	}

	return &dto.LoginResponse{
		AccessToken: accessToken.TokenString,
		ExpiresIn:   int64(s.Configs.JwtAccessTokenExpiresIn.Seconds()),
		User:        s.toUserResponse(user),
	}, nil
}

func (s *AuthService) Register(req dto.RegisterRequest, actor *dto.JWTClaims) (*dto.RegisterResponse, *dto.ApiError) {
	pelaku, fail := s.pelaku(actor)
	if fail != nil {
		return nil, fail
	}
	roleBaru := req.Role
	if roleBaru == "" {
		roleBaru = string(enum.RoleUser)
	}
	cabang, fail := s.cabangKaryawan(roleBaru, req.BranchID)
	if fail != nil {
		return nil, fail
	}
	if fail := bolehMemberiRole(pelaku, roleBaru, cabang); fail != nil {
		return nil, fail
	}

	exists, err := s.Repo.ExistsByEmail(req.Email)
	if err != nil {
		s.Log.Error().Msg(err.Error())
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to check email availability",
		}
	}
	if exists {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrConflict,
			Message:    "Email already registered",
		}
	}

	if req.PhoneNumber != "" {
		exists, err = s.Repo.ExistsByPhone(req.PhoneNumber)
		if err != nil {
			s.Log.Error().Msg(err.Error())
			return nil, &dto.ApiError{
				StatusCode: fiber.ErrInternalServerError,
				Message:    "Failed to check phone availability",
			}
		}
		if exists {
			return nil, &dto.ApiError{
				StatusCode: fiber.ErrConflict,
				Message:    "Phone number already registered",
			}
		}
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		s.Log.Error().Msg(err.Error())
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to hash password",
		}
	}

	role := enum.RoleUser
	if req.Role != "" {
		role = enum.Role(req.Role)
	}

	user := &entity.User{
		ID:          uuid.New().String(),
		Email:       req.Email,
		FullName:    req.FullName,
		PhoneNumber: req.PhoneNumber,
		Password:    string(hashedPassword),
		Role:        role,
		NIK:         req.NIK,
		IsActive:    true,
		BranchID:    cabang,
	}

	if req.DateOfBirth != "" {
		parsed := util.ParseDateOnly(req.DateOfBirth)
		if dob, err := time.Parse("2006-01-02", parsed); err == nil {
			user.DateOfBirth = &dob
		}
	}

	if err := s.Repo.Create(user); err != nil {
		s.Log.Error().Msg(err.Error())
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to create user",
		}
	}

	response := &dto.RegisterResponse{
		ID:       user.ID,
		Email:    user.Email,
		FullName: user.FullName,
		Role:     string(user.Role),
	}

	return response, nil
}

func (s *AuthService) Login(req dto.LoginRequest, userAgent, baseURL string) (*dto.LoginResponse, *dto.DevicePendingResponse, *dto.ApiError) {
	// Email tak terdaftar dan password salah dijawab SAMA (5 Des 2026): dulu
	// "User not found" (404) vs "Invalid credentials" (401), sehingga siapa
	// pun bisa menebak email mana yang punya akun. Status nonaktif baru
	// diberitahukan setelah password terbukti benar.
	user, err := s.Repo.FindByEmail(req.Email)
	if err != nil {
		_ = bcrypt.CompareHashAndPassword(hashPengganti, []byte(req.Password))
		return nil, nil, &dto.ApiError{StatusCode: fiber.ErrUnauthorized, Message: "Invalid credentials"}
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		return nil, nil, &dto.ApiError{StatusCode: fiber.ErrUnauthorized, Message: "Invalid credentials"}
	}
	if !user.IsActive {
		return nil, nil, &dto.ApiError{
			StatusCode: fiber.ErrForbidden,
			Message:    "Account is deactivated",
		}
	}

	// Device binding check — only gates cashier/staff/user roles.
	// superadmin/admin bypass so owner keeps emergency access.
	if IsGatedRole(user.Role) {
		dev, approved, fail := s.Device.EnsureApproved(user, req.DeviceFingerprint, userAgent, baseURL)
		if fail != nil {
			return nil, nil, fail
		}
		if !approved {
			return nil, &dto.DevicePendingResponse{
				DeviceID:    dev.ID,
				Fingerprint: dev.Fingerprint,
				Status:      string(dev.Status),
			}, nil
		}
	}

	claims := &dto.JWTClaims{
		ID:       user.ID,
		Email:    user.Email,
		Fullname: user.FullName,
		Phone:    user.PhoneNumber,
		Role:     string(user.Role),
		Session:  user.ID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: &jwt.NumericDate{
				Time: time.Now().Add(s.Configs.JwtAccessTokenExpiresIn),
			},
			IssuedAt: &jwt.NumericDate{
				Time: time.Now(),
			},
		},
	}

	accessToken, err := util.MarshalClaims(s.Configs.JwtSecret, claims)
	if err != nil {
		return nil, nil, &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    err.Error(),
		}
	}

	userResponse := dto.LoginResponse{
		AccessToken: accessToken.TokenString,
		ExpiresIn:   int64(s.Configs.JwtAccessTokenExpiresIn.Seconds()),
		User:        s.toUserResponse(user),
	}

	return &userResponse, nil, nil
}

func (s *AuthService) toUserResponse(user *entity.User) dto.UserResponse {
	resp := dto.UserResponse{
		ID:        user.ID,
		Email:     user.Email,
		FullName:  user.FullName,
		Phone:     user.PhoneNumber,
		Role:      string(user.Role),
		NIK:       user.NIK,
		IsActive:  user.IsActive,
		Initials:  getInitials(user.FullName),
		CreatedAt: user.CreatedAt.Format(time.RFC3339),
	}
	resp.BranchID, resp.BranchSlug, resp.BranchName = s.isiCabang(user.BranchID)
	if user.DateOfBirth != nil {
		dob := user.DateOfBirth.Format("2006-01-02")
		resp.DateOfBirth = &dob
	}
	return resp
}

func getInitials(name string) string {
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return ""
	}
	initials := string([]rune(parts[0])[0])
	if len(parts) > 1 {
		initials += string([]rune(parts[len(parts)-1])[0])
	}
	return strings.ToUpper(initials)
}

func (s *AuthService) GetSession(claims *dto.JWTClaims) (*dto.UserSessions, *dto.ApiError) {
	ctx := context.Background()
	cacheKey := kunciSesi(claims.ID)

	cachedData, err := s.Redis.Get(ctx, cacheKey).Result()
	if err == nil && cachedData != "" {
		var session dto.UserSessions
		if err := json.Unmarshal([]byte(cachedData), &session); err == nil {
			s.Log.Info().Msgf("Session cache hit for user: %s", claims.ID)
			return &session, nil
		}
		s.Log.Warn().Err(err).Msg("Failed to unmarshal cached session")
	}

	s.Log.Info().Msgf("Session cache miss for user: %s, fetching from DB", claims.ID)
	user, err := s.Repo.FindByID(claims.ID)
	if err != nil {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrNotFound,
			Message:    err.Error(),
		}
	}

	session := dto.UserSessions{
		ID:       user.ID,
		FullName: user.FullName,
		Role:     string(user.Role),
	}
	session.BranchID, session.BranchSlug, session.BranchName = s.isiCabang(user.BranchID)

	sessionJSON, err := json.Marshal(session)
	if err == nil {
		if err := s.Redis.Set(ctx, cacheKey, sessionJSON, time.Hour).Err(); err != nil {
			s.Log.Warn().Err(err).Msg("Failed to cache session")
		} else {
			s.Log.Info().Msgf("Session cached for user: %s", claims.ID)
		}
	}

	return &session, nil
}

func (s *AuthService) Logout() *dto.ApiError {
	s.Log.Info().Msg("User logged out successfully")
	return nil
}

// GetAllUsers — superadmin melihat semua akun. Admin hanya karyawan
// cabangnya sendiri (Tahap 2b): dulu admin menerima SEMUA akun, termasuk
// email dan nomor HP seluruh customer toko online.
func (s *AuthService) GetAllUsers(actor *dto.JWTClaims) ([]dto.UserResponse, *dto.ApiError) {
	pelaku, fail := s.pelaku(actor)
	if fail != nil {
		return nil, fail
	}
	users, err := s.Repo.FindAll()
	if err != nil {
		s.Log.Error().Err(err).Msg("Failed to fetch users")
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to fetch users",
		}
	}

	var result []dto.UserResponse
	for _, u := range users {
		if string(pelaku.Role) != "superadmin" {
			if pelaku.BranchID == nil || u.BranchID == nil || *u.BranchID != *pelaku.BranchID {
				continue
			}
		}
		result = append(result, s.toUserResponse(&u))
	}
	return result, nil
}

func (s *AuthService) UpdateUser(id string, req dto.UpdateUserRequest, actor *dto.JWTClaims) (*dto.UserResponse, *dto.ApiError) {
	user, err := s.Repo.FindByID(id)
	if err != nil {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrNotFound,
			Message:    "User not found",
		}
	}
	pelaku, fail := s.pelaku(actor)
	if fail != nil {
		return nil, fail
	}
	if fail := bolehKelola(pelaku, user); fail != nil {
		return nil, fail
	}
	// Role + cabang yang AKAN berlaku, diperiksa bersama: mengganti role ke
	// kasir tanpa cabang, atau memindah cabang ke cabang online, ditolak.
	roleBaru := string(user.Role)
	if req.Role != "" {
		roleBaru = req.Role
	}
	cabangBaru := ""
	if req.BranchID != nil {
		cabangBaru = *req.BranchID
	} else if user.BranchID != nil {
		cabangBaru = *user.BranchID
	}
	cabang, fail := s.cabangKaryawan(roleBaru, cabangBaru)
	if fail != nil {
		return nil, fail
	}
	if fail := bolehMemberiRole(pelaku, roleBaru, cabang); fail != nil {
		return nil, fail
	}
	user.BranchID = cabang

	if req.FullName != "" {
		user.FullName = req.FullName
	}
	if req.PhoneNumber != "" {
		user.PhoneNumber = req.PhoneNumber
	}
	if req.Role != "" {
		user.Role = enum.Role(req.Role)
	}
	if req.NIK != "" {
		user.NIK = req.NIK
	}
	if req.DateOfBirth != "" {
		parsed := util.ParseDateOnly(req.DateOfBirth)
		if dob, err := time.Parse("2006-01-02", parsed); err == nil {
			user.DateOfBirth = &dob
		}
	}

	if err := s.Repo.Update(user); err != nil {
		s.Log.Error().Err(err).Msg("Failed to update user")
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to update user",
		}
	}
	// Sesi di-cache 1 jam. Tanpa ini karyawan yang dipindah cabang tetap
	// diarahkan ke cabang lama sampai cache-nya kedaluwarsa.
	s.lupakanSesi(user.ID)

	resp := s.toUserResponse(user)
	return &resp, nil
}

// kunciSesi — "v2" sejak sesi membawa cabang (2 Des 2026): cache lama
// tanpa kolom cabang tidak boleh terbaca setelah deploy.
func kunciSesi(userID string) string {
	return fmt.Sprintf("user:session:v2:%s", userID)
}

func (s *AuthService) lupakanSesi(userID string) {
	if s.Redis == nil {
		return
	}
	if err := s.Redis.Del(context.Background(), kunciSesi(userID)).Err(); err != nil {
		s.Log.Warn().Err(err).Str("user", userID).Msg("hapus cache sesi gagal")
	}
}

func (s *AuthService) ToggleUserActive(id string, actor *dto.JWTClaims) (*dto.UserResponse, *dto.ApiError) {
	user, err := s.Repo.FindByID(id)
	if err == nil {
		pelaku, fail := s.pelaku(actor)
		if fail != nil {
			return nil, fail
		}
		if fail := bolehKelola(pelaku, user); fail != nil {
			return nil, fail
		}
	}
	if err != nil {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrNotFound,
			Message:    "User not found",
		}
	}

	user.IsActive = !user.IsActive
	if err := s.Repo.Update(user); err != nil {
		s.Log.Error().Err(err).Msg("Failed to toggle user active status")
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to update user",
		}
	}

	// Akun yang dinonaktifkan tidak boleh tetap terbaca aktif dari cache sesi.
	s.lupakanSesi(user.ID)

	resp := s.toUserResponse(user)
	return &resp, nil
}

func (s *AuthService) ResetPassword(id string, req dto.ResetPasswordRequest, actor *dto.JWTClaims) *dto.ApiError {
	user, err := s.Repo.FindByID(id)
	if err == nil {
		pelaku, fail := s.pelaku(actor)
		if fail != nil {
			return fail
		}
		if fail := bolehKelola(pelaku, user); fail != nil {
			return fail
		}
	}
	if err != nil {
		return &dto.ApiError{
			StatusCode: fiber.ErrNotFound,
			Message:    "User not found",
		}
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to hash password",
		}
	}

	user.Password = string(hashedPassword)
	// Password di-reset admin = token lama karyawan itu berhenti berlaku.
	cabut := time.Now()
	user.SesiDicabutAt = &cabut
	if err := s.Repo.Update(user); err != nil {
		return &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to reset password",
		}
	}

	LupakanSesiAkun(user.ID)
	return nil
}

// UpdateCustomerProfile — self-service update terbatas ke field aman
// (fullname, phone). Cegah customer manipulate role/email/isActive via
// endpoint ini. Email tidak boleh diubah karena dipakai sebagai login key
// + jadi anchor password reset — kalau perlu ganti email, harus support tiket.
func (s *AuthService) UpdateCustomerProfile(userID string, req dto.CustomerProfileUpdateRequest) (*dto.UserResponse, *dto.ApiError) {
	user, err := s.Repo.FindByID(userID)
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "User not found"}
	}
	if req.FullName != "" {
		user.FullName = req.FullName
	}
	if req.PhoneNumber != "" {
		user.PhoneNumber = req.PhoneNumber
	}
	if err := s.Repo.Update(user); err != nil {
		s.Log.Error().Err(err).Msg("Failed to update customer profile")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to update profile"}
	}
	resp := s.toUserResponse(user)
	return &resp, nil
}

// SendPasswordResetOTP — generate 6-digit OTP, store di Redis (10min TTL),
// kirim ke email via Brevo. Rate-limit 60s per email supaya tidak spam.
//
// Return apiError HANYA untuk internal logging — handler tetap balik 200 ke
// user (silent-succeed pattern) supaya attacker tidak bisa enumerate email.
func (s *AuthService) SendPasswordResetOTP(emailAddr string) *dto.ApiError {
	ctx := context.Background()

	// Rate limit — cegah spam via loop.
	rlKey := "pwd_reset_rl:" + strings.ToLower(emailAddr)
	if exists, _ := s.Redis.Get(ctx, rlKey).Result(); exists != "" {
		return &dto.ApiError{StatusCode: fiber.ErrTooManyRequests, Message: "rate limited"}
	}

	user, err := s.Repo.FindByEmail(emailAddr)
	if err != nil || user == nil {
		// Email tidak terdaftar — jawaban SAMA dengan email terdaftar. Komentar
		// lama sudah berniat "jangan leak", tapi kodenya mengembalikan 404,
		// jadi siapa pun bisa menebak email mana yang punya akun.
		s.Redis.Set(ctx, rlKey, "1", 60*time.Second)
		return nil
	}

	// Generate OTP 6 digit. Pakai crypto/rand di production biar unpredictable;
	// util.RandomDigits di codebase belum ada, jadi kita ambil pattern dari
	// existing device_usecase token generation.
	otp := generate6DigitOTP()

	otpKey := "pwd_reset_otp:" + strings.ToLower(emailAddr)
	if err := s.Redis.Set(ctx, otpKey, otp, 10*time.Minute).Err(); err != nil {
		s.Log.Error().Err(err).Msg("failed to store password reset OTP")
		return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "failed to prepare OTP"}
	}
	// Set rate-limit marker.
	s.Redis.Set(ctx, rlKey, "1", 60*time.Second)
	// Kode baru = jatah salah baru.
	s.Redis.Del(ctx, "pwd_reset_fail:"+strings.ToLower(emailAddr))

	// Kirim email — best-effort di goroutine supaya tidak block request.
	name := user.FullName
	if name == "" {
		name = "Customer"
	}
	subject := "Kode reset password TBK Santi"
	html := fmt.Sprintf(`<div style="font-family:Arial,sans-serif;max-width:480px;margin:0 auto;padding:24px;">
<h2 style="color:#C4302B;margin:0 0 12px">Reset Password</h2>
<p>Hai %s,</p>
<p>Kamu meminta reset password akun TBK Santi. Masukkan kode berikut di halaman reset:</p>
<div style="background:#f7e8e6;border-radius:12px;padding:20px;margin:20px 0;text-align:center;">
  <span style="font-size:32px;font-weight:900;letter-spacing:8px;color:#C4302B;">%s</span>
</div>
<p style="color:#666;font-size:13px">Kode berlaku 10 menit. Kalau kamu tidak meminta reset ini, abaikan email ini — password kamu tetap aman.</p>
<p style="color:#999;font-size:12px;margin-top:24px">Toko Bahan Kue Santi · tbksanti.id</p>
</div>`, name, otp)
	text := fmt.Sprintf("Kode reset password TBK Santi: %s\nBerlaku 10 menit. Kalau kamu tidak minta, abaikan email ini.", otp)

	go func() {
		if err := s.Email.Send(emailAddr, name, subject, html, text); err != nil {
			s.Log.Warn().Err(err).Str("email", emailAddr).Msg("failed to send OTP email")
		}
	}()

	return nil
}

// ConfirmPasswordResetOTP — verify OTP dari Redis, set password baru,
// invalidate OTP + rate-limit key supaya tidak reuse.
// batasSalahOTPHarian — total kode OTP salah per email per 24 jam.
const batasSalahOTPHarian = 20

// LupakanSesiAkun — dipasang router ke middleware.LupakanCabangUser.
// Usecase tidak mengimpor middleware; tanpa kait ini sesi yang dicabut
// (reset password) baru berhenti setelah cache 30 detik kedaluwarsa.
var LupakanSesiAkun = func(userID string) {}

// hashPengganti — dibandingkan saat email tidak terdaftar, supaya waktu
// jawab login sama dengan password salah (tanpa ini selisih waktu bcrypt
// membocorkan email mana yang punya akun).
var hashPengganti, _ = bcrypt.GenerateFromPassword([]byte("bukan-password-siapa-pun"), bcrypt.DefaultCost)

func (s *AuthService) ConfirmPasswordResetOTP(req dto.PasswordResetConfirmOTP) *dto.ApiError {
	ctx := context.Background()
	otpKey := "pwd_reset_otp:" + strings.ToLower(req.Email)
	stored, err := s.Redis.Get(ctx, otpKey).Result()
	if err != nil || stored == "" {
		return &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "OTP tidak valid atau sudah expired"}
	}
	// Maksimal 5 kali salah per kode, lalu kodenya hangus (temuan keamanan
	// 5 Des 2026). Dulu tanpa batas: kode 6 digit berlaku 10 menit bisa
	// ditebak habis, termasuk untuk akun superadmin.
	failKey := "pwd_reset_fail:" + strings.ToLower(req.Email)
	// Batas HARIAN di samping batas per kode. Penghitung per kode dihapus
	// tiap kode baru diminta (boleh tiap 60 detik), jadi tanpa ini penebak
	// mendapat ~7.200 tebakan sehari. Penghitung harian tidak ikut dihapus.
	hariKey := "pwd_reset_fail_hari:" + strings.ToLower(req.Email)
	if n, _ := s.Redis.Get(ctx, hariKey).Int(); n >= batasSalahOTPHarian {
		return &dto.ApiError{StatusCode: fiber.ErrTooManyRequests, Message: "Terlalu banyak percobaan hari ini. Coba lagi besok."}
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(req.OTP)) != 1 {
		if h, _ := s.Redis.Incr(ctx, hariKey).Result(); h == 1 {
			s.Redis.Expire(ctx, hariKey, 24*time.Hour)
		}
		n, _ := s.Redis.Incr(ctx, failKey).Result()
		s.Redis.Expire(ctx, failKey, 10*time.Minute)
		if n >= 5 {
			s.Redis.Del(ctx, otpKey)
			return &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Terlalu banyak percobaan. Minta kode baru."}
		}
		return &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Kode OTP salah"}
	}

	user, err := s.Repo.FindByEmail(req.Email)
	if err != nil || user == nil {
		return &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Akun tidak ditemukan"}
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to hash password"}
	}
	user.Password = string(hashed)
	// Reset password = semua token lama berhenti berlaku (migration 000089):
	// orang me-reset biasanya karena curiga akunnya dipakai orang lain.
	cabut := time.Now()
	user.SesiDicabutAt = &cabut
	if err := s.Repo.Update(user); err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to save password"}
	}

	// Consume OTP + clear rate limit (biar user bisa login langsung).
	s.Redis.Del(ctx, otpKey)
	s.Redis.Del(ctx, failKey)
	s.Redis.Del(ctx, hariKey)
	LupakanSesiAkun(user.ID)
	s.Redis.Del(ctx, "pwd_reset_rl:"+strings.ToLower(req.Email))

	return nil
}

// generate6DigitOTP — dari crypto/rand (5 Des 2026). Dulu dari jam +
// beberapa bit UUID, yang bisa diperkirakan.
func generate6DigitOTP() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return fmt.Sprintf("%06d", time.Now().UnixNano()%1_000_000)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

func (s *AuthService) ChangePassword(userID string, req dto.ChangePasswordRequest) *dto.ApiError {
	user, err := s.Repo.FindByID(userID)
	if err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "User not found"}
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.CurrentPassword)); err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrUnauthorized, Message: "Password lama salah"}
	}

	hashed, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to hash password"}
	}

	user.Password = string(hashed)
	if err := s.Repo.Update(user); err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to update password"}
	}
	return nil
}

func (s *AuthService) DeleteUser(id string, actor *dto.JWTClaims) *dto.ApiError {
	target, err := s.Repo.FindByID(id)
	if err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "User not found"}
	}
	pelaku, fail := s.pelaku(actor)
	if fail != nil {
		return fail
	}
	if fail := bolehKelola(pelaku, target); fail != nil {
		return fail
	}
	if err := s.Repo.Delete(id); err != nil {
		s.Log.Error().Err(err).Msg("Failed to delete user")
		return &dto.ApiError{
			StatusCode: fiber.ErrInternalServerError,
			Message:    "Failed to delete user",
		}
	}
	return nil
}
