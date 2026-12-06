package dto

// EcomAdminOrderListItem — 1 row untuk table view "Pesanan Online" di admin
// panel. Info compact — admin klik row untuk lihat detail full.
type EcomAdminOrderListItem struct {
	ID            string  `json:"id"`
	Total         float64 `json:"total"`
	ShippingCost  float64 `json:"shipping_cost"`
	EcomStatus    string  `json:"ecom_status"`
	ItemCount     int     `json:"item_count"`
	Recipient     string  `json:"recipient"`
	Courier       string  `json:"courier,omitempty"`
	AWB           string  `json:"awb,omitempty"`
	CreatedAt     string  `json:"created_at"`
	PaymentMethod string  `json:"payment_method,omitempty"`
	// Toko asal pesanan. Di daftar Gabungan, dua pesanan terlihat sama persis
	// tanpa ini — dan yang menentukan paketnya dijemput di mana adalah ini.
	Location  string `json:"location"`
	StoreName string `json:"store_name,omitempty"`
	// Terisi kalau pesanan ini satu pembayaran dengan pesanan lain.
	CheckoutGroupID string `json:"checkout_group_id,omitempty"`
	// Fulfillment — "delivery" / "pickup". HasProof — bukti transfer sudah
	// diunggah (penanda "perlu dicek" di daftar). Customer — nama pemesan.
	Fulfillment string `json:"fulfillment"`
	HasProof    bool   `json:"has_proof"`
	Customer    string `json:"customer,omitempty"`
}

// EcomAdminOrderListResponse — list + cursor + count summary per status
// untuk render badge di tab filter FE.
type EcomAdminOrderListResponse struct {
	Items          []EcomAdminOrderListItem `json:"items"`
	NextCursor     string                   `json:"next_cursor,omitempty"`
	CountsByStatus map[string]int           `json:"counts_by_status"`
}

// AdminUpdateStatusRequest — body untuk PATCH ubah status manual.
type AdminUpdateStatusRequest struct {
	// `delivered` sempat tidak ada di daftar ini, padahal tombol "Tandai
	// Sampai Kurir" di panel admin mengirimnya: tombol itu selalu ditolak 400
	// (ditemukan 2 Des 2026). `ready_pickup` = "Siap diambil" (ambil di toko).
	// Transisi mana yang sah tetap diatur isValidTransition.
	Status string `json:"status" validate:"required,oneof=paid processing shipped delivered ready_pickup completed cancelled"`
}

// AdminSetShippingRequest — body untuk input resi (auto-transition ke shipped).
type AdminSetShippingRequest struct {
	AWB     string `json:"awb" validate:"required,min=3,max=100"`
	Courier string `json:"courier,omitempty"`
	Service string `json:"service,omitempty"`
}
