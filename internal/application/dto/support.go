package dto

type CreateMemberRequest struct {
	Name         string `json:"name" validate:"required"`
	Phone        string `json:"phone" validate:"required"`
	Address      string `json:"address" validate:"omitempty"`
	MemberNumber string `json:"member_number" validate:"omitempty,max=50"`
	// MemberClass: platinum/gold/silver, kosong = belum dikelompokkan.
	MemberClass string `json:"member_class" validate:"omitempty,oneof=platinum gold silver"`
}

type UpdateMemberRequest struct {
	Name  string `json:"name" validate:"omitempty,min=1"`
	Phone string `json:"phone" validate:"omitempty"`
	// Address dan MemberNumber POINTER, alasannya sama dengan MemberClass di
	// bawah: tidak dikirim = jangan diubah, string kosong = kosongkan.
	//
	// Dulu keduanya string biasa dan diterapkan tanpa syarat. Pemilih kelas
	// di daftar member (4 Nov 2026) hanya mengirim member_class, sehingga
	// SETIAP kali Bu Santi memilih kelas, alamat dan nomor member orang itu
	// ikut terhapus. Ditemukan 26 Nov 2026, sehari setelah fiturnya dipakai.
	Address      *string `json:"address" validate:"omitempty"`
	MemberNumber *string `json:"member_number" validate:"omitempty,max=50"`
	// MemberClass dikirim sebagai POINTER supaya tiga keadaan bisa dibedakan:
	// tidak dikirim = jangan diubah, string kosong = lepas kelasnya, berisi
	// nilai = pindah kelas. Tanpa pembedaan itu Bu Santi tidak bisa
	// membatalkan pengelompokan setelah salah tandai.
	MemberClass *string `json:"member_class" validate:"omitempty,oneof=platinum gold silver"`
}

type MemberResponse struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Phone        string  `json:"phone"`
	Address      string  `json:"address,omitempty"`
	MemberNumber string  `json:"member_number,omitempty"`
	Points       int     `json:"points"`
	MemberClass  *string `json:"member_class,omitempty"`
	CreatedAt    string  `json:"created_at"`
}

// MemberPointMovementResponse - 1 row riwayat poin per member.
type MemberPointMovementResponse struct {
	ID           string  `json:"id"`
	OrderID      *string `json:"order_id,omitempty"`
	Type         string  `json:"type"`   // 'earn' | 'redeem-item' | 'expire-reset' | 'adjust'
	Points       int     `json:"points"` // signed
	BalanceAfter int     `json:"balance_after"`
	Note         string  `json:"note,omitempty"`
	CreatedBy    *string `json:"created_by,omitempty"`
	CreatedAt    string  `json:"created_at"`
}

type MemberStatsRequest struct {
	From string `query:"from"`
	To   string `query:"to"`
}

type MemberMonthlyBreakdown struct {
	Month   string  `json:"month"`
	Spend   float64 `json:"spend"`
	Orders  int     `json:"orders"`
	Savings float64 `json:"savings"`
}

type MemberTopProduct struct {
	ProductID string  `json:"product_id"`
	Name      string  `json:"name"`
	Quantity  int     `json:"quantity"`
	Spend     float64 `json:"spend"`
}

type MemberStatsResponse struct {
	MemberID         string                   `json:"member_id"`
	From             string                   `json:"from"`
	To               string                   `json:"to"`
	TotalSpend       float64                  `json:"total_spend"`
	OrderCount       int                      `json:"order_count"`
	AvgBasket        float64                  `json:"avg_basket"`
	TotalSavings     float64                  `json:"total_savings"`
	LastVisit        string                   `json:"last_visit,omitempty"`
	LifetimeSpend    float64                  `json:"lifetime_spend"`
	LifetimeOrders   int                      `json:"lifetime_orders"`
	MonthlyBreakdown []MemberMonthlyBreakdown `json:"monthly_breakdown"`
	TopProducts      []MemberTopProduct       `json:"top_products"`
}

type OpenCashSessionRequest struct {
	Date        string  `json:"date" validate:"required"`
	OpeningCash float64 `json:"opening_cash"`
	OpenedBy    string  `json:"opened_by" validate:"required"`
}

