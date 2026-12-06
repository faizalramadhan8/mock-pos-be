package router

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/delivery/http/handler"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/gofiber/fiber/v2"
)

func UseAuthRouter(ctx context.Context, r fiber.Router) {

	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewAuthController(ctx)
	deviceCtrl := handler.NewDeviceController(ctx)

	authGroup := r.Group("/auth")
	// /auth/register PUBLIK DIHAPUS (2 Des 2026): menerima `role` apa pun
	// tanpa login, jadi siapa saja bisa membuat akun superadmin. Karyawan
	// dibuat lewat POST /users (admin), customer lewat /register-customer.
	// Public customer register — force role='user'. Bu Santi 21 Jul 2026.
	authGroup.Post("/register-customer", ctrl.RegisterCustomer)
	authGroup.Post("/login", ctrl.Login)
	// Login Google, customer saja (6 Des 2026). Config publik = Client ID.
	authGroup.Get("/google/config", ctrl.GoogleConfig)
	authGroup.Post("/google", ctrl.LoginGoogle)
	authGroup.Post("/logout", ctrl.Logout)
	authGroup.Get("/session", auth.AllowSemuaAkun(), ctrl.GetProfile)
	authGroup.Post("/change-password", auth.AllowSemuaAkun(), ctrl.ChangePassword)

	// Customer self-service (Sprint 2) — auth required, self-scoped (user
	// ID diambil dari JWT, tidak dari URL).
	authGroup.Patch("/me", auth.AllowSemuaAkun(), ctrl.UpdateProfile)
	authGroup.Post("/me/password", auth.AllowSemuaAkun(), ctrl.ChangeMyPassword)

	// Password reset via email OTP (public — customer lupa password).
	authGroup.Post("/password-reset/request", ctrl.RequestPasswordResetOTP)
	authGroup.Post("/password-reset/confirm", ctrl.ConfirmPasswordResetOTP)

	// Device binding: status polling is public (no token yet — user is still
	// trying to login). Approve/reject links are tapped by owner from
	// WhatsApp; auth is via the single-use token embedded in the URL.
	authGroup.Get("/devices/status", deviceCtrl.GetStatus)
	authGroup.Get("/devices/approve", deviceCtrl.Approve)
	authGroup.Get("/devices/reject", deviceCtrl.Reject)

	users := r.Group("/users", auth.AllowAdmins())
	users.Get("/", ctrl.GetAllUsers)
	users.Post("/", ctrl.Register)
	users.Put("/:id", ctrl.UpdateUser)
	users.Patch("/:id/toggle-active", ctrl.ToggleUserActive)
	users.Post("/:id/reset-password", ctrl.ResetPassword)
	users.Delete("/:id", ctrl.DeleteUser)
	users.Get("/:id/devices", deviceCtrl.List)
	users.Delete("/:id/devices/:device_id", deviceCtrl.Revoke)
	users.Post("/:id/devices/:device_id/approve", auth.AllowSuperAdmin(), deviceCtrl.EmergencyApprove)
}
