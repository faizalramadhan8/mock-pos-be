package router

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/delivery/http/handler"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/gofiber/fiber/v2"
)

func UseProductRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewProductController(ctx)

	products := r.Group("/products", auth.AllowAll(), middleware.CabangAktif(dbCabang(ctx)))
	products.Get("/", ctrl.GetAll)
	products.Get("/low-stock", ctrl.GetLowStock)
	products.Get("/next-sku", ctrl.NextSKU)
	products.Get("/sku/:sku", ctrl.GetBySKU)
	products.Get("/:id/price-history", ctrl.GetPriceHistory)
	products.Get("/:id", ctrl.GetByID)
	products.Post("/", auth.AllowInventoryWrite(), ctrl.Create)
	products.Put("/:id", auth.AllowInventoryWrite(), ctrl.Update)
	// PATCH /:id/stock (ubah stok dengan delta) DIHAPUS 5 Des 2026: tanpa
	// alasan, tanpa batas bawah, tanpa jejak Pergerakan Stok, dan tidak
	// dipakai FE mana pun. Ubah stok lewat POST /inventory/products/:id/
	// adjust-stock (Sesuaikan Stok), lihat CLAUDE.md "GORM Save + kolom atomic".
	products.Patch("/:id/toggle-active", auth.AllowAdmins(), ctrl.ToggleActive)
	products.Patch("/:id/redeemable", auth.AllowAdmins(), ctrl.SetRedeemable)
	// Price tier CRUD — admin only. Walk-in customer tidak terdampak;
	// tier hanya berlaku saat ada member aktif di cart.
	products.Get("/:id/tiers", ctrl.ListPriceTiers)
	products.Get("/:id/tier-history", auth.AllowAdmins(), ctrl.ListTierHistory)
	products.Post("/:id/tiers", auth.AllowAdmins(), ctrl.CreatePriceTier)
	products.Put("/:id/tiers/:tierId", auth.AllowAdmins(), ctrl.UpdatePriceTier)
	products.Delete("/:id/tiers/:tierId", auth.AllowAdmins(), ctrl.DeletePriceTier)
	products.Delete("/:id", auth.AllowAdmins(), ctrl.Delete)
}

func UseCategoryRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewCategoryController(ctx)

	categories := r.Group("/categories", auth.AllowAll(), middleware.CabangAktif(dbCabang(ctx)))
	categories.Get("/", ctrl.GetAll)
	categories.Post("/", auth.AllowAdmins(), ctrl.Create)
	categories.Put("/:id", auth.AllowAdmins(), ctrl.Update)
	categories.Delete("/:id", auth.AllowAdmins(), ctrl.Delete)
}

func UseSupplierRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewSupplierController(ctx)

	suppliers := r.Group("/suppliers", auth.AllowAll(), middleware.CabangAktif(dbCabang(ctx)))
	suppliers.Get("/", ctrl.GetAll)
	suppliers.Get("/:id", ctrl.GetByID)
	suppliers.Post("/", auth.AllowInventoryWrite(), ctrl.Create)
	suppliers.Put("/:id", auth.AllowInventoryWrite(), ctrl.Update)
	suppliers.Delete("/:id", auth.AllowAdmins(), ctrl.Delete)
}
