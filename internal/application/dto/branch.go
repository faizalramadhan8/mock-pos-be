package dto

// BranchPublicResponse — yang boleh dilihat siapa saja (landing page
// tbksanti.id). Cabang bertipe `online` adalah toko rumah: alamat dan titik
// petanya TIDAK pernah dikirim di sini.
type BranchPublicResponse struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	Area string `json:"area"`
	Type string `json:"type"`
	// Location — kolom `location` lama (`store`/`home`) yang dipakai produk
	// dan keranjang sampai Tahap 2. Storefront memakainya untuk mencocokkan
	// blok toko di checkout dengan cabangnya (ambil di toko).
	Location      string   `json:"location,omitempty"`
	Address       *string  `json:"address,omitempty"`
	Phone         *string  `json:"phone,omitempty"`
	Latitude      *float64 `json:"latitude,omitempty"`
	Longitude     *float64 `json:"longitude,omitempty"`
	OpeningHours  *string  `json:"opening_hours,omitempty"`
	PhotoURL      *string  `json:"photo_url,omitempty"`
	PickupEnabled bool     `json:"pickup_enabled"`
	// ShopURL kosong = cabang ini belum bisa dibelanjai online (offline, atau
	// storefront-nya belum dinyalakan). Landing page menyembunyikan tombol
	// "Belanja di sini" kalau kosong, supaya customer tidak mendarat di toko
	// yang kosong.
	ShopURL string `json:"shop_url"`
}

// UpdateBranchRequest — semua pointer: nil = tidak diubah, string kosong =
// dikosongkan. Pelajaran bug member 26 Nov 2026: form yang mengirim sebagian
// kolom tidak boleh menghapus sisanya.
type UpdateBranchRequest struct {
	Name         *string  `json:"name" validate:"omitempty,max=120"`
	Area         *string  `json:"area" validate:"omitempty,max=60"`
	Address      *string  `json:"address"`
	Phone        *string  `json:"phone" validate:"omitempty,max=20"`
	Latitude     *float64 `json:"latitude"`
	Longitude    *float64 `json:"longitude"`
	ClearPoint   bool     `json:"clear_point"`
	OpeningHours *string  `json:"opening_hours" validate:"omitempty,max=300"`
	PhotoURL     *string  `json:"photo_url" validate:"omitempty,max=500"`
	// PickupEnabled — ambil di toko. Ditolak untuk cabang `online`: tidak ada
	// toko yang bisa didatangi.
	PickupEnabled *bool `json:"pickup_enabled"`
	// IsActive — nonaktifkan cabang: karyawannya tidak bisa membuka kasir,
	// cabangnya hilang dari landing page. Datanya tidak dihapus.
	IsActive *bool `json:"is_active"`
}

// CreateBranchRequest — buka cabang baru (Tahap 4). Cabang baru mulai
// KOSONG (keputusan 5 Des 2026): produk, harga, supplier, kategori, stok,
// member, dan rekening diisi sendiri.
type CreateBranchRequest struct {
	Slug         string `json:"slug" validate:"required,min=2,max=30"`
	Name         string `json:"name" validate:"required,max=120"`
	Area         string `json:"area" validate:"required,max=60"`
	Address      string `json:"address"`
	Phone        string `json:"phone" validate:"omitempty,max=20"`
	OpeningHours string `json:"opening_hours" validate:"omitempty,max=300"`
}
