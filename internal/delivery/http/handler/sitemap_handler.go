package handler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/gofiber/fiber/v2"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// SitemapController — /sitemap.xml (juga /shop/sitemap.xml lewat nginx).
//
// Isinya HANYA halaman yang bisa dibuka tanpa login (6 Des 2026): landing
// page dan empat halaman informasi. Toko online wajib login sejak 21 Jul 2026
// (ShopLayout), dan di domain utama halaman katalog/produk dialihkan FE ke
// landing. Sitemap lama mendaftarkan 38 URL produk + kategori
// tbksanti.id/shop/..., yang bagi Google semuanya berujung di landing page
// atau halaman login: membuang jatah crawl dan bisa dibaca sebagai konten
// duplikat.
//
// Kalau katalog suatu saat dibuka tanpa login, produk + kategori didaftarkan
// lagi dengan alamat CABANGNYA (https://bekasi.tbksanti.id/shop/produk/<id>),
// bukan domain utama, dan canonical di bakeshop-ecom/src/lib/seo.ts ikut
// diubah. Syarat tayangnya tetap usecase.SQLTayangOnline.
type SitemapController struct {
	Log *zerolog.Logger
	DB  *gorm.DB
}

func NewSitemapController(ctx context.Context) *SitemapController {
	return &SitemapController{
		Log: ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger),
		DB:  ctx.Value(enum.GormCtxKey).(*gorm.DB),
	}
}

func (ctrl *SitemapController) Sitemap(c *fiber.Ctx) error {
	base := "https://tbksanti.id"

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")

	addURL(&b, base+"/", "weekly", "1.0", time.Time{})
	for _, p := range []string{"/shop/tentang", "/shop/faq", "/shop/syarat-ketentuan", "/shop/kebijakan-privasi"} {
		addURL(&b, base+p, "monthly", "0.3", time.Time{})
	}

	b.WriteString(`</urlset>` + "\n")

	c.Set(fiber.HeaderContentType, "application/xml; charset=utf-8")
	// Cache 1 jam — sitemap tidak butuh real-time.
	c.Set(fiber.HeaderCacheControl, "public, max-age=3600")
	return c.SendString(b.String())
}

func addURL(b *strings.Builder, loc, changefreq, priority string, lastmod time.Time) {
	b.WriteString("  <url>\n")
	b.WriteString("    <loc>" + xmlEscape(loc) + "</loc>\n")
	if !lastmod.IsZero() {
		b.WriteString("    <lastmod>" + lastmod.UTC().Format("2006-01-02") + "</lastmod>\n")
	}
	b.WriteString(fmt.Sprintf("    <changefreq>%s</changefreq>\n", changefreq))
	b.WriteString(fmt.Sprintf("    <priority>%s</priority>\n", priority))
	b.WriteString("  </url>\n")
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}
