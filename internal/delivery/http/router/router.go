package router

import (
	"context"
	"github.com/faizalramadhan/pos-be/internal/application/usecase"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"

	"github.com/faizalramadhan/pos-be/internal/delivery/http/handler"
	"github.com/gofiber/fiber/v2"
)

func UseRouter(ctx context.Context, r fiber.Router) {

	prefix := r.Group("/api/v1")

	// Setiap permintaan ber-token memeriksa akun ke database (aktif, belum
	// dicabut, role terkini). Lihat middleware.periksaAkun.
	middleware.PasangDBSesi(dbCabang(ctx))
	usecase.LupakanSesiAkun = middleware.LupakanCabangUser

	// Sitemap — mounted di root supaya bisa di-proxy dari nginx sebagai
	// /shop/sitemap.xml. Bukan di /api/v1 supaya URL bersih untuk crawler.
	sitemap := handler.NewSitemapController(ctx)
	r.Get("/sitemap.xml", sitemap.Sitemap)

	// Auth & Users
	UseAuthRouter(ctx, prefix)

	// Products, Categories, Suppliers
	UseProductRouter(ctx, prefix)
	UseCategoryRouter(ctx, prefix)
	UseSupplierRouter(ctx, prefix)

	// Orders & Refunds
	UseOrderRouter(ctx, prefix)
	UseRefundRouter(ctx, prefix)

	// Inventory (Stock Movements & Batches)
	UseInventoryRouter(ctx, prefix)

	// Purchase Invoices (Faktur Pembelian dari supplier — multi-line)
	UsePurchaseInvoiceRouter(ctx, prefix)

	// Pengeluaran operasional + Laporan Laba Rugi
	UseExpenseRouter(ctx, prefix)

	// Members
	UseMemberRouter(ctx, prefix)

	// Cash Sessions
	UseCashSessionRouter(ctx, prefix)

	// Audit Log
	UseAuditRouter(ctx, prefix)

	// Settings & Bank Accounts
	UseSettingsRouter(ctx, prefix)

	// Dashboard
	UseDashboardRouter(ctx, prefix)

	// Cashbook (Arus Kas — opening balance per bulan untuk laporan cash basis)
	UseCashbookRouter(ctx, prefix)

	// Upload
	UseUploadRouter(ctx, prefix)

	// Push Notifications
	UsePushRouter(ctx, prefix)

	// Redeemable Items (Katalog Tebus Poin — barang khusus untuk redeem)
	UseRedeemableRouter(ctx, prefix)

	// Capital Injections (Setoran Modal Owner — IN ke kas di luar penjualan)
	UseCapitalRouter(ctx, prefix)

	// Cabang (Tahap 1 multi-cabang, 2 Des 2026) — identitas cabang + data
	// publik untuk landing page tbksanti.id.
	UseBranchRouter(ctx, prefix)

	// E-commerce Admin (Bu Santi 20 Jul 2026) — panel manage produk online,
	// order online, dst. Terpisah scope dari POS staff.
	UseEcomAdminRouter(ctx, prefix)

	// E-commerce Public storefront (Fase 2) — no auth, browse produk publik.
	UseEcomPublicRouter(ctx, prefix)

	// E-commerce Customer (Fase 3) — cart, address, checkout, order tracking.
	UseEcomCustomerRouter(ctx, prefix)
}
