package entity

import "time"

// Branch — satu cabang Toko Bahan Kue Santi (Tahap 1 multi-cabang, migration
// 000084). Lihat bagian "Arah berikutnya: multi-cabang" di CLAUDE.md.
//
// Type: `offline` (toko fisik saja) · `online` (storefront saja, tanpa kasir)
// · `hybrid` (keduanya).
//
// LegacyLocation menjembatani kolom `location` lama (`store`/`home`) sampai
// Tahap 2 mengganti semuanya dengan `branch_id`.
type Branch struct {
	ID             string    `gorm:"type:varchar(36);primaryKey" json:"id"`
	Slug           string    `gorm:"type:varchar(40);not null;uniqueIndex" json:"slug"`
	Name           string    `gorm:"type:varchar(120);not null" json:"name"`
	Area           string    `gorm:"type:varchar(60);not null" json:"area"`
	Type           string    `gorm:"type:varchar(10);not null" json:"type"`
	LegacyLocation *string   `gorm:"column:legacy_location;type:varchar(10)" json:"legacy_location,omitempty"`
	Address        *string   `gorm:"type:text" json:"address,omitempty"`
	Phone          *string   `gorm:"type:varchar(20)" json:"phone,omitempty"`
	Latitude       *float64  `gorm:"type:decimal(10,7)" json:"latitude,omitempty"`
	Longitude      *float64  `gorm:"type:decimal(10,7)" json:"longitude,omitempty"`
	OpeningHours   *string   `gorm:"column:opening_hours;type:varchar(300)" json:"opening_hours,omitempty"`
	PhotoURL       *string   `gorm:"column:photo_url;type:varchar(500)" json:"photo_url,omitempty"`
	PickupEnabled  bool      `gorm:"column:pickup_enabled;not null;default:0" json:"pickup_enabled"`
	IsActive       bool      `gorm:"column:is_active;not null;default:1" json:"is_active"`
	SortOrder      int       `gorm:"column:sort_order;not null;default:0" json:"sort_order"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (Branch) TableName() string { return "branches" }