type CloseCashSessionRequest struct {
	ExpectedCash float64 `json:"expected_cash"`
	ActualCash   float64 `json:"actual_cash"`
	Difference   float64 `json:"difference"`
	Notes        string  `json:"notes"`
	ClosedBy     string  `json:"closed_by" validate:"required"`
}

type CashSessionResponse struct {
	ID           string  `json:"id"`
	Date         string  `json:"date"`
	OpeningCash  float64 `json:"opening_cash"`
	OpenedBy     string  `json:"opened_by"`
	OpenedAt     string  `json:"opened_at"`
	ExpectedCash float64 `json:"expected_cash"`
	ActualCash   float64 `json:"actual_cash"`
	Difference   float64 `json:"difference"`
	Notes        string  `json:"notes,omitempty"`
	ClosedBy     string  `json:"closed_by,omitempty"`
	ClosedAt     *string `json:"closed_at,omitempty"`
}

type CreateAuditEntryRequest struct {
	Action   string `json:"action" validate:"required"`
	UserID   string `json:"user_id" validate:"required"`
	UserName string `json:"user_name" validate:"required"`
	Details  string `json:"details"`
}

type AuditEntryResponse struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	UserID    string `json:"user_id"`
	UserName  string `json:"user_name"`
	Details   string `json:"details,omitempty"`
	CreatedAt string `json:"created_at"`
}

type UpdateSettingsRequest struct {
	StoreName    string  `json:"store_name"`
	StoreAddress string  `json:"store_address"`
	StorePhone   string  `json:"store_phone"`
	BrandColor   *string `json:"brand_color,omitempty" validate:"omitempty,oneof=biru hijau ungu jingga"`
	// Pointer: tidak dikirim = jangan diubah. Dulu float64 biasa, jadi
	// permintaan yang tidak membawa PPN (admin cabang yang hanya mengubah
	// nama/alamat toko) terbaca sebagai PPN 0 dan menimpanya.
	PPNRate     *float64 `json:"ppn_rate"`
	LabelWidth  int      `json:"label_width"`
	LabelHeight int      `json:"label_height"`
}

type AddBankAccountRequest struct {
	// Location — 'store' (Bekasi) atau 'home'. Kosong = 'store', supaya
	// pemanggil lama tidak berubah perilakunya.
	Location      string `json:"location" validate:"omitempty,oneof=store home"`
	BankName      string `json:"bank_name" validate:"required"`
	AccountNumber string `json:"account_number" validate:"required"`
	AccountHolder string `json:"account_holder" validate:"required"`
}

type SettingsResponse struct {
	ID           string                `json:"id"`
	BrandColor   *string               `json:"brand_color,omitempty"`
	StoreName    string                `json:"store_name"`
	StoreAddress string                `json:"store_address,omitempty"`
	StorePhone   string                `json:"store_phone,omitempty"`
	PPNRate      float64               `json:"ppn_rate"`
	LabelWidth   int                   `json:"label_width"`
	LabelHeight  int                   `json:"label_height"`
	BankAccounts []BankAccountResponse `json:"bank_accounts"`
}

type BankAccountResponse struct {
	ID            string `json:"id"`
	Location      string `json:"location"`
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountHolder string `json:"account_holder"`
	// Cabang pemilik rekening (Tahap 2b). Superadmin melihat rekening semua
	// cabang, jadi tiap baris perlu menyebut miliknya siapa.
	BranchID   string `json:"branch_id,omitempty"`
	BranchName string `json:"branch_name,omitempty"`
}

type DashboardResponse struct {
	Revenue         float64              `json:"revenue"`
	OrderCount      int64                `json:"order_count"`
	ProductCount    int64                `json:"product_count"`
	LowStockCount   int64                `json:"low_stock_count"`
	RecentOrders    []OrderResponse      `json:"recent_orders,omitempty"`
	LowStockItems   []ProductResponse    `json:"low_stock_items,omitempty"`
	ExpiringBatches []StockBatchResponse `json:"expiring_batches,omitempty"`
}
