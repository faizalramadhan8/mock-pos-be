package dto

// ─── Shipping ─────────────────────────────────────────────────────────
type ShippingRateRequest struct {
	AddressID string `json:"address_id" validate:"required,uuid"`
	// Kalau non-empty, ongkir dihitung berdasar berat item ini saja (partial
	// cart / buy-now). Empty = pakai seluruh cart. BuyNowItems override
	// SelectedItemIDs kalau dua-duanya diisi.
	SelectedItemIDs []string     `json:"selected_item_ids,omitempty"`
	BuyNowItems     []BuyNowItem `json:"buy_now_items,omitempty"`
}

type ShippingRate struct {
	Courier     string  `json:"courier"`
	CourierName string  `json:"courier_name"`
	Service     string  `json:"service"`
	ServiceName string  `json:"service_name"`
	Cost        float64 `json:"cost"`
	ETD         string  `json:"etd"`
}

// ShippingRateGroup — ongkir untuk SATU toko.
//
// Keranjang boleh berisi barang dari dua toko, dan tiap toko dikirim dari
// alamat yang berbeda — jadi tarifnya dihitung sendiri-sendiri dan customer
// memilih kurir per toko. Ini yang dilakukan Tokopedia/Shopee, dan satu-satunya
// cara yang benar di sini karena satu `orders` cuma punya satu kurir, satu
// ongkir, dan satu resi.
type ShippingRateGroup struct {
	Location         string         `json:"location"` // "home" | "store"
	StoreName        string         `json:"store_name"`
	TotalWeightGrams int            `json:"total_weight_grams"`
	Subtotal         float64        `json:"subtotal"`
	Rates            []ShippingRate `json:"rates"`
	// Error — kalau toko INI gagal dihitung ongkirnya (mis. alamat jemputnya
	// belum diisi). Toko lain tetap bisa dipilih; mematikan seluruh halaman
	// gara-gara satu toko membuat customer tidak bisa belanja sama sekali.
	Error string `json:"error,omitempty"`
}

type ShippingRatesResponse struct {
	Address struct {
		Label         string `json:"label"`
		RecipientName string `json:"recipient_name"`
		City          string `json:"city"`
		Province      string `json:"province"`
	} `json:"address"`
	TotalWeightGrams int `json:"total_weight_grams"`
	// Groups — satu entri per toko yang punya barang di keranjang.
	//
	// Field datar `rates` yang lama SENGAJA dihapus, bukan dipertahankan
	// berisi grup pertama: bundel FE lama yang membacanya akan memakai ongkir
	// satu toko untuk seluruh keranjang — salah yang tidak kelihatan. Tanpa
	// field itu, FE lama gagal dengan jelas dan ketahuan seketika.
	Groups []ShippingRateGroup `json:"groups"`
}

// ─── Checkout ─────────────────────────────────────────────────────────

// CheckoutGroupRequest — pilihan pengiriman untuk SATU toko.
//
// Satu `orders` cuma muat satu kurir, satu ongkir, satu resi, dan satu titik
// jemput. Jadi keranjang berisi dua toko menghasilkan dua pesanan, masing-
// masing dengan kurir dan ongkirnya sendiri — persis seperti Tokopedia.
type CheckoutGroupRequest struct {
	Location string `json:"location" validate:"required,oneof=home store"`
	// Fulfillment — "delivery" (bawaan, kosong = delivery) atau "pickup".
	// Pickup hanya diterima kalau cabang toko ini menyalakan ambil di toko.
	Fulfillment string `json:"fulfillment,omitempty" validate:"omitempty,oneof=delivery pickup"`
	// Courier + Service = CODE Biteship (mis. "sicepat"+"reg"). Wajib untuk
	// delivery (diperiksa di usecase, karena validator tidak tahu soal
	// pickup) supaya CreateBiteshipShipment bisa memanggil /v1/orders.
	// *Name = display friendly untuk UI. Opsional.
	ShippingCourier     string  `json:"shipping_courier"`
	ShippingCourierName string  `json:"shipping_courier_name,omitempty"`
	ShippingService     string  `json:"shipping_service"`
	ShippingServiceName string  `json:"shipping_service_name,omitempty"`
	ShippingCost        float64 `json:"shipping_cost" validate:"gte=0"`
	ShippingETD         string  `json:"shipping_etd"`
	// VoucherCode — voucher TOKO INI. Voucher milik toko lain ditolak, supaya
	// potongan satu toko tidak pernah ditanggung toko satunya.
	VoucherCode string `json:"voucher_code,omitempty"`
}

