package handler

import (
	"context"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"
	"strconv"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/application/usecase"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/domain/repository"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/gofiber/fiber/v2"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type PurchaseInvoiceController struct {
	Log     *zerolog.Logger
	Service *usecase.PurchaseInvoiceService
}

func NewPurchaseInvoiceController(ctx context.Context) *PurchaseInvoiceController {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	db := ctx.Value(enum.GormCtxKey).(*gorm.DB)
	return &PurchaseInvoiceController{
		Log:     logger,
		Service: usecase.NewPurchaseInvoiceService(ctx, db),
	}
}

func (ctrl *PurchaseInvoiceController) GetAll(c *fiber.Ctx) error {
	page, _ := strconv.Atoi(c.Query("page", "1"))
	limit, _ := strconv.Atoi(c.Query("limit", "50"))

	// date_field: "due" (default) filter jatuh tempo — untuk monitor
	// pembayaran. "invoice" filter tanggal faktur — untuk cari arsip lama.
	// q: cari di nomor faktur / nama supplier / catatan (29 Sep 2026).
	filter := repository.InvoiceFilter{
		Status:     c.Query("status", ""),
		SupplierID: c.Query("supplier_id", ""),
		From:       c.Query("from", ""),
		To:         c.Query("to", ""),
		DateField:  c.Query("date_field", "due"),
		Search:     c.Query("q", ""),
		Limit:      limit,
	}

	invoices, total, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).GetAll(filter, page)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{
		Code:    fiber.StatusOK,
		Message: "successfully",
		Body:    invoices,
		Meta:    map[string]interface{}{"total": total, "page": page, "limit": limit},
	})
}

func (ctrl *PurchaseInvoiceController) GetByID(c *fiber.Ctx) error {
	id := c.Params("id")
	inv, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).GetByID(id)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: inv})
}

func (ctrl *PurchaseInvoiceController) Create(c *fiber.Ctx) error {
	var req dto.CreatePurchaseInvoiceRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}

	claims := c.Locals("session").(*dto.JWTClaims)
	resp, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).Create(req, claims.ID)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.Status(fiber.StatusCreated).JSON(dto.ApiResponse{Code: fiber.StatusCreated, Message: "successfully", Body: resp})
}

func (ctrl *PurchaseInvoiceController) Update(c *fiber.Ctx) error {
	id := c.Params("id")
	var req dto.CreatePurchaseInvoiceRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}
	claims := c.Locals("session").(*dto.JWTClaims)
	resp, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).Update(id, req, claims.ID)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Invoice updated", Body: resp})
}

func (ctrl *PurchaseInvoiceController) MarkAsPaid(c *fiber.Ctx) error {
	id := c.Params("id")
	resp, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).MarkAsPaid(id)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Invoice ditandai lunas", Body: resp})
}

func (ctrl *PurchaseInvoiceController) Delete(c *fiber.Ctx) error {
	id := c.Params("id")
	if fail := ctrl.Service.DiCabang(middleware.CabangID(c)).Delete(id); fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Invoice dihapus"})
}
