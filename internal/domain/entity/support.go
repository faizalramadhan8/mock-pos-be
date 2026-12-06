package entity

import (
	"gorm.io/gorm"
	"time"
)

type Member struct {
	ID string `gorm:"type:varchar(36);primary_key;not null" json:"id"`
	// BranchID — cabang (migration 000086). Diisi otomatis dari location lama
	// di BeforeCreate (entity/cabang.go) selama Tahap 2a.
	BranchID *string `gorm:"column:branch_id;type:varchar(36)" json:"branch_id,omitempty"`
	Name     string  `gorm:"type:varchar(200);not null" json:"name"`
	Phone    string  `gorm:"type:varchar(20);not null" json:"phone"`
	Address  string  `gorm:"type:text;null" json:"address,omitempty"`
	// MemberNumber is a pointer so NULL-when-empty plays well with MySQL's
	// UNIQUE constraint — multiple NULLs are allowed, but multiple empty
	// strings are not. The kasir "Tambah Member" form does not require a
	// number, so most members hit this path.
	MemberNumber *string `gorm:"column:member_number;type:varchar(50);null;uniqueIndex" json:"member_number,omitempty"`
	// Points: loyalty balance. Earn = (cash_total / 100_000) * 1000 kalau
	// cash_total tepat kelipatan 100k. Redeem = per-item "tebus" di cart.
	// Reset 0 setiap 1 Januari (cron).
	Points int `gorm:"type:int;not null;default:0" json:"points"`
	// MemberClass: 'platinum' | 'gold' | 'silver'. NULL = belum dikelompokkan.
	//
	// Ditandai manual oleh Bu Santi lewat daftar member, bukan dihitung dari
	// belanja (migration 000083). Dipakai sebagai target harga grosir:
	// tier `class_platinum`/`class_gold`/`class_silver` hanya berlaku untuk
	// member yang kelasnya PERSIS sama, tanpa urutan bertingkat. Platinum
	// tidak otomatis kebagian tier Gold.
	MemberClass *string        `gorm:"column:member_class;type:varchar(20);null;index" json:"member_class,omitempty"`
	CreatedAt   time.Time      `gorm:"default:current_timestamp()" json:"created_at,omitempty"`
	UpdatedAt   time.Time      `gorm:"default:current_timestamp()" json:"updated_at,omitempty"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

func (Member) TableName() string { return "members" }

// MemberPointMovement = append-only audit trail untuk semua perubahan
// member.points. Type: 'earn' (dapat dari belanja kelipatan 100k),
// 'redeem-item' (tebus barang per-row di cart), 'expire-reset' (auto-reset
// 1 Januari), 'adjust' (manual oleh admin). Points signed: + earn, - redeem.
type MemberPointMovement struct {
	ID           string    `gorm:"type:varchar(36);primary_key;not null" json:"id"`
	MemberID     string    `gorm:"column:member_id;type:varchar(36);not null;index" json:"member_id"`
	OrderID      *string   `gorm:"column:order_id;type:varchar(36);null" json:"order_id,omitempty"`
	Type         string    `gorm:"type:varchar(20);not null" json:"type"`
	Points       int       `gorm:"type:int;not null" json:"points"`
	BalanceAfter int       `gorm:"column:balance_after;type:int;not null" json:"balance_after"`
	Note         string    `gorm:"type:text;null" json:"note,omitempty"`
	CreatedBy    *string   `gorm:"column:created_by;type:varchar(36);null" json:"created_by,omitempty"`
	CreatedAt    time.Time `gorm:"default:current_timestamp()" json:"created_at,omitempty"`
}

func (MemberPointMovement) TableName() string { return "member_point_movements" }

type CashSession struct {
	ID string `gorm:"type:varchar(36);primary_key;not null" json:"id"`
	// BranchID — cabang pemilik (migration 000087). WAJIB diisi kode dari
	// cabang aktif; kolomnya NOT NULL dan tidak ada hook pengisi.
	BranchID     string     `gorm:"column:branch_id;type:varchar(36);not null" json:"branch_id"`
	Date         string     `gorm:"type:date;not null" json:"date"`
	OpeningCash  float64    `gorm:"type:decimal(15,2);not null;default:0" json:"opening_cash"`
	OpenedBy     string     `gorm:"type:varchar(200);not null" json:"opened_by"`
	OpenedAt     time.Time  `gorm:"not null;default:current_timestamp()" json:"opened_at"`
	ExpectedCash float64    `gorm:"type:decimal(15,2);null;default:0" json:"expected_cash"`
	ActualCash   float64    `gorm:"type:decimal(15,2);null;default:0" json:"actual_cash"`
	Difference   float64    `gorm:"type:decimal(15,2);null;default:0" json:"difference"`
	Notes        string     `gorm:"type:text;null" json:"notes,omitempty"`
	ClosedBy     string     `gorm:"type:varchar(200);null" json:"closed_by,omitempty"`
	ClosedAt     *time.Time `gorm:"null" json:"closed_at,omitempty"`
	CreatedAt    time.Time  `gorm:"default:current_timestamp()" json:"created_at,omitempty"`
	UpdatedAt    time.Time  `gorm:"default:current_timestamp()" json:"updated_at,omitempty"`
}

func (CashSession) TableName() string { return "cash_sessions" }

type AuditEntry struct {
	ID        string    `gorm:"type:varchar(36);primary_key;not null" json:"id"`
	Action    string    `gorm:"type:varchar(50);not null" json:"action"`
	UserID    string    `gorm:"column:user_id;type:varchar(36);not null" json:"user_id"`
	UserName  string    `gorm:"column:user_name;type:varchar(200);not null" json:"user_name"`
	Details   string    `gorm:"type:text;null" json:"details,omitempty"`
	CreatedAt time.Time `gorm:"default:current_timestamp()" json:"created_at,omitempty"`
}

func (AuditEntry) TableName() string { return "audit_entries" }

type Settings struct {
	ID           string `gorm:"type:varchar(36);primary_key;not null" json:"id"`
	StoreName    string `gorm:"type:varchar(200);not null;default:'Bakeshop'" json:"store_name"`
	StoreAddress string `gorm:"type:text;null" json:"store_address,omitempty"`
	StorePhone   string `gorm:"type:varchar(20);null" json:"store_phone,omitempty"`
	// BrandColor — nama palet warna POS ("biru", "hijau", "ungu", "jingga").
	// Kosong = merah muda bawaan. Di server, bukan di browser, supaya tablet
	// kasir dan laptop Bu Santi menampilkan warna yang sama.
	BrandColor   *string       `gorm:"column:brand_color;type:varchar(20);null" json:"brand_color,omitempty"`
	PPNRate      float64       `gorm:"column:ppn_rate;type:decimal(5,2);not null;default:11" json:"ppn_rate"`
	LabelWidth   int           `gorm:"column:label_width;type:int;not null;default:40" json:"label_width"`
	LabelHeight  int           `gorm:"column:label_height;type:int;not null;default:30" json:"label_height"`
	BankAccounts []BankAccount `gorm:"foreignKey:SettingsID" json:"bank_accounts,omitempty"`
	CreatedAt    time.Time     `gorm:"default:current_timestamp()" json:"created_at,omitempty"`
	UpdatedAt    time.Time     `gorm:"default:current_timestamp()" json:"updated_at,omitempty"`
}

func (Settings) TableName() string { return "settings" }

type BankAccount struct {
	ID string `gorm:"type:varchar(36);primary_key;not null" json:"id"`
	// BranchID — cabang (migration 000086). Diisi otomatis dari location lama
	// di BeforeCreate (entity/cabang.go) selama Tahap 2a.
	BranchID   *string `gorm:"column:branch_id;type:varchar(36)" json:"branch_id,omitempty"`
	SettingsID string  `gorm:"type:varchar(36);not null" json:"settings_id"`
	// Location — rekening ini milik tempat mana: 'store' (Bekasi) atau
	// 'home'. Storefront rumah HANYA menampilkan rekening 'home'; kalau
	// semua ditampilkan, sebagian customer transfer ke rekening Bekasi dan
	// pembukuan yang sudah dipisah tercampur lagi di titik paling awal.
	Location      string    `gorm:"type:varchar(10);not null;default:'store'" json:"location"`
	BankName      string    `gorm:"type:varchar(100);not null" json:"bank_name"`
	AccountNumber string    `gorm:"type:varchar(50);not null" json:"account_number"`
	AccountHolder string    `gorm:"type:varchar(200);not null" json:"account_holder"`
	CreatedAt     time.Time `gorm:"default:current_timestamp()" json:"created_at,omitempty"`
}

func (BankAccount) TableName() string { return "bank_accounts" }
