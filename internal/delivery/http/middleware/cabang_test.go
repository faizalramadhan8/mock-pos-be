package middleware

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/gofiber/fiber/v2"
)

// Handler di belakang CabangAktif harus bisa mengambil kunci tulis cache.
// Kalau CabangAktif masih menahan kunci baca sepanjang handler (bug yang
// ditemukan 5 Des 2026), tes ini macet dan gagal karena batas waktu.
func TestCabangAktifTidakMenahanKunci(t *testing.T) {
	b := entity.Branch{ID: "b1", Slug: "bekasi", Area: "Bekasi", IsActive: true}
	cc.mu.Lock()
	cc.byID = map[string]entity.Branch{"b1": b}
	cc.bySlug = map[string]entity.Branch{"bekasi": b}
	cc.bawaan, cc.isiPada = "b1", time.Now()
	cc.user["u1"] = userCabang{branchID: "b1", role: "cashier", aktif: true, pada: time.Now()}
	cc.mu.Unlock()

	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("session", &dto.JWTClaims{ID: "u1"})
		return c.Next()
	})
	app.Get("/", CabangAktif(nil), func(c *fiber.Ctx) error {
		cc.mu.Lock() // macet selamanya kalau kunci baca masih dipegang
		cc.mu.Unlock()
		return c.SendString(CabangID(c))
	})

	res, err := app.Test(httptest.NewRequest("GET", "/", nil), 2000)
	if err != nil {
		t.Fatalf("permintaan macet: %v", err)
	}
	if res.StatusCode != 200 {
		t.Fatalf("status %d", res.StatusCode)
	}
}
