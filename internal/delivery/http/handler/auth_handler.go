package handler

import (
	"context"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/application/usecase"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/gofiber/fiber/v2"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type AuthController struct {
	Log         *zerolog.Logger
	AuthService *usecase.AuthService
}

func NewAuthController(ctx context.Context) *AuthController {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	db := ctx.Value(enum.GormCtxKey).(*gorm.DB)
	return &AuthController{
		Log:         logger,
		AuthService: usecase.NewAuthService(ctx, db),
	}
}

// RegisterCustomer — public endpoint untuk customer daftar akun ecom.
// Force role='user' di usecase (cegah escalation). Return LoginResponse
// dengan JWT langsung untuk auto-login setelah register. Bu Santi 21 Jul 2026.
func (ctrl *AuthController) RegisterCustomer(c *fiber.Ctx) error {
	var req dto.CustomerRegisterRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error(),
		})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err,
		})
	}
	resp, fail := ctrl.AuthService.RegisterCustomer(req)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message,
		})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Registration successful", Body: resp})
}

// GoogleConfig — Client ID untuk tombol "Masuk dengan Google" (publik).
func (ctrl *AuthController) GoogleConfig(c *fiber.Ctx) error {
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK",
		Body: fiber.Map{"client_id": ctrl.AuthService.GoogleClientID()}})
}

// LoginGoogle — tukar ID token Google dengan token kita. Customer saja.
func (ctrl *AuthController) LoginGoogle(c *fiber.Ctx) error {
	var req dto.GoogleLoginRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.StatusBadRequest, Message: "Body tidak valid"})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.StatusBadRequest, Message: "Token Google wajib", Error: err})
	}
	resp, pending, fail := ctrl.AuthService.LoginGoogle(req, c.Get(fiber.HeaderUserAgent), extractBaseURL(c))
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message,
		})
	}
	if pending != nil {
		return c.Status(fiber.StatusAccepted).JSON(dto.ApiResponse{
			Code: fiber.StatusAccepted, Message: "Menunggu persetujuan owner.", Body: pending,
		})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Login successful", Body: resp})
}

func (ctrl *AuthController) Register(c *fiber.Ctx) error {
	var req dto.RegisterRequest

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code:    fiber.ErrUnprocessableEntity.Code,
			Message: fiber.ErrUnprocessableEntity.Message,
			Error:   err.Error(),
		})
	}

	// Jangan log req utuh: isinya password mentah (6 Des 2026).
	ctrl.Log.Info().Msgf("User register: %s", req.Email)

	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code:    fiber.ErrBadRequest.Code,
			Message: fiber.ErrBadRequest.Message,
			Error:   err,
		})
	}

	resp, fail := ctrl.AuthService.Register(req, sesiDari(c))
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}

	ctrl.Log.Info().Msg("successfuly register user")

	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "successfully",
		Body:    resp,
	})
}

func (ctrl *AuthController) Login(c *fiber.Ctx) error {
	var req dto.LoginRequest

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code:    fiber.ErrUnprocessableEntity.Code,
			Message: fiber.ErrUnprocessableEntity.Message,
			Error:   err.Error(),
		})
	}

	// Jangan log req utuh: isinya password mentah (6 Des 2026).
	ctrl.Log.Info().Msgf("User login: %s", req.Email)

	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code:    fiber.ErrBadRequest.Code,
			Message: fiber.ErrBadRequest.Message,
			Error:   err,
		})
	}

	resp, pending, fail := ctrl.AuthService.Login(req, c.Get(fiber.HeaderUserAgent), extractBaseURL(c))
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}

	// Device awaiting owner approval — return 202 so frontend can poll.
	if pending != nil {
		ctrl.Log.Info().Msgf("Login pending device approval: user=%s device=%s", req.Email, pending.DeviceID)
		return c.Status(fiber.StatusAccepted).JSON(dto.ApiResponse{
			Code:    fiber.StatusAccepted,
			Message: "Menunggu persetujuan owner. Cek WhatsApp owner untuk approve.",
			Body:    pending,
		})
	}

	ctrl.Log.Info().Msg("successfuly login user")
	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "successfully",
		Body:    resp,
	})
}

func (ctrl *AuthController) GetProfile(c *fiber.Ctx) error {
	claims := c.Locals("session").(*dto.JWTClaims)

	profile, fail := ctrl.AuthService.GetSession(claims)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}

	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "successfully",
		Body:    profile,
	})
}

func (ctrl *AuthController) Logout(c *fiber.Ctx) error {
	ctrl.Log.Info().Msg("User logout")

	if fail := ctrl.AuthService.Logout(); fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}

	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "Logged out successfully",
	})
}

func (ctrl *AuthController) GetAllUsers(c *fiber.Ctx) error {
	users, fail := ctrl.AuthService.GetAllUsers(sesiDari(c))
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}

	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "successfully",
		Body:    users,
	})
}

func (ctrl *AuthController) UpdateUser(c *fiber.Ctx) error {
	id := c.Params("id")
	var req dto.UpdateUserRequest

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code:    fiber.ErrUnprocessableEntity.Code,
			Message: fiber.ErrUnprocessableEntity.Message,
			Error:   err.Error(),
		})
	}

	resp, fail := ctrl.AuthService.UpdateUser(id, req, sesiDari(c))
	// Cache cabang di middleware (60 dtk) dilupakan, supaya pemindahan
	// cabang / penonaktifan langsung berlaku.
	middleware.LupakanCabangUser(id)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}

	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "successfully",
		Body:    resp,
	})
}

