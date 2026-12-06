package handler

import (
	"context"
	"strings"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/application/usecase"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/gofiber/fiber/v2"
	// Midtrans deprecated 28 Jul 2026 — kode di-preserve untuk rollback path.
	// "github.com/faizalramadhan/pos-be/internal/infrastructure/midtrans"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/midtrans"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type EcomCheckoutController struct {
	Log         *zerolog.Logger
	Shipping    *usecase.EcomShippingService
	Checkout    *usecase.EcomCheckoutService
	AdminOrders *usecase.EcomAdminOrdersService // untuk webhook Biteship (butuh Biteship client + status mapping)
	Voucher     *usecase.EcomVoucherService
}

func NewEcomCheckoutController(ctx context.Context) *EcomCheckoutController {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	db := ctx.Value(enum.GormCtxKey).(*gorm.DB)
	return &EcomCheckoutController{
		Log:         logger,
		Shipping:    usecase.NewEcomShippingService(ctx, db),
		Checkout:    usecase.NewEcomCheckoutService(ctx, db),
		AdminOrders: usecase.NewEcomAdminOrdersService(ctx, db),
		Voucher:     usecase.NewEcomVoucherService(ctx, db),
	}
}

// ValidateVoucher — customer input di checkout, kita hitung subtotal cart
// server-side (jangan trust FE subtotal), lalu validate voucher terhadap subtotal.
func (ctrl *EcomCheckoutController) ValidateVoucher(c *fiber.Ctx) error {
	var req dto.VoucherValidateRequest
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
	claims := c.Locals("session").(*dto.JWTClaims)
	// Subtotal dihitung server-side dari keranjang, dan HANYA dari toko yang
	// kodenya dipakai — kalau dihitung dari seluruh keranjang, voucher rumah
	// bisa lolos syarat minimum berkat barang Bekasi.
	loc := usecase.TempatSah(req.Location)
	// Alamat cabang memaksa tokonya: voucher toko lain tidak bisa dipakai.
	if paksa := tokoAlamat(ctrl.Checkout.DB, c); paksa != "" {
		loc = paksa
	}
	subtotal, ferr := ctrl.Checkout.CartSubtotal(claims.ID, req.SelectedItemIDs, loc)
	if ferr != nil {
		return c.Status(ferr.StatusCode.Code).JSON(dto.ApiResponse{
			Code: ferr.StatusCode.Code, Message: ferr.StatusCode.Message, Error: ferr.Message,
		})
	}
	resp, fail := ctrl.Voucher.Validate(req.Code, subtotal, loc)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.Message,
		})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: resp})
}

// SearchAreas — GET /ecom/shipping/areas?q=...
// Public (no JWT) supaya bisa dipakai di address form BEFORE login juga.
// FE debounce 300ms + minimal 3 char.
func (ctrl *EcomCheckoutController) SearchAreas(c *fiber.Ctx) error {
	q := strings.TrimSpace(c.Query("q"))
	areas, fail := ctrl.Shipping.SearchAreas(q)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: areas})
}

func (ctrl *EcomCheckoutController) ShippingRates(c *fiber.Ctx) error {
	var req dto.ShippingRateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}
	claims := c.Locals("session").(*dto.JWTClaims)
	resp, fail := ctrl.Shipping.UntukToko(tokoAlamat(ctrl.Checkout.DB, c)).GetRates(claims.ID, req)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: resp})
}

func (ctrl *EcomCheckoutController) CreateOrder(c *fiber.Ctx) error {
	var req dto.CheckoutCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}
	claims := c.Locals("session").(*dto.JWTClaims)
	resp, fail := ctrl.Checkout.UntukToko(tokoAlamat(ctrl.Checkout.DB, c)).CreateOrder(claims.ID, claims.Email, claims.Phone, claims.Fullname, req)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Order created", Body: resp})
}

// MidtransWebhook — public endpoint, tanpa JWT. Midtrans POST notifikasi
// tiap kali status pembayaran berubah.
//
// Kode balasan menentukan apakah Midtrans mengirim ulang:
//   - 200 untuk berhasil DAN untuk hal yang mengirim ulang tidak akan
//     memperbaikinya (pesanan tidak ditemukan, status belum final)
//   - 401 untuk tanda tangan yang tidak cocok, supaya percobaan pemalsuan
//     terlihat di dasbor Midtrans, bukan ditelan diam-diam
//   - 5xx untuk kegagalan di sisi kita, karena di situlah kiriman ulang
//     justru berguna
func (ctrl *EcomCheckoutController) MidtransWebhook(c *fiber.Ctx) error {
	var n midtrans.Notification
	if err := c.BodyParser(&n); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"status": "invalid payload"})
	}
	if fail := ctrl.Checkout.HandleMidtransNotification(n); fail != nil {
		ctrl.Log.Warn().
			Str("order_id", n.OrderID).
			Str("status", n.TransactionStatus).
			Str("err", fail.Message).
			Msg("Webhook Midtrans gagal diproses")
		if fail.StatusCode.Code == fiber.StatusNotFound {
			return c.JSON(fiber.Map{"status": "ignored"})
		}
		return c.Status(fail.StatusCode.Code).JSON(fiber.Map{"status": fail.Message})
	}
	ctrl.Log.Info().
		Str("order_id", n.OrderID).
		Str("status", n.TransactionStatus).
		Str("channel", n.PaymentType).
		Msg("Webhook Midtrans diproses")
	return c.JSON(fiber.Map{"status": "ok"})
}

