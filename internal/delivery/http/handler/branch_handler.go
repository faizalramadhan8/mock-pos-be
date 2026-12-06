package handler

import (
	"context"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/application/usecase"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type BranchController struct {
	Service *usecase.BranchService
}

func NewBranchController(ctx context.Context) *BranchController {
	db := ctx.Value(enum.GormCtxKey).(*gorm.DB)
	return &BranchController{Service: usecase.NewBranchService(ctx, db)}
}

func gagal(c *fiber.Ctx, fail *dto.ApiError) error {
	return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
}

// Public — landing page. Tanpa login.
func (ctrl *BranchController) Public(c *fiber.Ctx) error {
	rows, fail := ctrl.Service.Public()
	if fail != nil {
		return gagal(c, fail)
	}
	// Data cabang jarang berubah; cache singkat cukup untuk meredam
	// lonjakan pengunjung landing page tanpa membuat suntingan lama terasa.
	c.Set("Cache-Control", "public, max-age=60")
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: rows})
}

func (ctrl *BranchController) List(c *fiber.Ctx) error {
	rows, fail := ctrl.Service.List(false)
	if fail != nil {
		return gagal(c, fail)
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: rows})
}

func (ctrl *BranchController) Create(c *fiber.Ctx) error {
	var req dto.CreateBranchRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}
	b, fail := ctrl.Service.Create(req)
	if fail != nil {
		return gagal(c, fail)
	}
	// Cache daftar cabang di middleware POS: alamat cabang baru harus
	// langsung bisa dibuka, bukan menunggu 60 detik.
	middleware.LupakanDaftarCabang()
	return c.Status(fiber.StatusCreated).JSON(dto.ApiResponse{Code: fiber.StatusCreated, Message: "successfully", Body: b})
}

func (ctrl *BranchController) Update(c *fiber.Ctx) error {
	var req dto.UpdateBranchRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}
	b, fail := ctrl.Service.Update(c.Params("id"), req)
	if fail != nil {
		return gagal(c, fail)
	}
	middleware.LupakanDaftarCabang()
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: b})
}
