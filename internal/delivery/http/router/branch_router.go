package router

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/delivery/http/handler"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/gofiber/fiber/v2"
)

// UseBranchRouter — Tahap 1 multi-cabang (2 Des 2026).
//
//	GET  /branches/public  tanpa login, untuk landing page tbksanti.id
//	GET  /branches         superadmin, semua cabang termasuk yang nonaktif
//	PUT  /branches/:id     superadmin, ubah identitas cabang
//
//	POST /branches         superadmin, buka cabang baru (Tahap 4)
func UseBranchRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewBranchController(ctx)

	g := r.Group("/branches")
	g.Get("/public", ctrl.Public)
	g.Get("/", auth.AllowSuperAdmin(), ctrl.List)
	g.Post("/", auth.AllowSuperAdmin(), ctrl.Create)
	g.Put("/:id", auth.AllowSuperAdmin(), ctrl.Update)
}
