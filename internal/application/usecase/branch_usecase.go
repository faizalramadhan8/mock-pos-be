package usecase

import (
	"context"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/google/uuid"
	"regexp"
	"strings"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/gofiber/fiber/v2"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// BranchService — Tahap 1 multi-cabang. Hanya data identitas cabang (nama,
// alamat, jam buka, WA, peta, foto). Produk/pesanan/stok belum memakai
// cabang; itu Tahap 2.
type BranchService struct {
	Log *zerolog.Logger
	DB  *gorm.DB
}

func NewBranchService(ctx context.Context, db *gorm.DB) *BranchService {
	return &BranchService{Log: ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger), DB: db}
}

// Awalan URL foto cabang yang diterima. Sama alasannya dengan bukti
// transfer: gambar dari situs lain bisa diganti isinya kapan saja, dan
// landing page publik akan menampilkannya atas nama toko.
const branchPhotoPrefix = "/storage/branch-photo/"

func (s *BranchService) List(onlyActive bool) ([]entity.Branch, *dto.ApiError) {
	var rows []entity.Branch
	q := s.DB.Order("sort_order ASC, name ASC")
	if onlyActive {
		q = q.Where("is_active = ?", true)
	}
	if err := q.Find(&rows).Error; err != nil {
		s.Log.Error().Err(err).Msg("list branches")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal memuat cabang"}
	}
	return rows, nil
}

// Public — data untuk landing page. Cabang `online` (toko rumah) tidak
// mengirim alamat maupun titik peta: customer tidak datang ke sana, dan
// alamat rumah tidak pantas tampil di halaman publik.
func (s *BranchService) Public() ([]dto.BranchPublicResponse, *dto.ApiError) {
	rows, fail := s.List(true)
	if fail != nil {
		return nil, fail
	}
	out := make([]dto.BranchPublicResponse, 0, len(rows))
	for _, b := range rows {
		r := dto.BranchPublicResponse{
			ID: b.ID, Slug: b.Slug, Name: b.Name, Area: b.Area, Type: b.Type,
			Phone: b.Phone, OpeningHours: b.OpeningHours, PhotoURL: b.PhotoURL,
			PickupEnabled: b.PickupEnabled && b.Type == "hybrid",
		}
		if b.Type != "online" {
			r.Address, r.Latitude, r.Longitude = b.Address, b.Latitude, b.Longitude
		}
		if b.LegacyLocation != nil {
			r.Location = *b.LegacyLocation
		}
		r.ShopURL = s.shopURL(b)
		out = append(out, r)
	}
	return out, nil
}

// shopURL — sejak Tahap 3 toko online cabang ada di ALAMAT cabangnya
// (<slug>.tbksanti.id/shop/). Backend hanya mengirim jalurnya; FE menyusun
// alamat lengkapnya (skema/port/domain utama hanya diketahui peramban).
// Kosong kalau cabang tidak berjualan online atau tokonya belum tayang.
func (s *BranchService) shopURL(b entity.Branch) string {
	if b.Type == "offline" || b.LegacyLocation == nil {
		return ""
	}
	if !TempatBolehTayang(s.DB, *b.LegacyLocation) {
		return ""
	}
	return "/shop/"
}

func kosongJadiNil(v *string) *string {
	if v == nil {
		return nil
	}
	t := strings.TrimSpace(*v)
	if t == "" {
		return nil
	}
	return &t
}