type CheckoutCreateRequest struct {
	// AddressID — wajib kalau ada toko yang dikirim. Checkout yang semuanya
	// ambil di toko tidak butuh alamat (diperiksa di usecase).
	AddressID string `json:"address_id" validate:"omitempty,uuid"`
	// Groups — satu entri per toko yang ada barangnya di keranjang. Field
	// pengiriman yang dulu datar di sini SENGAJA dihapus, bukan dipertahankan
	// sebagai cadangan: payload lama yang lolos akan memakai satu kurir untuk
	// dua toko dan menghasilkan ongkir yang salah tanpa gejala. Sekarang
	// payload lama ditolak 400 dengan jelas.
	Groups []CheckoutGroupRequest `json:"groups" validate:"required,min=1,dive"`
	Notes  string                 `json:"notes,omitempty"`
	// Tidak dipakai lagi sejak pindah ke Midtrans Snap (24 Nov 2026): kanal
	// dipilih di layar Snap, bukan di sini, dan yang mengisi kolomnya di
	// pesanan adalah webhook (dari `payment_type`).
	//
	// Field-nya dipertahankan dan tetap TIDAK `required` supaya bundel FE
	// lama yang masih mengirimnya tidak ditolak 400 sebelum sempat ter-
	// refresh. Isinya diabaikan.
	PaymentChannel         string `json:"payment_channel,omitempty"`
	PaymentChannelCategory string `json:"payment_channel_category,omitempty"`
	// Selected cart items — kalau kosong = pakai SEMUA cart item.
	// Kalau di-set = hanya item dengan id ini yang di-checkout (partial cart).
	// Item cart lain TIDAK di-hapus, tetap tersimpan untuk checkout berikutnya.
	SelectedItemIDs []string `json:"selected_item_ids,omitempty"`
	// Buy-now mode — bypass cart entirely. Kalau di-set, checkout langsung
	// dari list ini (bukan dari cart DB). Cart user tidak disentuh.
	BuyNowItems []BuyNowItem `json:"buy_now_items,omitempty"`
}

// PickupInfo — toko tempat pesanan pickup diambil. Dari data cabang saat
// ditampilkan, jadi jam buka yang berubah langsung terlihat.
type PickupInfo struct {
	StoreName    string   `json:"store_name"`
	Area         string   `json:"area,omitempty"`
	Address      *string  `json:"address,omitempty"`
	Phone        *string  `json:"phone,omitempty"`
	OpeningHours *string  `json:"opening_hours,omitempty"`
	Latitude     *float64 `json:"latitude,omitempty"`
	Longitude    *float64 `json:"longitude,omitempty"`
	ReadyAt      *string  `json:"ready_at,omitempty"`
	// Siapa yang mengambil — pesanan pickup tidak punya alamat penerima,
	// jadi ini satu-satunya cara kasir mencocokkan orang yang datang.
	CustomerName  string `json:"customer_name,omitempty"`
	CustomerPhone string `json:"customer_phone,omitempty"`
}

// BuyNowItem — payload direct-checkout dari tombol "Beli Sekarang" di PDP.
type BuyNowItem struct {
	ProductID string `json:"product_id" validate:"required,uuid"`
	Quantity  int    `json:"quantity" validate:"required,min=1"`
}

// CheckoutOrderSummary — satu pesanan hasil checkout (satu toko).
type CheckoutOrderSummary struct {
	OrderID         string  `json:"order_id"`
	Location        string  `json:"location"`
	StoreName       string  `json:"store_name"`
	Subtotal        float64 `json:"subtotal"`
	ShippingCost    float64 `json:"shipping_cost"`
	VoucherCode     string  `json:"voucher_code,omitempty"`
	VoucherDiscount float64 `json:"voucher_discount,omitempty"`
	Total           float64 `json:"total"`
}

