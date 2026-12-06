package router

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/delivery/http/handler"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/gofiber/fiber/v2"
)

func UseOrderRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewOrderController(ctx)

	orders := r.Group("/orders", auth.AllowAll(), middleware.CabangAktif(dbCabang(ctx)))
	orders.Get("/", ctrl.GetAll)
	orders.Get("/stats", ctrl.GetStats)
	orders.Get("/aggregate", ctrl.Aggregate)
	orders.Get("/:id", ctrl.GetByID)
	orders.Post("/", auth.AllowCashier(), ctrl.Create)
	orders.Patch("/:id/cancel", auth.AllowAdmins(), ctrl.Cancel)
	// Ubah metode bayar order completed. Bu Santi 12 Jul 2026 (admin only),
	// diperluas ke kasir + staff 19 Jul 2026 karena kasir toko yang input
	// tahu paling cepat kalau salah pilih method, cegah "batal + input ulang"
	// yang ribet. Audit trail (payment_method_edited) tetap kerekam siapa
	// ubah + alasan → Bu Santi bisa monitor via Settings → Aktivitas.
	orders.Patch("/:id/payments", auth.AllowCashier(), ctrl.EditPayments)
	orders.Post("/:id/send-wa", auth.AllowCashier(), ctrl.ResendWA)

	// Pending order flow — kasir can create pending, mark paid, cancel, and
	// resend invoice. All routes require cashier-level (or higher) access.
	orders.Post("/pending", auth.AllowCashier(), ctrl.CreatePending)
	orders.Post("/:id/mark-paid", auth.AllowCashier(), ctrl.MarkAsPaid)
	orders.Post("/:id/cancel-pending", auth.AllowCashier(), ctrl.CancelPending)
	orders.Post("/:id/resend-invoice", auth.AllowCashier(), ctrl.ResendPendingInvoice)

	// Pesanan online di kasir (6 Des 2026) — semua karyawan cabang. Aturan
	// siapa boleh apa (kasir tidak boleh membatalkan, konfirmasi lunas wajib
	// ada bukti) ada di usecase UbahStatusDariKasir, bukan di sini.
	online := NewPesananOnlineRoutes(ctx)
	po := r.Group("/pesanan-online", auth.AllowKaryawan(), middleware.CabangAktif(dbCabang(ctx)))
	po.Get("/", online.List)
	po.Get("/ringkasan", online.Ringkasan)
	po.Get("/:id", online.Get)
	po.Patch("/:id/status", online.UbahStatus)
	po.Post("/:id/resi", online.SimpanResi)
	po.Get("/:id/label-biteship", online.LabelBiteship)
}

// NewPesananOnlineRoutes — dipisah supaya UseOrderRouter tetap terbaca.
func NewPesananOnlineRoutes(ctx context.Context) *handler.PesananOnlineController {
	return handler.NewPesananOnlineController(ctx)
}

func UseInventoryRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewInventoryController(ctx)

	inventory := r.Group("/inventory", auth.AllowAll(), middleware.CabangAktif(dbCabang(ctx)))
	inventory.Get("/movements", ctrl.GetAllMovements)
	inventory.Post("/movements", auth.AllowInventoryWrite(), ctrl.CreateMovement)
	inventory.Patch("/movements/:id/payment-status", auth.AllowInventoryWrite(), ctrl.UpdatePaymentStatus)
	inventory.Get("/batches", ctrl.GetAllBatches)
	inventory.Get("/batches/expiring", ctrl.GetExpiringBatches)
	inventory.Post("/batches/consume-fifo", auth.AllowInventoryWrite(), ctrl.ConsumeFIFO)
	// Stock Adjustment (Bu Santi: repack/hilang/rusak/opname). Hanya admins
	// + superadmin yang boleh — kasir/staff biasa tidak.
	inventory.Post("/products/:id/adjust-stock", auth.AllowAdmins(), ctrl.AdjustStock)
}

func UseRefundRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewRefundController(ctx)

	refunds := r.Group("/refunds", auth.AllowAdmins(), middleware.CabangAktif(dbCabang(ctx)))
	refunds.Post("/", ctrl.Create)
	refunds.Get("/order/:orderId", ctrl.GetByOrderID)
}
