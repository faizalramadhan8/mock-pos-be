package usecase

import (
	"context"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/domain/repository"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type SettingsService struct {
	// Cabang — terisi untuk salinan dari DiCabang (Tahap 2b).
	Cabang string
	// SemuaCabang — superadmin: melihat & mengelola rekening semua cabang.
	// Rekening Online Rumah (Cilangkap) hanya bisa diurus dari sini, karena
	// Cilangkap tidak punya POS.
	SemuaCabang bool
	Log         *zerolog.Logger
	DB          *gorm.DB
	Repo        *repository.SettingsRepository
}

func NewSettingsService(ctx context.Context, db *gorm.DB) *SettingsService {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	return &SettingsService{
		Log:  logger,
		DB:   db,
		Repo: repository.NewSettingsRepository(ctx, db),
	}
}

// UntukPeran — superadmin mengelola rekening semua cabang.
func (s *SettingsService) UntukPeran(role string) *SettingsService {
	c := *s
	c.SemuaCabang = role == "superadmin"
	return &c
}

// cabangAktif — data cabang aktif (nama/alamat/telepon toko di struk).
func (s *SettingsService) cabangAktif() *entity.Branch {
	if s.Cabang == "" || s.DB == nil {
		return nil
	}
	var b entity.Branch
	if err := s.DB.Where("id = ?", s.Cabang).First(&b).Error; err != nil {
		return nil
	}
	return &b
}

func (s *SettingsService) Get() (*dto.SettingsResponse, *dto.ApiError) {
	settings, err := s.Repo.Get()
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Settings not found"}
	}
	return s.toResponse(settings), nil
}

func (s *SettingsService) Update(req dto.UpdateSettingsRequest) (*dto.SettingsResponse, *dto.ApiError) {
	settings, err := s.Repo.Get()
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Settings not found"}
	}

	// PPN, ukuran label, dan warna merek SATU untuk semua cabang. Admin
	// cabang boleh menyimpan form yang membawa nilai lama (form Pengaturan
	// selalu mengirim semuanya), tapi tidak boleh MENGUBAHNYA: admin cabang
	// baru bisa mengubah PPN Bekasi (temuan peninjau 5 Des 2026).
	if !s.SemuaCabang {
		warnaLama := ""
		if settings.BrandColor != nil {
			warnaLama = *settings.BrandColor
		}
		if (req.PPNRate != nil && *req.PPNRate != settings.PPNRate) ||
			(req.LabelWidth > 0 && req.LabelWidth != settings.LabelWidth) ||
			(req.LabelHeight > 0 && req.LabelHeight != settings.LabelHeight) ||
			(req.BrandColor != nil && *req.BrandColor != warnaLama) {
			return nil, &dto.ApiError{StatusCode: fiber.ErrForbidden,
				Message: "PPN, ukuran label, dan warna berlaku untuk semua cabang, jadi hanya bisa diubah superadmin"}
		}
	}

	// Pointer, jadi nil = "tidak diubah" dan string kosong = "kembali ke
	// warna bawaan". Tanpa pembedaan itu Bu Santi tidak bisa membatalkan
	// pilihannya setelah mencoba.
	if req.BrandColor != nil {
		v := *req.BrandColor
		if v == "" {
			settings.BrandColor = nil
		} else {
			settings.BrandColor = &v
		}
	}
	// Nama/alamat/telepon toko = milik CABANG (Tahap 2b): struk cabang baru
	// tidak boleh mencetak alamat Bekasi. Data cabang yang sama diubah juga
	// dari Pengaturan → Cabang; ini satu sumber, dua pintu.
	if b := s.cabangAktif(); b != nil {
		ubah := map[string]interface{}{}
		if req.StoreName != "" {
			ubah["name"] = req.StoreName
		}
		if req.StoreAddress != "" {
			ubah["address"] = req.StoreAddress
		}
		if req.StorePhone != "" {
			ubah["phone"] = req.StorePhone
		}
		if len(ubah) > 0 {
			if err := s.DB.Model(&entity.Branch{}).Where("id = ?", b.ID).Updates(ubah).Error; err != nil {
				s.Log.Error().Err(err).Msg("Failed to update branch store info")
				return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to update settings"}
			}
		}
	} else {
		if req.StoreName != "" {
			settings.StoreName = req.StoreName
		}
		if req.StoreAddress != "" {
			settings.StoreAddress = req.StoreAddress
		}
		if req.StorePhone != "" {
			settings.StorePhone = req.StorePhone
		}
	}
	if req.PPNRate != nil && *req.PPNRate >= 0 {
		settings.PPNRate = *req.PPNRate
	}
	if req.LabelWidth > 0 {
		settings.LabelWidth = req.LabelWidth
	}
	if req.LabelHeight > 0 {
		settings.LabelHeight = req.LabelHeight
	}

	if err := s.Repo.Update(settings); err != nil {
		s.Log.Error().Err(err).Msg("Failed to update settings")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to update settings"}
	}

	return s.toResponse(settings), nil
}

