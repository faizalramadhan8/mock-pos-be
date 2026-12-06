package router

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/delivery/http/handler"
	"github.com/faizalramadhan/pos-be/internal/delivery/http/middleware"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/gofiber/fiber/v2"
)

func UsePushRouter(ctx context.Context, r fiber.Router) {
	configs := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	auth := middleware.NewRBACMiddleware(configs.JwtSecret, configs.JwtAccessTokenExpiresIn)
	ctrl := handler.NewPushController(ctx)

	push := r.Group("/push")
	push.Get("/vapid-key", ctrl.GetVAPIDKey)
	push.Post("/subscribe", auth.AllowSemuaAkun(), ctrl.Subscribe)
	push.Post("/unsubscribe", auth.AllowSemuaAkun(), ctrl.Unsubscribe)
}