type CheckoutCreateResponse struct {
	// CheckoutGroupID — pengikat semua pesanan dari satu kali checkout.
	// Satu pembayaran menutup seluruhnya.
	CheckoutGroupID string                 `json:"checkout_group_id"`
	Orders          []CheckoutOrderSummary `json:"orders"`
	// OrderID — pesanan PERTAMA. Dipertahankan supaya FE punya satu tujuan
	// jelas untuk diarahkan setelah checkout (dan jalur lama yang cuma butuh
	// satu id tetap jalan).
	OrderID string `json:"order_id"`
	// GrandTotal — yang harus ditransfer customer, mencakup semua toko.
	GrandTotal   float64 `json:"grand_total"`
	Subtotal     float64 `json:"subtotal"`
	ShippingCost float64 `json:"shipping_cost"`
	// Total — alias GrandTotal, untuk pemanggil yang sudah terbiasa.
	Total           float64 `json:"total"`
	VoucherDiscount float64 `json:"voucher_discount,omitempty"`
	// PG checkout URL — customer buka link ini untuk membayar.
	PaymentURL     string `json:"payment_url,omitempty"`
	PaymentChannel string `json:"payment_channel,omitempty"`
	// Kalau PG dimatikan/belum dikonfigurasi, mode="manual" — customer
	// diarahkan ke halaman pesanan dengan info transfer bank.
	PaymentMode string `json:"payment_mode"` // "pg" | "manual"
	EcomStatus  string `json:"ecom_status"`  // "pending_payment"
}

// ─── Customer order list ─────────────────────────────────────────────
type CustomerOrderListItem struct {
	ID            string  `json:"id"`
	Total         float64 `json:"total"`
	EcomStatus    string  `json:"ecom_status"`
	ItemCount     int     `json:"item_count"`
	FirstItem     string  `json:"first_item"` // preview: nama produk pertama
	CreatedAt     string  `json:"created_at"`
	PaymentPaidAt *string `json:"payment_paid_at,omitempty"`
	// Terisi kalau pesanan ini satu pembayaran dengan pesanan lain (keranjang
	// dua toko). Tanpa penandanya customer melihat dua baris untuk satu
	// transfer dan mengira ditagih dua kali.
	CheckoutGroupID string `json:"checkout_group_id,omitempty"`
	StoreName       string `json:"store_name,omitempty"`
}

