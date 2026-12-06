package handler

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/application/usecase"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/gofiber/fiber/v2"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// EcomPublicController — public endpoints untuk storefront. NO AUTH needed
// (customer browse produk sebelum login). Response filter enforce hanya
// produk yang tayang di storefront (ecom_is_available + stock > 0).
// `stock` = rak rumah; rak Bekasi (`stock`) tidak dijual online.
type EcomPublicController struct {
	Log         *zerolog.Logger
	DB          *gorm.DB
	Service     *usecase.EcomPublicService
	SettingsSvc *usecase.EcomAdminSettingsService
}

func NewEcomPublicController(ctx context.Context) *EcomPublicController {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	db := ctx.Value(enum.GormCtxKey).(*gorm.DB)
	return &EcomPublicController{
		Log:         logger,
		DB:          db,
		Service:     usecase.NewEcomPublicService(ctx, db),
		SettingsSvc: usecase.NewEcomAdminSettingsService(ctx, db),
	}
}

// PublicSettings — subset settings yang aman ditampilkan ke customer publik.
// Sprint 4 Chunk 5 (31 Jul 2026). Hide payment toggle + email + area_id.
// Sprint 5 Chunk 7 (2 Aug 2026) — Homepage CMS fields ditambah.
func (ctrl *EcomPublicController) PublicSettings(c *fiber.Ctx) error {
	// ?location=home|store — storefront melayani dua toko. Tanpa parameter
	// tetap rumah, jadi halaman lama yang belum mengirimnya tidak berubah.
	// Alamat cabang memaksa tokonya: WA, banner, tampilan beranda, warna,
	// mode pembayaran, dan REKENING semuanya milik toko alamat itu (Tahap 3).
	// Di domain utama tetap ?location (kosong = rumah, perilaku lama).
	tokoLoc := c.Query("location")
	if paksa, cab := usecase.TokoDariHost(ctrl.DB, c.Hostname()); cab {
		if paksa == usecase.TokoTidakAda {
			return c.Status(fiber.StatusNotFound).JSON(dto.ApiResponse{Code: fiber.StatusNotFound, Message: "Cabang ini belum punya toko online"})
		}
		tokoLoc = paksa
	}
	s, fail := ctrl.SettingsSvc.Get(tokoLoc)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.Message})
	}
	// Parse JSON columns (stored sebagai string di DB).
	var pinnedIDs []string
	if s.PinnedProductIDs != nil && *s.PinnedProductIDs != "" {
		_ = json.Unmarshal([]byte(*s.PinnedProductIDs), &pinnedIDs)
	}
	var featuredCatIDs []string
	if s.FeaturedCategoryIDs != nil && *s.FeaturedCategoryIDs != "" {
		_ = json.Unmarshal([]byte(*s.FeaturedCategoryIDs), &featuredCatIDs)
	}

	// Rekening transfer manual — diambil dari tabel POS `bank_accounts`
	// supaya Bu Santi mengelolanya di satu tempat saja (Pengaturan POS),
	// bukan mengetik ulang di panel ecom dan berisiko beda nomor.
	// HANYA rekening bertanda 'home'. Storefront ini melayani toko rumah,
	// yang punya rekening sendiri — menampilkan rekening Bekasi di sini
	// membuat sebagian customer transfer ke tempat yang salah, dan
	// pembukuan yang sengaja dipisah tercampur lagi di langkah pertama.
	bankAccounts := []fiber.Map{}
	var accounts []entity.BankAccount
	// Rekening milik toko yang dilayani, bukan selalu rumah (Tahap 3).
	// Lewat branch_id cabang pemilik toko, bukan kolom location: cabang baru
	// (tanpa legacy_location) menyimpan rekeningnya dengan location 'store',
	// sehingga penyaring location menampilkan rekening cabang itu di toko
	// Bekasi (temuan peninjau 5 Des 2026).
	if err := ctrl.DB.Where("branch_id = (SELECT id FROM branches WHERE legacy_location = ? LIMIT 1)", usecase.TempatSah(tokoLoc)).
		Order("created_at ASC").Find(&accounts).Error; err == nil {
		for _, a := range accounts {
			bankAccounts = append(bankAccounts, fiber.Map{
				"bank_name":      a.BankName,
				"account_number": a.AccountNumber,
				"account_holder": a.AccountHolder,
			})
		}
	}

	// Alamat + HP toko untuk halaman toko (/shop/toko/...). Dulu tidak
	// pernah dikirim, jadi halaman itu selalu menulis "Alamat toko belum
	// dicantumkan" walau Bu Santi sudah mengisinya (6 Des 2026). Cabang
	// berjenis 'online' (toko rumah) tetap tidak menampilkan alamat — aturan
	// yang sama dengan BranchService.Public.
	alamat, telepon := "", ""
	var jenis string
	ctrl.DB.Raw("SELECT type FROM branches WHERE legacy_location = ? AND is_active = 1 LIMIT 1", usecase.TempatSah(tokoLoc)).Scan(&jenis)
	if jenis != "" && jenis != "online" {
		if s.StorePickupAddress != nil {
			alamat = *s.StorePickupAddress
		}
		if s.StorePickupPhone != nil {
			telepon = *s.StorePickupPhone
		}
	}

	body := fiber.Map{
		"store_pickup_address":       alamat,
		"store_pickup_phone":         telepon,
		"min_order_amount":           s.MinOrderAmount,
		"wa_contact_number":          s.WAContactNumber,
		"wa_pretext":                 s.WAPretext,
		"announcement_bar_enabled":   s.AnnouncementBarEnabled,
		"announcement_bar_text":      s.AnnouncementBarText,
		"announcement_bar_cta_label": s.AnnouncementBarCtaLabel,
		"announcement_bar_cta_url":   s.AnnouncementBarCtaURL,
		"store_name":                 s.StoreName,
		// Logo ikut di subset publik — dipakai header storefront. Aman
		// ditampilkan ke siapa pun; isinya memang untuk dilihat customer.
		"store_logo":             s.StoreLogo,
		"brand_color":            s.BrandColor,
		"payment_pg_enabled":     s.PaymentPgEnabled,
		"payment_manual_enabled": s.PaymentManualEnabled,
		// Rekening tujuan transfer manual. Tanpa ini customer tidak punya
		// cara membayar sama sekali: halaman pesanan cuma bisa menulis
		// "transfer ke rekening toko" tanpa menyebut rekening yang mana.
		// Datanya sudah lama ada di tabel `bank_accounts` (dipakai struk WA
		// POS), hanya belum pernah sampai ke storefront.
		//
		// Aman dipublikasikan: nomor rekening tujuan memang harus diketahui
		// pembeli. Yang TIDAK boleh ikut cuma kredensial/kunci API.
		"bank_accounts": bankAccounts,
		// Sprint 5 Chunk 7 — Homepage CMS.
		"hero_kicker":           s.HeroKicker,
		"hero_title":            s.HeroTitle,
		"hero_subtitle":         s.HeroSubtitle,
		"hero_cta_label":        s.HeroCtaLabel,
		"hero_cta_url":          s.HeroCtaURL,
		"pinned_product_ids":    pinnedIDs,
		"featured_category_ids": featuredCatIDs,
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: body})
}