func (ctrl *AuthController) ToggleUserActive(c *fiber.Ctx) error {
	id := c.Params("id")

	resp, fail := ctrl.AuthService.ToggleUserActive(id, sesiDari(c))
	// Cache cabang di middleware (60 dtk) dilupakan, supaya pemindahan
	// cabang / penonaktifan langsung berlaku.
	middleware.LupakanCabangUser(id)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}

	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "successfully",
		Body:    resp,
	})
}

func (ctrl *AuthController) ChangePassword(c *fiber.Ctx) error {
	claims := c.Locals("session").(*dto.JWTClaims)
	var req dto.ChangePasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}
	if fail := ctrl.AuthService.ChangePassword(claims.ID, req); fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Password berhasil diubah"})
}

func (ctrl *AuthController) ResetPassword(c *fiber.Ctx) error {
	id := c.Params("id")
	var req dto.ResetPasswordRequest

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code:    fiber.ErrUnprocessableEntity.Code,
			Message: fiber.ErrUnprocessableEntity.Message,
			Error:   err.Error(),
		})
	}

	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code:    fiber.ErrBadRequest.Code,
			Message: fiber.ErrBadRequest.Message,
			Error:   err,
		})
	}

	if fail := ctrl.AuthService.ResetPassword(id, req, sesiDari(c)); fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}

	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "Password reset successfully",
	})
}

func (ctrl *AuthController) DeleteUser(c *fiber.Ctx) error {
	id := c.Params("id")

	if fail := ctrl.AuthService.DeleteUser(id, sesiDari(c)); fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code:    fail.StatusCode.Code,
			Message: fail.StatusCode.Message,
			Error:   fail.Message,
		})
	}
	middleware.LupakanCabangUser(id)

	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "User deleted successfully",
	})
}

// ─── Customer self-service (Sprint 2) ─────────────────────────────

// UpdateProfile — customer edit fullname/phone. Ambil ID dari JWT claims
// (self-service, tidak ada param id).
func (ctrl *AuthController) UpdateProfile(c *fiber.Ctx) error {
	claims := c.Locals("session").(*dto.JWTClaims)
	var req dto.CustomerProfileUpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code: fiber.ErrUnprocessableEntity.Code, Message: "Invalid body", Error: err.Error(),
		})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code: fiber.ErrBadRequest.Code, Message: "Invalid input", Error: err,
		})
	}
	resp, fail := ctrl.AuthService.UpdateCustomerProfile(claims.ID, req)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message,
		})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Profile updated", Body: resp})
}

// ChangeMyPassword — customer ganti password (butuh password lama untuk
// confirm identity). Reuse ChangePassword usecase.
func (ctrl *AuthController) ChangeMyPassword(c *fiber.Ctx) error {
	claims := c.Locals("session").(*dto.JWTClaims)
	var req dto.ChangePasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code: fiber.ErrUnprocessableEntity.Code, Message: "Invalid body", Error: err.Error(),
		})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code: fiber.ErrBadRequest.Code, Message: "Invalid input", Error: err,
		})
	}
	if fail := ctrl.AuthService.ChangePassword(claims.ID, req); fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message,
		})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Password changed"})
}

// RequestPasswordResetOTP — public. Kirim OTP 6 digit ke email via Brevo.
// Store OTP di Redis dengan TTL 10 menit. Rate limit: 1 request per 60s per email.
// Response TIDAK boleh leak "email exists or not" — selalu return 200 supaya
// attacker tidak bisa enumerate valid emails.
func (ctrl *AuthController) RequestPasswordResetOTP(c *fiber.Ctx) error {
	var req dto.PasswordResetRequestOTP
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code: fiber.ErrUnprocessableEntity.Code, Message: "Invalid body", Error: err.Error(),
		})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code: fiber.ErrBadRequest.Code, Message: "Invalid input", Error: err,
		})
	}
	// Best-effort — silent-succeed pattern.
	if fail := ctrl.AuthService.SendPasswordResetOTP(req.Email); fail != nil {
		// Log internal tapi jangan expose ke user.
		ctrl.Log.Warn().Str("email", req.Email).Str("err", fail.Message).Msg("password reset request handled internally")
	}
	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "Kalau email terdaftar, OTP akan dikirim. Cek inbox dan folder spam.",
	})
}

// ConfirmPasswordResetOTP — verify OTP + set password baru. Consume OTP
// (delete dari Redis) supaya tidak bisa reuse.
func (ctrl *AuthController) ConfirmPasswordResetOTP(c *fiber.Ctx) error {
	var req dto.PasswordResetConfirmOTP
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{
			Code: fiber.ErrUnprocessableEntity.Code, Message: "Invalid body", Error: err.Error(),
		})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code: fiber.ErrBadRequest.Code, Message: "Invalid input", Error: err,
		})
	}
	if fail := ctrl.AuthService.ConfirmPasswordResetOTP(req); fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message,
		})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Password berhasil di-reset. Silakan login."})
}

// sesiDari — klaim JWT pemanggil, atau nil kalau rute tidak melewati
// middleware auth. Usecase menolak nil dengan 401.
func sesiDari(c *fiber.Ctx) *dto.JWTClaims {
	v, _ := c.Locals("session").(*dto.JWTClaims)
	return v
}

// peranDari — role pemanggil, atau "" kalau rute tanpa auth.
func peranDari(c *fiber.Ctx) string {
	if v, ok := c.Locals("session").(*dto.JWTClaims); ok && v != nil {
		return v.Role
	}
	return ""
}