func (s *SettingsService) AddBankAccount(req dto.AddBankAccountRequest) (*dto.SettingsResponse, *dto.ApiError) {
	settings, err := s.Repo.Get()
	if err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Settings not found"}
	}

	loc := req.Location
	if loc == "" {
		loc = "store"
	}
	// Rekening selalu milik cabang aktif. Dulu superadmin boleh menambah
	// rekening Online Rumah ('home' → Cilangkap); Cilangkap digabung ke
	// Bekasi 6 Des 2026 (000092), jadi 'home' tidak punya cabang lagi dan
	// baris ber-branch_id kosong ditolak CHECK 000091.
	loc = "store"
	branchID := cabangPtr(s.Cabang)
	if b := s.cabangAktif(); b != nil && b.LegacyLocation != nil {
		loc = *b.LegacyLocation
	}
	account := &entity.BankAccount{
		ID:            uuid.New().String(),
		SettingsID:    settings.ID,
		BranchID:      branchID,
		Location:      loc,
		BankName:      req.BankName,
		AccountNumber: req.AccountNumber,
		AccountHolder: req.AccountHolder,
	}

	if err := s.Repo.AddBankAccount(account); err != nil {
		s.Log.Error().Err(err).Msg("Failed to add bank account")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to add bank account"}
	}

	// Reload settings
	settings, _ = s.Repo.Get()
	return s.toResponse(settings), nil
}

func (s *SettingsService) DeleteBankAccount(id string) (*dto.SettingsResponse, *dto.ApiError) {
	// Admin hanya boleh menghapus rekening cabangnya sendiri.
	if !s.SemuaCabang && s.Cabang != "" {
		var n int64
		s.DB.Model(&entity.BankAccount{}).Where("id = ? AND branch_id = ?", id, s.Cabang).Count(&n)
		if n == 0 {
			return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Rekening tidak ditemukan"}
		}
	}
	if err := s.Repo.DeleteBankAccount(id); err != nil {
		s.Log.Error().Err(err).Msg("Failed to delete bank account")
		return &dto.SettingsResponse{}, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to delete bank account"}
	}

	settings, _ := s.Repo.Get()
	return s.toResponse(settings), nil
}

func (s *SettingsService) toResponse(settings *entity.Settings) *dto.SettingsResponse {
	resp := &dto.SettingsResponse{
		ID:           settings.ID,
		BrandColor:   settings.BrandColor,
		StoreName:    settings.StoreName,
		StoreAddress: settings.StoreAddress,
		StorePhone:   settings.StorePhone,
		PPNRate:      settings.PPNRate,
		LabelWidth:   settings.LabelWidth,
		LabelHeight:  settings.LabelHeight,
	}

	if b := s.cabangAktif(); b != nil {
		resp.StoreName = b.Name
		if b.Address != nil {
			resp.StoreAddress = *b.Address
		}
		if b.Phone != nil {
			resp.StorePhone = *b.Phone
		}
	}

	nama := map[string]string{}
	if s.DB != nil {
		var cab []entity.Branch
		s.DB.Select("id", "area").Find(&cab)
		for _, b := range cab {
			nama[b.ID] = b.Area
		}
	}
	for _, ba := range settings.BankAccounts {
		bid := ""
		if ba.BranchID != nil {
			bid = *ba.BranchID
		}
		// Admin hanya melihat rekening cabangnya.
		if !s.SemuaCabang && s.Cabang != "" && bid != s.Cabang {
			continue
		}
		resp.BankAccounts = append(resp.BankAccounts, dto.BankAccountResponse{
			ID:            ba.ID,
			Location:      ba.Location,
			BankName:      ba.BankName,
			AccountNumber: ba.AccountNumber,
			AccountHolder: ba.AccountHolder,
			BranchID:      bid,
			BranchName:    nama[bid],
		})
	}
	return resp
}