func (ctrl *EcomPublicController) ListCategories(c *fiber.Ctx) error {
	// ?location=home|store — kosong berarti hitung lintas toko. Beranda
	// mengirimnya kosong; halaman toko mengirimkan tokonya.
	loc := c.Query("location")
	if paksa, cab := usecase.TokoDariHost(ctrl.DB, c.Hostname()); cab {
		// Alamat cabang memaksa tokonya. "-" (cabang tanpa toko online)
		// WAJIB berhenti di sini: TempatSah() mengubah nilai asing jadi
		// "home", jadi meneruskannya akan menampilkan toko rumah.
		if paksa == usecase.TokoTidakAda {
			return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: []dto.EcomCategoryResponse{}})
		}
		loc = paksa
	}
	items, fail := ctrl.Service.ListCategories(loc)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message,
		})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: items})
}

// parseFloatQuery — safe parse float from query string; return 0 kalau invalid/kosong.
func parseFloatQuery(c *fiber.Ctx, key string) float64 {
	return c.QueryFloat(key, 0)
}

func (ctrl *EcomPublicController) ListProducts(c *fiber.Ctx) error {
	category := c.Query("category", "")
	search := c.Query("search", "")
	sort := c.Query("sort", "")
	cursor := c.Query("cursor", "")
	limit := c.QueryInt("limit", 24)
	if limit <= 0 || limit > 100 {
		limit = 24
	}
	// Sprint 2 #7 — filter harga
	filter := usecase.ListProductsFilter{
		MinPrice: parseFloatQuery(c, "min_price"),
		MaxPrice: parseFloatQuery(c, "max_price"),
		// ?location kosong = semua toko. Sengaja TIDAK dinormalkan di sini:
		// TempatSah() mengubah string kosong jadi "home", dan itu justru
		// mengembalikan storefront ke perilaku satu toko.
		Location: strings.TrimSpace(c.Query("location")),
	}
	if paksa, cab := usecase.TokoDariHost(ctrl.DB, c.Hostname()); cab {
		if paksa == usecase.TokoTidakAda {
			return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: dto.EcomProductListResponse{Items: []dto.EcomProductListItem{}}})
		}
		filter.Location = paksa
	}

	resp, fail := ctrl.Service.ListProductsFiltered(category, search, sort, cursor, limit, filter)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message,
		})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: resp})
}