func (s *BranchService) Update(id string, req dto.UpdateBranchRequest) (*entity.Branch, *dto.ApiError) {
	var b entity.Branch
	if err := s.DB.First(&b, "id = ?", id).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Cabang tidak ditemukan"}
	}
	updates := map[string]interface{}{}

	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" {
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Nama cabang wajib diisi"}
		}
		updates["name"] = n
	}
	if req.Area != nil {
		a := strings.TrimSpace(*req.Area)
		if a == "" {
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Wilayah cabang wajib diisi"}
		}
		updates["area"] = a
	}
	if req.Address != nil {
		updates["address"] = kosongJadiNil(req.Address)
	}
	if req.Phone != nil {
		updates["phone"] = kosongJadiNil(req.Phone)
	}
	if req.OpeningHours != nil {
		updates["opening_hours"] = kosongJadiNil(req.OpeningHours)
	}
	if req.PhotoURL != nil {
		p := kosongJadiNil(req.PhotoURL)
		if p != nil && !strings.HasPrefix(*p, branchPhotoPrefix) {
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Foto harus diunggah lewat formulir cabang"}
		}
		updates["photo_url"] = p
	}

	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	if req.PickupEnabled != nil {
		// Ambil di toko = pesan di toko online, ambil di toko fisik: butuh
		// keduanya. Dulu hanya cabang online yang ditolak, jadi cabang offline
		// (tanpa toko online) bisa menyalakannya tanpa efek apa pun.
		if *req.PickupEnabled && b.Type != "hybrid" {
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Ambil di toko butuh toko fisik dan toko online sekaligus"}
		}
		updates["pickup_enabled"] = *req.PickupEnabled
	}

	// Titik peta: keduanya atau tidak sama sekali. Satu sisi saja = titik di
	// tempat yang salah tanpa pesan apa pun. Batas wilayah Indonesia
	// menangkap lintang/bujur yang tertukar (sama dengan TitikLokasi ecom).
	switch {
	case req.ClearPoint:
		updates["latitude"], updates["longitude"] = nil, nil
	case req.Latitude != nil || req.Longitude != nil:
		if req.Latitude == nil || req.Longitude == nil {
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Lintang dan bujur harus diisi bersamaan"}
		}
		lat, lng := *req.Latitude, *req.Longitude
		if lat < -11 || lat > 6 || lng < 95 || lng > 141 {
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Titik di luar Indonesia. Mungkin lintang dan bujurnya tertukar?"}
		}
		updates["latitude"], updates["longitude"] = lat, lng
	}

	if len(updates) > 0 {
		if err := s.DB.Model(&entity.Branch{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			s.Log.Error().Err(err).Str("branch", id).Msg("update branch")
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal menyimpan cabang"}
		}
	}
	if err := s.DB.First(&b, "id = ?", id).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal memuat cabang"}
	}
	return &b, nil
}

// Slug = alamat cabang (<slug>.tbksanti.id). Huruf kecil, angka, tanda
// hubung; tidak boleh nama yang sudah dipakai sistem.
var polaSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,28}[a-z0-9]$`)

// slugTerlarang — satu daftar dengan pembaca alamat (util.SlugTerlarang).
var slugTerlarang = util.SlugTerlarang

// Create — buka cabang baru (Tahap 4). Sementara SELALU tipe `offline`
// (toko fisik dengan kasir): toko online untuk cabang baru butuh storefront
// yang mengenal cabang lewat branch_id, sedangkan storefront masih mengenal
// toko lewat `location` lama yang hanya punya Bekasi & Cilangkap. Daripada
// membuat cabang "online" yang tidak pernah bisa berjualan, tipenya dikunci.
func (s *BranchService) Create(req dto.CreateBranchRequest) (*entity.Branch, *dto.ApiError) {
	slug := strings.ToLower(strings.TrimSpace(req.Slug))
	if !polaSlug.MatchString(slug) || slugTerlarang[slug] {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Alamat cabang hanya boleh huruf kecil, angka, dan tanda hubung (mis. depok, cibubur-2)"}
	}
	var n int64
	s.DB.Model(&entity.Branch{}).Where("slug = ?", slug).Count(&n)
	if n > 0 {
		return nil, &dto.ApiError{StatusCode: fiber.ErrConflict, Message: "Alamat cabang " + slug + " sudah dipakai"}
	}
	var urutan int
	s.DB.Model(&entity.Branch{}).Select("COALESCE(MAX(sort_order), 0)").Scan(&urutan)
	b := entity.Branch{
		ID:           uuid.New().String(),
		Slug:         slug,
		Name:         strings.TrimSpace(req.Name),
		Area:         strings.TrimSpace(req.Area),
		Type:         "offline",
		Address:      kosongJadiNil(&req.Address),
		Phone:        kosongJadiNil(&req.Phone),
		OpeningHours: kosongJadiNil(&req.OpeningHours),
		IsActive:     true,
		SortOrder:    urutan + 1,
	}
	if err := s.DB.Create(&b).Error; err != nil {
		s.Log.Error().Err(err).Msg("create branch")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal membuat cabang"}
	}
	return &b, nil
}
