package repository

import (
	"context"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"gorm.io/gorm"
)

type MemberRepository struct {
	DB *gorm.DB
}

func NewMemberRepository(ctx context.Context, db *gorm.DB) *MemberRepository {
	return &MemberRepository{DB: db}
}

func (r *MemberRepository) FindAll(search string, limit, offset int) ([]entity.Member, int64, error) {
	var members []entity.Member
	var total int64

	query := r.DB.Model(&entity.Member{})
	if search != "" {
		like := "%" + search + "%"
		query = query.Where(
			"name LIKE ? OR phone LIKE ? OR member_number LIKE ?",
			like, like, like,
		)
	}
	query.Count(&total)

	if err := query.Order("created_at DESC").Limit(limit).Offset(offset).Find(&members).Error; err != nil {
		return nil, 0, err
	}
	return members, total, nil
}

func (r *MemberRepository) FindByID(id string) (*entity.Member, error) {
	var member entity.Member
	if err := r.DB.Where("id = ?", id).First(&member).Error; err != nil {
		return nil, err
	}
	return &member, nil
}

func (r *MemberRepository) FindByPhone(phone string) (*entity.Member, error) {
	var member entity.Member
	if err := r.DB.Where("phone = ?", phone).First(&member).Error; err != nil {
		return nil, err
	}
	return &member, nil
}

func (r *MemberRepository) Create(member *entity.Member) error {
	return r.DB.Create(member).Error
}

// Update menyimpan perubahan data member.
//
// `points` DI-OMIT, sama seperti `stock` di ProductRepository. Saldo poin
// hanya boleh bergerak lewat UpdatePointsTx (checkout, tebus, reset tahunan)
// yang memakai nilai terkunci di dalam transaksi. Tanpa Omit, form Edit
// Member yang terbuka sejak sebelum customer berbelanja akan menulis balik
// saldo lama saat disimpan, dan poin yang baru didapat hilang tanpa jejak.
//
// Persis pola insiden Sunbay 26 Jul 2026, cuma kolomnya poin, bukan stok.
func (r *MemberRepository) Update(member *entity.Member) error {
	return r.DB.Select("*").Omit("points", "created_at", "branch_id").Save(member).Error
}

func (r *MemberRepository) Delete(id string) error {
	return r.DB.Delete(&entity.Member{}, "id = ?", id).Error
}

// UpdatePointsTx sets member.points to newBalance using the supplied tx.
// Caller logs an audit MemberPointMovement row in the same tx.
func (r *MemberRepository) UpdatePointsTx(tx *gorm.DB, id string, newBalance int) error {
	return tx.Model(&entity.Member{}).Where("id = ?", id).Update("points", newBalance).Error
}

// FindAllWithPositivePoints returns members whose balance > 0. Used by the
// Jan 1 expire cron to enumerate who needs an audit movement.
func (r *MemberRepository) FindAllWithPositivePoints() ([]entity.Member, error) {
	var members []entity.Member
	if err := r.DB.Where("points > 0").Find(&members).Error; err != nil {
		return nil, err
	}
	return members, nil
}