// BiteshipWebhook — public endpoint. Biteship POST setiap status change
// order (allocated/picked/delivered/dst) + saat waybill_id di-assign kurir.
// Verify signature via HMAC-SHA256 dengan shared secret dari config webhook
// di Biteship dashboard. Bypass verify kalau BITESHIP_WEBHOOK_SECRET kosong
// (dev mode).
func (ctrl *EcomCheckoutController) BiteshipWebhook(c *fiber.Ctx) error {
	// Raw body — dipakai untuk membedakan ping instalasi dari event sungguhan.
	body := c.Body()

	// Installation validation ping — Biteship (dan gateway lain) kirim POST
	// dengan body kosong / `{}` saat admin klik "Buat Webhook" untuk cek URL
	// reachable + return 200. HARUS respond OK tanpa verify signature, else
	// Biteship reject setup dengan error "URL doesn't respond with ok response".
	// Setelah setup jadi, real event bakal punya body non-empty + token valid.
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "{}" {
		ctrl.Log.Info().Str("ip", c.IP()).Msg("Biteship webhook installation ping (empty body)")
		return c.JSON(fiber.Map{"status": "ok"})
	}

	// Biteship mengirim pasangan header tetap yang kita tentukan sendiri di
	// dasbor ("Headers Signature Key" + "Headers Signature Secret"), bukan
	// tanda tangan atas body. Lihat Client.VerifyWebhookToken.
	headerName := ctrl.AdminOrders.Biteship.WebhookHeaderName()
	if !ctrl.AdminOrders.Biteship.VerifyWebhookToken(c.Get(headerName)) {
		// Catat NAMA header yang benar-benar datang (bukan nilainya — itu
		// rahasia). Tanpa ini, 401 cuma bisa ditebak-tebak: ketidakcocokan
		// karena salah nama header dan karena salah nilai terlihat sama
		// persis dari luar. Ini yang bikin bug 28 Jul tidak ketahuan berbulan.
		arrived := make([]string, 0, 8)
		c.Request().Header.VisitAll(func(k, _ []byte) {
			arrived = append(arrived, string(k))
		})
		ctrl.Log.Warn().
			Str("ip", c.IP()).
			Str("expected_header", headerName).
			Strs("headers_received", arrived).
			Msg("Biteship webhook token mismatch — rejected")
		// Pesannya sengaja BEDA dari versi HMAC lama ("Invalid signature").
		// Response Payload terbaca di dasbor Biteship tanpa perlu akses server,
		// jadi kalimat ini sekaligus penanda versi mana yang sedang jalan.
		return c.Status(fiber.StatusUnauthorized).JSON(dto.ApiResponse{
			Code: fiber.StatusUnauthorized, Message: "Invalid webhook token",
		})
	}

	var payload usecase.BiteshipWebhookPayload
	if err := c.BodyParser(&payload); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{
			Code: fiber.ErrBadRequest.Code, Message: "Invalid payload", Error: err.Error(),
		})
	}
	payload.Normalize()

	if fail := ctrl.AdminOrders.HandleBiteshipWebhook(payload); fail != nil {
		ctrl.Log.Warn().
			Str("biteship_id", payload.OrderID).
			Str("ref_id", payload.ReferenceID).
			Str("err", fail.Message).
			Msg("Biteship webhook handle failed")
		// Return 200 supaya Biteship tidak retry infinitely — log warn saja.
		// (Kalau balik error, Biteship akan spam webhook queue.)
		return c.JSON(fiber.Map{"status": "logged"})
	}
	// Catat yang BERHASIL juga, bukan cuma yang gagal. Tanpa ini "tidak ada
	// baris log" ambigu antara "lolos" dan "tidak pernah sampai" — dan itu
	// persis kebingungan saat menelusuri 401 pertama kali. Volumenya kecil
	// (beberapa event per pengiriman), jadi tidak membanjiri berkas log.
	ctrl.Log.Info().
		Str("biteship_id", payload.OrderID).
		Str("ref_id", payload.ReferenceID).
		Str("status", payload.Status).
		Str("event", payload.Event).
		Str("waybill", payload.WaybillID).
		Msg("Biteship webhook diterima")
	return c.JSON(fiber.Map{"status": "ok"})
}