func (ctrl *EcomPublicController) GetProduct(c *fiber.Ctx) error {
	id := c.Params("id")
	resp, fail := ctrl.Service.GetProduct(id)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{
			Code: fail.StatusCode.Code, Message: fail.StatusCode.Message, Error: fail.Message,
		})
	}
	// Barang toko lain di alamat cabang = tidak ada di toko ini.
	if paksa, cab := usecase.TokoDariHost(ctrl.DB, c.Hostname()); cab && resp.Location != paksa {
		return c.Status(fiber.StatusNotFound).JSON(dto.ApiResponse{Code: fiber.StatusNotFound, Message: "Produk tidak ditemukan"})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "successfully", Body: resp})
}

// GetRelated — Sprint 2 #6 (30 Jul 2026) — Related products bawah PDP.
func (ctrl *EcomPublicController) GetRelated(c *fiber.Ctx) error {
	id := c.Params("id")
	limit := c.QueryInt("limit", 6)
	// Produk terkait diambil dari toko produk itu sendiri, jadi cukup
	// memastikan produknya milik toko alamat ini.
	if paksa, cab := usecase.TokoDariHost(ctrl.DB, c.Hostname()); cab {
		var loc string
		ctrl.DB.Table("products").Select("location").Where("id = ?", id).Scan(&loc)
		if loc != paksa {
			return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: []interface{}{}})
		}
	}
	resp, fail := ctrl.Service.GetRelated(id, limit)
	if fail != nil {
		return c.Status(fail.StatusCode.Code).JSON(dto.ApiResponse{Code: fail.StatusCode.Code, Message: fail.Message})
	}
	return c.JSON(dto.ApiResponse{Code: fiber.StatusOK, Message: "OK", Body: resp})
}

// tokoAlamat — location yang dipaksa alamat cabang ("" di domain utama).
// Cabang tanpa toko online mengembalikan usecase.TokoTidakAda, yang tidak
// cocok dengan barang mana pun (keranjang kosong, checkout ditolak).
func tokoAlamat(db *gorm.DB, c *fiber.Ctx) string {
	paksa, _ := usecase.TokoDariHost(db, c.Hostname())
	return paksa
}
