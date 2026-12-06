package router

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/delivery/http/handler"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/gofiber/fiber/v2"
)

func UseMemberRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewMemberController(ctx)

	members := r.Group("/members", auth.AllowAll(), middleware.CabangAktif(dbCabang(ctx)))
	members.Get("/", ctrl.GetAll)
	members.Get("/search", ctrl.SearchByPhone)
	members.Get("/:id/stats", auth.AllowAdmins(), ctrl.GetStats)
	members.Get("/:id/point-movements", ctrl.GetPointMovements)
	members.Post("/", ctrl.Create)
	members.Put("/:id", ctrl.Update)
	members.Delete("/:id", ctrl.Delete)
}

func UseCashSessionRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewCashSessionController(ctx)

	sessions := r.Group("/cash-sessions", auth.AllowCashier(), middleware.CabangAktif(dbCabang(ctx)))
	sessions.Get("/", ctrl.GetAll)
	sessions.Get("/open", ctrl.GetOpen)
	sessions.Post("/", ctrl.Open)
	sessions.Patch("/:id/close", ctrl.Close)
}

func UseAuditRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewAuditController(ctx)

	// Middleware di Group berlaku untuk SEMUA rute di dalamnya, jadi dulu
	// AllowAdmins di Group menolak POST kasir walau rutenya menambah
	// AllowAll: catatan aktivitas kasir (mis. buka laci, cetak ulang) tidak
	// pernah tersimpan. Sekarang dipasang per rute.
	audit := r.Group("/audit")
	audit.Get("/", auth.AllowAdmins(), ctrl.GetAll)
	audit.Post("/", auth.AllowKaryawan(), ctrl.Create)
}

func UseSettingsRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewSettingsController(ctx)

	settings := r.Group("/settings", auth.AllowAll(), middleware.CabangAktif(dbCabang(ctx)))
	settings.Get("/", ctrl.Get)
	settings.Put("/", auth.AllowAdmins(), ctrl.Update)
	settings.Post("/bank-accounts", auth.AllowAdmins(), ctrl.AddBankAccount)
	settings.Delete("/bank-accounts/:id", auth.AllowAdmins(), ctrl.DeleteBankAccount)
}

func UseDashboardRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewDashboardController(ctx)

	dashboard := r.Group("/dashboard", auth.AllowAll(), middleware.CabangAktif(dbCabang(ctx)))
	dashboard.Get("/", ctrl.Get)
}

// UseCashbookRouter — endpoint untuk Arus Kas opening balance per bulan.
// Admin-only (laporan keuangan sensitif). FE aggregate ledger client-side
// dari orders/expenses/invoices/refunds (sudah ada di stores) supaya tidak
// perlu endpoint aggregate baru di BE.
func UseCashbookRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewCashbookController(ctx)

	// SUPERADMIN ONLY (8 Sep 2026) — di-tighten dari AllowAdmins. Saldo awal
	// bulan = angka laporan Arus Kas yang Bu Santi mau rahasiakan dari admin.
	// Lihat capital_router.go untuk konteks lengkap.
	cashbook := r.Group("/cashbook", auth.AllowSuperAdmin(), middleware.CabangAktif(dbCabang(ctx)))
	cashbook.Get("/opening", ctrl.GetOpeningBalance)
	cashbook.Get("/opening/all", ctrl.ListOpeningBalances)
	cashbook.Post("/opening", ctrl.SetOpeningBalance)
}
