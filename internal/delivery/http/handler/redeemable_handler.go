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

type RedeemableItemController struct {
	Service *usecase.RedeemableItemService
}

func NewRedeemableItemController(ctx context.Context) *RedeemableItemController {
	db := ctx.Value(enum.GormCtxKey).(*gorm.DB)
	return &RedeemableItemController{Service: usecase.NewRedeemableItemService(ctx, db)}
}

// GetAll GET /redeemable-items — admin scope, semua item termasuk inactive.
func (ctrl *RedeemableItemController) GetAll(c *fiber.Ctx) error {
	items, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).List()
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: items})
}

// GetActive GET /redeemable-items/active — POS scope, hanya item aktif.
func (ctrl *RedeemableItemController) GetActive(c *fiber.Ctx) error {
	items, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).ListActive()
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: items})
}

func (ctrl *RedeemableItemController) Create(c *fiber.Ctx) error {
	var req dto.SaveRedeemableItemRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}
	resp, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).Create(req)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.Status(fiber.StatusCreated).JSON(dto.ApiResponse{Code: fiber.StatusCreated, Message: "successfully", Body: resp})
}

func (ctrl *RedeemableItemController) Update(c *fiber.Ctx) error {
	id := c.Params("id")
	var req dto.SaveRedeemableItemRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusUnprocessableEntity).JSON(dto.ApiResponse{Code: fiber.ErrUnprocessableEntity.Code, Message: fiber.ErrUnprocessableEntity.Message, Error: err.Error()})
	}
	if err := util.ValidateRequest(req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(dto.ApiResponse{Code: fiber.ErrBadRequest.Code, Message: fiber.ErrBadRequest.Message, Error: err})
	}
	resp, fail := ctrl.Service.DiCabang(middleware.CabangID(c)).Update(id, req)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: resp})
}

func (ctrl *RedeemableItemController) Delete(c *fiber.Ctx) error {
	id := c.Params("id")
	if fail := ctrl.Service.DiCabang(middleware.CabangID(c)).Delete(id); fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "Item deleted"})
}