type CustomerOrderDetail struct {
	ID string `json:"id"`
	// Location — toko pesanan ("home"/"store"). Dipakai label cetak untuk
	// mengambil alamat pengirim toko yang benar.
	Location     string  `json:"location"`
	Subtotal     float64 `json:"subtotal"`
	ShippingCost float64 `json:"shipping_cost"`
	Total        float64 `json:"total"`
	EcomStatus   string  `json:"ecom_status"`
	// Waktu kurir tandai sampai. FE tampil "Sampai N hari lalu — konfirmasi
	// ya!" reminder + gate tombol "Konfirmasi Diterima". NULL untuk order
	// yang belum sampai (pending_payment/paid/processing/shipped).
	EcomDeliveredAt *string `json:"ecom_delivered_at,omitempty"`
	CreatedAt       string  `json:"created_at"`

	// Satu checkout bisa menghasilkan beberapa pesanan (keranjang dua toko),
	// dan customer membayarnya SEKALI. Tanpa keterangan ini admin melihat dua
	// tagihan untuk satu transfer dan berisiko mengira uangnya kurang —
	// atau, kalau dikonfirmasi dua kali, mengira uangnya masuk dua kali.
	CheckoutGroupID string              `json:"checkout_group_id,omitempty"`
	GroupOrders     []OrderGroupSibling `json:"group_orders,omitempty"`
	GroupTotal      float64             `json:"group_total,omitempty"`

	// Bukti transfer yang di-upload customer (URL di /storage). Kosong =
	// belum upload. Dipakai customer untuk melihat yang sudah dikirim, dan
	// admin untuk memeriksa sebelum mengonfirmasi pembayaran.
	PaymentProof string `json:"payment_proof,omitempty"`
	// PaymentConfirmedBy — nama orang toko yang menandai lunas (kasir/admin).
	// Hanya diisi di tampilan admin/kasir, tidak pernah untuk customer.
	PaymentConfirmedBy string `json:"payment_confirmed_by,omitempty"`
	// LabelBiteship — tombol label resmi Biteship boleh tampil (admin/kasir
	// saja): saklar BITESHIP_LABEL_API menyala + kurir dipesan lewat Biteship
	// + bukan ambil di toko.
	LabelBiteship bool `json:"label_biteship,omitempty"`

	Items []CustomerOrderItemDetail `json:"items"`

	// Fulfillment — "delivery" atau "pickup". Pickup tidak punya alamat,
	// kurir, maupun resi; yang ditampilkan adalah Pickup di bawah.
	Fulfillment string      `json:"fulfillment"`
	Pickup      *PickupInfo `json:"pickup,omitempty"`

	// RekeningTujuan — rekening transfer manual milik TOKO pesanan ini
	// (Tahap 3). Dulu halaman pesanan mengambil rekening dari pengaturan
	// umum (selalu rumah), jadi pesanan Bekasi menyuruh transfer ke rekening
	// rumah. Sekarang dikirim bersama pesanannya.
	//
	// Tanpa omitempty: daftar kosong harus terkirim sebagai [] supaya FE
	// menampilkan "hubungi admin", bukan jatuh ke rekening pengaturan umum
	// (di domain utama = rekening rumah) untuk pesanan Bekasi.
	RekeningTujuan []RekeningPublik `json:"rekening_tujuan"`
	// KontakWA — nomor WA toko pesanan ini, alasan yang sama dengan rekening.
	KontakWA string `json:"kontak_wa"`

	Shipping struct {
		// Courier + ServiceName = DISPLAY-friendly (mis. "SiCepat"+"Reguler").
		// FE render langsung. Code (sicepat/reg) tidak di-expose ke customer,
		// disimpan di DB untuk downstream Biteship API.
		Courier     string `json:"courier"`
		ServiceName string `json:"service_name"`
		ETD         string `json:"etd"`
		AWB         string `json:"awb,omitempty"`
		// TrackingURL = public Biteship link untuk customer klik "Lacak Paket".
		// Sudah include peta + history — hemat CS "resi sudah tapi belum update".
		TrackingURL     string `json:"tracking_url,omitempty"`
		BiteshipOrderID string `json:"biteship_order_id,omitempty"` // admin-visible; kalau tidak kosong = auto-resi via Biteship API
		Address         struct {
			Label          string `json:"label"`
			RecipientName  string `json:"recipient_name"`
			RecipientPhone string `json:"recipient_phone"`
			StreetAddress  string `json:"street_address"`
			Subdistrict    string `json:"subdistrict"`
			District       string `json:"district"`
			City           string `json:"city"`
			Province       string `json:"province"`
			Zipcode        string `json:"zipcode"`
			Notes          string `json:"notes,omitempty"`
		} `json:"address"`
	} `json:"shipping"`

	Payment struct {
		Mode string `json:"mode"` // "pg" | "manual"
		// Midtrans Snap. PaymentURL = halaman pembayaran yang customer buka.
		// Channel baru terisi SETELAH customer memilihnya di layar Snap, jadi
		// saat pesanan baru dibuat nilainya masih kosong.
		PaymentURL      string  `json:"payment_url,omitempty"`
		Channel         string  `json:"channel,omitempty"`
		ChannelCategory string  `json:"channel_category,omitempty"`
		Reference       string  `json:"reference,omitempty"`
		PaidAt          *string `json:"paid_at,omitempty"`
		ExpiredAt       *string `json:"expired_at,omitempty"`
	} `json:"payment"`
}

// OrderGroupSibling — pesanan lain dalam satu pembayaran yang sama.
type OrderGroupSibling struct {
	OrderID   string  `json:"order_id"`
	StoreName string  `json:"store_name"`
	Total     float64 `json:"total"`
	Status    string  `json:"status,omitempty"`
	IsSelf    bool    `json:"is_self"`
}

type CustomerOrderItemDetail struct {
	ProductID string  `json:"product_id"`
	Name      string  `json:"name"`
	Quantity  int     `json:"quantity"`
	UnitPrice float64 `json:"unit_price"`
	Subtotal  float64 `json:"subtotal"`
	Image     string  `json:"image,omitempty"`
}

// RekeningPublik — rekening tujuan transfer yang boleh dilihat customer.
type RekeningPublik struct {
	BankName      string `json:"bank_name"`
	AccountNumber string `json:"account_number"`
	AccountHolder string `json:"account_holder"`
}

// PengirimLabel — identitas pengirim di label paket (dari ecom_settings,
// sumber yang sama dengan titik jemput kurir).
type PengirimLabel struct {
	Nama    string `json:"nama"`
	Alamat  string `json:"alamat"`
	Telepon string `json:"telepon"`
}

// PesananOnlineKasir — detail pesanan untuk tab Pesanan Online di kasir.
type PesananOnlineKasir struct {
	*CustomerOrderDetail
	Pengirim PengirimLabel `json:"pengirim"`
	// Customer — nama akun pemesan, untuk mencocokkan orang yang datang
	// mengambil pesanan.
	Customer string `json:"customer"`
}
