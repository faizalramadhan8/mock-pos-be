package handler

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/application/usecase"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// PesananOnlineController — tab Pesanan Online di aplikasi kasir (6 Des 2026).
// Semua aksi lewat EcomAdminOrdersService yang dibatasi cabang aktif
// (DiCabang), jadi kasir hanya melihat dan mengubah pesanan cabangnya.
type PesananOnlineController struct {
	Svc *usecase.EcomAdminOrdersService
}

func NewPesananOnlineController(ctx context.Context) *PesananOnlineController {
	db := ctx.Value(enum.GormCtxKey).(*gorm.DB)
	return &PesananOnlineController{Svc: usecase.NewEcomAdminOrdersService(ctx, db)}
}

func (ctrl *PesananOnlineController) svc(c *fiber.Ctx) *usecase.EcomAdminOrdersService {
	return ctrl.Svc.DiCabang(middleware.CabangID(c))
}

func (ctrl *PesananOnlineController) List(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 50)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	resp, fail := ctrl.svc(c).List(c.Query("status"), c.Query("search"), c.Query("cursor"), "", limit)
	if fail != nil {
		return gagal(c, fail)
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: resp})
}

func (ctrl *PesananOnlineController) Ringkasan(c *fiber.Ctx) error {
	resp, fail := ctrl.svc(c).RingkasanKasir()
	if fail != nil {
		return gagal(c, fail)
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: resp})
}

func (ctrl *PesananOnlineController) Get(c *fiber.Ctx) error {
	resp, fail := ctrl.svc(c).DetailKasir(c.Params("id"))
	if fail != nil {
		return gagal(c, fail)
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: resp})
}

// LabelBiteship — URL PDF label resmi Biteship (kurir dipesan lewat Biteship).
func (ctrl *PesananOnlineController) LabelBiteship(c *fiber.Ctx) error {
	u, fail := ctrl.svc(c).LabelBiteship(c.Params("id"))
	if fail != nil {
		return gagal(c, fail)
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: fiber.Map{"file_url": u}})
}

func (ctrl *PesananOnlineController) UbahStatus(c *fiber.Ctx) error {
	var req dto.AdminUpdateStatusRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.StatusBadRequest, Message: "Body tidak valid"})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.StatusBadRequest, Message: "Status tidak valid", Error: err})
	}
	claims := c.Locals("session").(*dto.JWTClaims)
	if _, fail := ctrl.svc(c).UbahStatusDariKasir(c.Params("id"), req.Status, claims.Role, claims.ID); fail != nil {
		return gagal(c, fail)
	}
	return ctrl.Get(c)
}

func (ctrl *PesananOnlineController) SimpanResi(c *fiber.Ctx) error {
	var req dto.AdminSetShippingRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.StatusBadRequest, Message: "Body tidak valid"})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.StatusBadRequest, Message: "Nomor resi minimal 3 karakter", Error: err})
	}
	claims := c.Locals("session").(*dto.JWTClaims)
	if _, fail := ctrl.svc(c).SetShipping(c.Params("id"), req.AWB, req.Courier, req.Service, claims.ID); fail != nil {
		return gagal(c, fail)
	}
	return ctrl.Get(c)
}
