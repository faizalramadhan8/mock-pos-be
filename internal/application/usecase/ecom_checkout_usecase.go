package usecase

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/email"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/midtrans"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type EcomCheckoutService struct {
	// Toko — location yang DIPAKSA alamat cabang (Tahap 3). Kosong =
	// domain utama, tidak dipaksa. Lihat ecom_toko.go.
	Toko     string
	DB       *gorm.DB
	Log      *zerolog.Logger
	Midtrans *midtrans.Client
	Email    *email.Client
	Voucher  *EcomVoucherService
	// Shipping — dipakai menghitung ulang ongkir di server (lihat
	// ongkirDariServer). Nil = tidak dihitung ulang (tes / service lama).
	Shipping *EcomShippingService
	// Push — kabari karyawan cabang saat pesanan online lunas (6 Des 2026).
	Push   *PushService
	AppURL string
}

func NewEcomCheckoutService(ctx context.Context, db *gorm.DB) *EcomCheckoutService {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	cfg := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	return &EcomCheckoutService{
		DB:       db,
		Log:      logger,
		Midtrans: midtrans.NewClient(cfg.MidtransServerKey, cfg.MidtransSignatureKey, cfg.MidtransIsProd),
		Email:    email.NewClient(cfg.BrevoAPIKey, cfg.BrevoSenderEmail, cfg.BrevoSenderName),
		Voucher:  NewEcomVoucherService(ctx, db),
		Shipping: NewEcomShippingService(ctx, db),
		Push:     NewPushService(ctx, db),
		AppURL:   cfg.AppURL,
	}
}

// CreateOrder — end-to-end checkout: validate cart + address, create Order,
// decrement stock (reserve), clear cart, request Snap token.
// Kalau Midtrans belum configured, mode "manual" (customer transfer bank
// manual, Bu Santi verify).
// CartSubtotal — compute total dari cart user pakai harga effective ecom.
// Dipakai voucher validate endpoint supaya FE tidak perlu kirim subtotal
// (yang bisa di-tamper). Kalau selectedIDs non-empty, hanya sum item itu.
// `location` kosong = seluruh keranjang; diisi = hanya barang toko itu.
// Dipakai validasi voucher, yang minimum belanjanya harus dihitung dari
// subtotal satu toko saja.
func (s *EcomCheckoutService) CartSubtotal(userID string, selectedIDs []string, location string) (float64, *dto.ApiError) {
	var cart []entity.EcomCartItem
	q := s.DB.Preload("Product").Where("user_id = ?", userID)
	if len(selectedIDs) > 0 {
		q = q.Where("id IN ?", selectedIDs)
	}
	if err := q.Find(&cart).Error; err != nil {
		return 0, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to fetch cart"}
	}
	filterLoc := strings.TrimSpace(location)
	sub := 0.0
	for _, c := range cart {
		if c.Product == nil {
			continue
		}
		if filterLoc != "" && TempatSah(c.Product.Location) != TempatSah(filterLoc) {
			continue
		}
		// Lewat penghitung yang sama dengan CreateOrder. Kalau dihitung
		// terpisah, subtotal di keranjang bisa berbeda dari yang ditagih —
		// dan selisih seperti itu paling merusak kepercayaan saat ketahuan di
		// layar pembayaran.
		sub += computeEcomLinePrice(s.DB, c.Product, c.Quantity).LineTotal
	}
	return sub, nil
}

// CreateOrder — checkout lintas toko.
//
// Keranjang boleh campur: gula dari toko rumah + terigu dari Bekasi. Satu
// baris `orders` cuma muat SATU kurir, SATU ongkir, SATU resi, dan satu titik
// jemput — jadi tiap toko menghasilkan pesanannya sendiri, diikat
// `checkout_group_id` supaya satu pembayaran menutup semuanya. Itu juga yang
// Tokopedia/Shopee lakukan.
//
// Semuanya dalam SATU transaksi: kalau toko kedua gagal (stok keburu habis,
// voucher tidak valid), toko pertama ikut dibatalkan dan stoknya kembali.
// Separuh checkout yang berhasil jauh lebih buruk daripada checkout yang
// gagal utuh — customer sudah membayar sebagian tanpa tahu bagian mana.
func (s *EcomCheckoutService) CreateOrder(userID string, userEmail, userPhone, userName string, req dto.CheckoutCreateRequest) (*dto.CheckoutCreateResponse, *dto.ApiError) {
	// Ambil di toko (2 Des 2026): alamat hanya wajib kalau ada toko yang
	// dikirim. Pilihan pickup diperiksa ke data cabang SEBELUM transaksi,
	// supaya pesan salahnya jelas dan tidak ada stok yang sempat dipotong.
	perluAlamat := false
	for i, g := range req.Groups {
		if g.Fulfillment == "" {
			req.Groups[i].Fulfillment = FulfillmentDelivery
		}
		if req.Groups[i].Fulfillment == FulfillmentPickup {
			if CabangAmbil(s.DB, g.Location) == nil {
				return nil, &dto.ApiError{
					StatusCode: fiber.ErrBadRequest,
					Message:    NamaToko(s.DB, g.Location) + " belum melayani ambil di toko",
				}
			}
			continue
		}
		perluAlamat = true
		if strings.TrimSpace(g.ShippingCourier) == "" || strings.TrimSpace(g.ShippingService) == "" {
			return nil, &dto.ApiError{
				StatusCode: fiber.ErrBadRequest,
				Message:    "Kurir untuk " + NamaToko(s.DB, g.Location) + " belum dipilih",
			}
		}
	}

	// Load address (verify owner).
	var addr entity.EcomAddress
	if perluAlamat {
		if req.AddressID == "" {
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Pilih alamat pengiriman"}
		}
		if err := s.DB.Where("id = ? AND user_id = ? AND deleted_at IS NULL", req.AddressID, userID).First(&addr).Error; err != nil {
			return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Alamat tidak ditemukan"}
		}
	}

	if perluAlamat {
		if fail := s.ongkirDariServer(userID, &req); fail != nil {
			return nil, fail
		}
	}

	tx := s.DB.Begin()
	if tx.Error != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to start tx"}
	}

	// Build "checkout lines" — bisa dari 3 sumber (saling eksklusif):
	//   1. BuyNowItems (buy-now dari halaman produk) — lewati keranjang
	//   2. SelectedItemIDs (sebagian keranjang)
	//   3. Seluruh keranjang
	type checkoutLine struct {
		Product  *entity.Product
		Quantity int
		CartID   string // "" kalau buy-now
	}
	lines := []checkoutLine{}

	if len(req.BuyNowItems) > 0 {
		for _, bn := range req.BuyNowItems {
			var p entity.Product
			// Penyaring `location = 'home'` dihapus: buy-now sekarang bisa
			// datang dari toko mana pun. Yang menjaga tetap `ecom_is_available`
			// di bawah — itu yang menentukan barang boleh dijual online.
			if err := tx.Where("id = ? AND deleted_at IS NULL", bn.ProductID).First(&p).Error; err != nil {
				tx.Rollback()
				return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Produk tidak ditemukan"}
			}
			lines = append(lines, checkoutLine{Product: &p, Quantity: bn.Quantity})
		}
	} else {
		var cart []entity.EcomCartItem
		q := tx.Preload("Product").Where("user_id = ?", userID)
		if len(req.SelectedItemIDs) > 0 {
			q = q.Where("id IN ?", req.SelectedItemIDs)
		}
		if err := q.Find(&cart).Error; err != nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to fetch cart"}
		}
		if len(cart) == 0 {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Tidak ada item yang dipilih"}
		}
		for _, c := range cart {
			lines = append(lines, checkoutLine{Product: c.Product, Quantity: c.Quantity, CartID: c.ID})
		}
	}

	// Kelompokkan per tempat.
	perTempat := map[string][]checkoutLine{}
	for _, ln := range lines {
		if ln.Product == nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Produk tidak valid"}
		}
		// Di alamat cabang hanya barang toko itu yang dibayar. Barang toko
		// lain di keranjang dibiarkan (dibayar di alamat tokonya sendiri);
		// buy-now untuk barang toko lain ditolak.
		if !s.diToko(ln.Product.Location) {
			if ln.CartID == "" {
				tx.Rollback()
				return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Produk " + ln.Product.NameID + " tidak dijual di toko ini"}
			}
			continue
		}
		loc := TempatSah(ln.Product.Location)
		// Penjaga terakhir sebelum stok dipotong. Barang bisa saja masuk
		// keranjang sebelum tokonya dimatikan dari storefront; yang menentukan
		// adalah keadaan saat membayar, bukan saat memasukkan.
		if !TempatBolehTayang(s.DB, loc) {
			tx.Rollback()
			return nil, &dto.ApiError{
				StatusCode: fiber.ErrBadRequest,
				Message:    "Produk " + ln.Product.NameID + " sedang tidak dijual online",
			}
		}
		perTempat[loc] = append(perTempat[loc], ln)
	}

	// SATU pembayaran = SATU toko (Tahap 3, keputusan 2 Des 2026: rekening
	// dan payment gateway per cabang). Satu transfer tidak bisa dibagi ke
	// dua rekening, jadi keranjang dua toko dibayar di alamat masing-masing.
	if len(perTempat) > 1 {
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Satu pembayaran hanya untuk satu toko. Selesaikan belanja tiap toko dari halaman tokonya."}
	}
	if len(perTempat) == 0 {
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Tidak ada barang dari toko ini di keranjang"}
	}

	// Pilihan pengiriman per tempat, dari request.
	pilihan := map[string]dto.CheckoutGroupRequest{}
	for _, g := range req.Groups {
		loc := TempatSah(g.Location)
		if _, dobel := pilihan[loc]; dobel {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Pengiriman untuk satu toko dikirim dua kali"}
		}
		pilihan[loc] = g
	}
	// Tiap toko di keranjang WAJIB punya pilihan pengiriman, dan sebaliknya
	// tidak boleh ada pilihan untuk toko yang tidak ada barangnya. Tanpa
	// pemeriksaan kedua, ongkir toko kosong tetap ditagihkan.
	for loc := range perTempat {
		if _, ada := pilihan[loc]; !ada {
			tx.Rollback()
			return nil, &dto.ApiError{
				StatusCode: fiber.ErrBadRequest,
				Message:    "Pengiriman untuk " + NamaToko(s.DB, loc) + " belum dipilih",
			}
		}
	}
	for loc := range pilihan {
		if len(perTempat[loc]) == 0 {
			tx.Rollback()
			return nil, &dto.ApiError{
				StatusCode: fiber.ErrBadRequest,
				Message:    "Tidak ada barang dari " + NamaToko(s.DB, loc) + " di keranjang",
			}
		}
	}

	checkoutGroupID := uuid.New().String()
	now := time.Now()
	expireAt := now.Add(24 * time.Hour) // 24 jam expire kalau tidak bayar
	ecomStatus := "pending_payment"

	biteshipAreaID := ""
	if addr.BiteshipAreaID != nil {
		biteshipAreaID = *addr.BiteshipAreaID
	}
	addrSnapshotBytes, _ := json.Marshal(map[string]interface{}{
		"label":            addr.Label,
		"recipient_name":   addr.RecipientName,
		"recipient_phone":  addr.RecipientPhone,
		"province":         addr.Province,
		"city":             addr.City,
		"district":         addr.District,
		"subdistrict":      addr.Subdistrict,
		"zipcode":          addr.Zipcode,
		"biteship_area_id": biteshipAreaID,
		"street_address":   addr.StreetAddress,
		"notes":            addr.Notes,
	})
	addrSnapshot := string(addrSnapshotBytes)

	consumedCartIDs := make([]string, 0, len(lines))
	ringkasan := make([]dto.CheckoutOrderSummary, 0, len(perTempat))
	orderIDs := make([]string, 0, len(perTempat))
	snapItems := make([]midtrans.ItemDetail, 0, len(lines)+len(perTempat)+1)
	grandTotal, totalSubtotal, totalOngkir, totalPotongan := 0.0, 0.0, 0.0, 0.0

	// Urutan tetap (rumah dulu, lalu toko) — iterasi map di Go acak, dan
	// pesanan yang nomor urutnya berubah-ubah tiap checkout menyulitkan
	// pencocokan dengan apa yang customer lihat di layar.
	for _, loc := range []string{TempatRumah, TempatToko} {
		grupLines := perTempat[loc]
		if len(grupLines) == 0 {
			continue
		}
		g := pilihan[loc]
		ambil := g.Fulfillment == FulfillmentPickup
		if ambil {
			// Ongkir dari client diabaikan untuk pickup. Tidak ada kurir,
			// jadi tidak ada yang boleh ditagihkan.
			g.ShippingCost = 0
		}
		orderID := uuid.New().String()

		subtotal := 0.0
		orderItems := make([]entity.OrderItem, 0, len(grupLines))
		for _, ln := range grupLines {
			p := ln.Product
			if !BolehDijualOnline(p) {
				tx.Rollback()
				return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: fmt.Sprintf("Produk %s tidak tersedia", p.NameID)}
			}
			if ln.Quantity > p.Stock {
				tx.Rollback()
				return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: fmt.Sprintf("Stok %s tidak cukup (tersisa %d)", p.NameID, p.Stock)}
			}
			// Harga grosir mode PAKET — lihat computeEcomLinePrice.
			lp := computeEcomLinePrice(tx, p, ln.Quantity)
			price := lp.UnitPrice
			regular := ecomBasePrice(p)
			subtotal += lp.LineTotal

			orderItems = append(orderItems, entity.OrderItem{
				ID:        uuid.New().String(),
				OrderID:   orderID,
				ProductID: p.ID,
				Name:      p.NameID,
				Quantity:  ln.Quantity,
				UnitType:  "individual",
				UnitPrice: price,
				// RegularPrice = harga sebelum grosir, supaya "hemat berapa"
				// bisa dihitung di laporan tanpa menebak harga saat itu.
				RegularPrice:  &regular,
				PurchasePrice: p.PurchasePrice,
				PriceSource:   lp.PriceSource,
				TierID:        lp.TierID,
				PaketCount:    lp.PaketCount,
				ExtraCount:    lp.ExtraCount,
			})

			// Guard di WHERE wajib: dua customer bisa checkout barang yang
			// sama bersamaan, dan `ln.Quantity > p.Stock` di atas sudah basi
			// begitu dibaca. `stock >= ?` membuat decrement gagal
			// (RowsAffected 0) alih-alih membuat stok minus.
			res := tx.Model(&entity.Product{}).Where("id = ? AND stock >= ?", p.ID, ln.Quantity).
				Update("stock", gorm.Expr("stock - ?", ln.Quantity))
			if res.Error != nil {
				tx.Rollback()
				return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to reserve stock"}
			}
			if res.RowsAffected == 0 {
				tx.Rollback()
				return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: fmt.Sprintf("Stok %s baru saja habis — silakan kurangi jumlahnya", p.NameID)}
			}
			// Pergerakan stok dicatat di TEMPAT produknya, bukan selalu
			// "home": sejak storefront melayani dua toko, mencatatnya di rak
			// yang salah membuat audit stok Bekasi bolong.
			if err := tx.Create(&entity.StockMovement{
				ID:        uuid.New().String(),
				ProductID: p.ID,
				Type:      "out",
				Quantity:  ln.Quantity,
				UnitType:  "individual",
				Location:  loc,
				UnitPrice: price,
				Reason:    "sale",
				Note:      fmt.Sprintf("Penjualan online (Order #%s)", orderID[:8]),
				CreatedBy: userID,
			}).Error; err != nil {
				tx.Rollback()
				return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to record stock movement"}
			}
			if ln.CartID != "" {
				consumedCartIDs = append(consumedCartIDs, ln.CartID)
			}
		}

		// Minimal belanja per toko. Tiap paket punya ongkos nyata sendiri,
		// jadi Rp 30rb dari dua toko bukan sama dengan Rp 60rb dari satu.
		// Diperiksa di sini, bukan cuma di FE: penjagaan yang hanya ada di
		// layar bisa dilewati siapa pun yang memanggil API langsung.
		if minOrder := s.minimalBelanja(loc); minOrder > 0 && subtotal < minOrder {
			tx.Rollback()
			return nil, &dto.ApiError{
				StatusCode: fiber.ErrBadRequest,
				Message: fmt.Sprintf("Minimal belanja di %s Rp %s", NamaToko(s.DB, loc),
					formatRupiahVoucher(minOrder)),
			}
		}

		// Voucher TOKO INI. Potongannya tidak pernah menyentuh toko lain.
		voucherDiscount := 0.0
		var voucherCodePtr *string
		if g.VoucherCode != "" {
			vd, v, verr := s.Voucher.ApplyOnCheckout(tx, g.VoucherCode, subtotal, loc)
			if verr != nil {
				tx.Rollback()
				return nil, verr
			}
			voucherDiscount = vd
			if v != nil {
				c := v.Code
				voucherCodePtr = &c
			}
		}

		total := subtotal - voucherDiscount + g.ShippingCost
		if total < 0 {
			total = 0
		}

		courierName := g.ShippingCourierName
		if courierName == "" {
			courierName = g.ShippingCourier
		}
		serviceName := g.ShippingServiceName
		if serviceName == "" {
			serviceName = g.ShippingService
		}
		courier, service, etd := g.ShippingCourier, g.ShippingService, g.ShippingETD
		grupID := checkoutGroupID
		ecomUserIDPtr := &userID
		ecomStatusPtr := &ecomStatus

		// order_source: 'home' untuk toko rumah, 'ecom' untuk Bekasi online.
		// Dua sumbu yang berbeda — lihat tempat.go.
		orderSource := "home"
		if loc == TempatToko {
			orderSource = "ecom"
		}

		// Pickup: tanpa alamat, kurir, layanan, maupun estimasi. Nama kurir
		// diisi "Ambil di toko" supaya daftar pesanan, email, dan ekspor yang
		// menampilkan kurir otomatis terbaca benar.
		var (
			snapPtr                                    *string
			courierPtr, servicePtr, etdPtr, svcNamePtr *string
			courierNamePtr                             *string
		)
		if ambil {
			label := LabelAmbilDiToko
			courierNamePtr = &label
		} else {
			snapPtr = &addrSnapshot
			courierPtr, servicePtr, etdPtr = &courier, &service, &etd
			courierNamePtr, svcNamePtr = &courierName, &serviceName
		}
		fulfillment := FulfillmentDelivery
		if ambil {
			fulfillment = FulfillmentPickup
		}

		order := entity.Order{
			ID:                      orderID,
			Items:                   orderItems,
			Subtotal:                subtotal,
			PPNRate:                 0,
			PPN:                     0,
			Total:                   total,
			Payment:                 "pending",
			Status:                  "pending",
			Customer:                userName,
			CustomerPhone:           userPhone,
			CreatedBy:               userID,
			OrderSource:             orderSource,
			CheckoutGroupID:         &grupID,
			EcomUserID:              ecomUserIDPtr,
			ShippingAddressSnapshot: snapPtr,
			ShippingCourier:         courierPtr,
			ShippingCourierName:     courierNamePtr,
			ShippingService:         servicePtr,
			ShippingServiceName:     svcNamePtr,
			ShippingCost:            g.ShippingCost,
			ShippingETD:             etdPtr,
			Fulfillment:             fulfillment,
			EcomStatus:              ecomStatusPtr,
			PaymentExpiredAt:        &expireAt,
			VoucherCode:             voucherCodePtr,
			VoucherDiscount:         voucherDiscount,
		}
		if err := tx.Create(&order).Error; err != nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to create order"}
		}

		// Baris untuk layar Midtrans. Dikirim sebagai total-per-baris dengan
		// quantity 1, BUKAN harga satuan x qty: `unit_price` kita adalah
		// lineTotal/qty yang bisa pecahan (mis. Rp 49.666,67 untuk paket
		// grosir), sedangkan Midtrans menolak rupiah pecahan dan menolak
		// kalau jumlah item_details tidak sama persis dengan gross_amount.
		for _, it := range orderItems {
			snapItems = append(snapItems, midtrans.ItemDetail{
				ID:       potongTeks(it.ProductID, 50),
				Name:     potongTeks(it.Name+" x"+strconv.Itoa(it.Quantity), 50),
				Price:    math.Round(it.UnitPrice * float64(it.Quantity)),
				Quantity: 1,
			})
		}
		if g.ShippingCost > 0 {
			snapItems = append(snapItems, midtrans.ItemDetail{
				ID:       "shipping",
				Name:     potongTeks(fmt.Sprintf("Ongkir %s %s", courierName, serviceName), 50),
				Price:    math.Round(g.ShippingCost),
				Quantity: 1,
			})
		}

		voucherCodeStr := ""
		if voucherCodePtr != nil {
			voucherCodeStr = *voucherCodePtr
		}
		ringkasan = append(ringkasan, dto.CheckoutOrderSummary{
			OrderID:         orderID,
			Location:        loc,
			StoreName:       NamaToko(s.DB, loc),
			Subtotal:        subtotal,
			ShippingCost:    g.ShippingCost,
			VoucherCode:     voucherCodeStr,
			VoucherDiscount: voucherDiscount,
			Total:           total,
		})
		orderIDs = append(orderIDs, orderID)
		grandTotal += total
		totalSubtotal += subtotal
		totalOngkir += g.ShippingCost
		totalPotongan += voucherDiscount
	}

	if len(orderIDs) == 0 {
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Tidak ada item yang dipilih"}
	}

	// ── Pembayaran: SEKALI untuk seluruh grup ────────────────────────────
	//
	// Saklar PG dibaca dari baris RUMAH, yang berperan sebagai saklar
	// pembayaran storefront. Alasannya rekening penampungnya satu dan milik
	// rumah (keputusan 30 Okt 2026) — jadi mode pembayaran memang keputusan
	// satu tingkat di atas toko, bukan per toko.
	//
	// Best-effort: kalau baris pengaturannya tidak terbaca, anggap PG aktif
	// (perilaku lama) supaya checkout tidak mati gara-gara tabel pengaturan.
	// Sejak Tahap 3 (satu checkout = satu toko) saklarnya milik TOKO yang
	// menjual, bukan selalu rumah: tiap cabang punya rekening/gateway-nya.
	tokoBayar := TempatRumah
	for loc := range perTempat {
		tokoBayar = loc
	}
	pgEnabled := true
	var ecomSt entity.EcomSettings
	if err := s.DB.Where("location = ?", tokoBayar).First(&ecomSt).Error; err == nil {
		pgEnabled = ecomSt.PaymentPgEnabled
	}

	paymentMode := "pg"
	paymentURL := ""
	paymentRef := ""
	// Kanal tidak diketahui saat pesanan dibuat: Snap punya layar pemilih
	// kanalnya sendiri. Yang mengisinya nanti webhook, dari `payment_type`.
	channelSaved := ""
	categorySaved := ""

	if !pgEnabled {
		// Transfer manual: jangan panggil gateway sama sekali. Memanggilnya
		// tetap gagal dan jatuh ke manual juga, tapi membuang detik-detik
		// timeout di depan customer dan mengotori log dengan error yang
		// bukan error.
		paymentMode = "manual"
		s.Log.Info().Str("checkout_group", checkoutGroupID).Msg("Gateway dimatikan di pengaturan — checkout mode transfer manual")
	} else {
		// Satu baris penyesuaian supaya jumlah item_details sama PERSIS
		// dengan gross_amount. Potongan voucher belum terwakili di baris
		// mana pun, dan pembulatan per baris bisa menyisakan selisih
		// beberapa rupiah. Midtrans menolak seluruh transaksi kalau
		// jumlahnya tidak klop, jadi selisihnya dinyatakan, bukan dibiarkan.
		jumlahBaris := 0.0
		for _, it := range snapItems {
			jumlahBaris += it.Price * float64(it.Quantity)
		}
		if selisih := math.Round(grandTotal) - jumlahBaris; selisih != 0 {
			nama := "Penyesuaian"
			if totalPotongan > 0 {
				nama = "Potongan voucher"
			}
			snapItems = append(snapItems, midtrans.ItemDetail{
				ID: "adjustment", Name: nama, Price: selisih, Quantity: 1,
			})
		}

		snapReq := midtrans.SnapRequest{
			TransactionDetails: midtrans.TransactionDetails{
				// order_id = id GRUP, bukan id pesanan: satu pembayaran
				// menutup semua pesanan di dalamnya. Webhook mencarinya
				// lewat checkout_group_id, dengan jalur lama (id pesanan)
				// tetap dikenali untuk pesanan sebelum 30 Okt 2026.
				OrderID:     checkoutGroupID,
				GrossAmount: math.Round(grandTotal),
			},
			ItemDetails: snapItems,
			CustomerDetails: &midtrans.CustomerDetail{
				FirstName: potongTeks(addr.RecipientName, 50),
				Email:     userEmail,
				Phone:     potongTeks(addr.RecipientPhone, 20),
			},
			Expiry: &midtrans.SnapExpiry{
				StartTime: time.Now().Format("2006-01-02 15:04:05 -0700"),
				Unit:      "hour",
				// Sama dengan ecomUnpaidTTL. Kalau dua angka ini berbeda,
				// salah satu akan menghanguskan pesanan lebih dulu dan yang
				// lain tidak pernah terpakai.
				Duration: 24,
			},
		}
		snapResp, snapErr := s.Midtrans.CreateSnapToken(snapReq)
		if snapErr != nil {
			s.Log.Warn().Err(snapErr).Str("checkout_group", checkoutGroupID).Msg("Midtrans Snap gagal, jatuh ke transfer manual")
		}
		if s.Midtrans.IsConfigured() && snapResp != nil && snapResp.RedirectURL != "" {
			paymentURL = snapResp.RedirectURL
			paymentRef = snapResp.Token
		} else {
			paymentMode = "manual"
		}
	}

	// Snapshot PG ke SEMUA pesanan dalam grup — tiap pesanan harus bisa
	// menampilkan tautan bayar yang sama.
	pgUpdate := map[string]interface{}{
		"payment_channel":          channelSaved,
		"payment_channel_category": categorySaved,
	}
	if paymentURL != "" {
		pgUpdate["payment_url"] = paymentURL
	}
	if paymentRef != "" {
		pgUpdate["payment_reference"] = paymentRef
	}
	if err := tx.Model(&entity.Order{}).Where("checkout_group_id = ?", checkoutGroupID).Updates(pgUpdate).Error; err != nil {
		s.Log.Warn().Err(err).Msg("Failed to save PG snapshot")
	}

	// Hapus HANYA item keranjang yang ikut di-checkout — sisanya tetap
	// tersimpan untuk checkout berikutnya. Buy-now tidak menyentuh keranjang.
	if len(consumedCartIDs) > 0 {
		if err := tx.Where("user_id = ? AND id IN ?", userID, consumedCartIDs).Delete(&entity.EcomCartItem{}).Error; err != nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to clear cart"}
		}
	}

	if err := tx.Commit().Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to commit"}
	}

	return &dto.CheckoutCreateResponse{
		CheckoutGroupID: checkoutGroupID,
		Orders:          ringkasan,
		OrderID:         orderIDs[0],
		GrandTotal:      grandTotal,
		Total:           grandTotal,
		Subtotal:        totalSubtotal,
		ShippingCost:    totalOngkir,
		VoucherDiscount: totalPotongan,
		PaymentURL:      paymentURL,
		PaymentChannel:  channelSaved,
		PaymentMode:     paymentMode,
		EcomStatus:      ecomStatus,
	}, nil
}

// minimalBelanja — ambang belanja satu toko. 0 = tidak ada batas.
func (s *EcomCheckoutService) minimalBelanja(location string) float64 {
	var st entity.EcomSettings
	if err := s.DB.Select("min_order_amount").Where("location = ?", TempatSah(location)).First(&st).Error; err != nil {
		return 0
	}
	return st.MinOrderAmount
}

// perubahanPembayaran — hasil pembacaan satu notifikasi, sebelum ditulis.
type perubahanPembayaran struct {
	StatusBaru     string // "paid" atau "cancelled"
	TandaiLunas    bool
	KembalikanStok bool
	Referensi      string // id transaksi di gateway
	Kanal          string // payment_type Midtrans (qris, bank_transfer, gopay, ...)
	AsalStatus     string // status mentah, untuk log
}

// terapkanStatusPembayaran — satu-satunya tempat status pembayaran ditulis
// ke pesanan.
//
// Dipisah dari pembacaan notifikasi dengan sengaja: jalur pembatalan di
// repo ini sudah pernah menyimpang gara-gara logikanya disalin (lihat
// catatan restoreStockForCancelled di CLAUDE.md). Jadi kalau nanti ada
// sumber status kedua (mis. tombol sinkronisasi admin), ia memanggil fungsi
// ini, bukan menyalin isinya.
//
// `ref` bisa berarti dua hal:
//   - id GRUP checkout (sejak 30 Okt 2026): satu pembayaran, bisa lebih
//     dari satu pesanan
//   - id pesanan (pesanan lama, sebelum checkout lintas toko)
//
// Dicoba grup dulu; kalau kosong, jatuh ke id pesanan.
func (s *EcomCheckoutService) terapkanStatusPembayaran(ref string, p perubahanPembayaran) *dto.ApiError {
	if ref == "" {
		return &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Missing order_id"}
	}

	var orders []entity.Order
	if err := s.DB.Where("checkout_group_id = ? AND deleted_at IS NULL", ref).Find(&orders).Error; err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to load orders"}
	}
	if len(orders) == 0 {
		var one entity.Order
		if err := s.DB.Where("id = ? AND deleted_at IS NULL", ref).First(&one).Error; err != nil {
			return &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order not found"}
		}
		orders = []entity.Order{one}
	}

	// Dulu di sini `order.OrderSource != "ecom"` — yang menolak SEMUA pesanan
	// storefront sejak 21 Okt 2026, karena sejak itu pesanan toko rumah
	// bersumber 'home'. Tidak pernah ketahuan hanya karena gateway sedang
	// dimatikan; begitu dinyalakan lagi, setiap pembayaran akan ditolak dan
	// pesanan yang sudah dibayar tetap menggantung "belum bayar".
	for i := range orders {
		if orders[i].OrderSource != "ecom" && orders[i].OrderSource != "home" {
			return &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Not an ecom order"}
		}
	}

	tx := s.DB.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	diproses := make([]string, 0, len(orders))
	for i := range orders {
		order := orders[i]
		orderID := order.ID

		// Idempotency PER PESANAN — webhook bisa datang dua kali, dan dalam
		// satu grup bisa saja satu pesanan sudah ter-update duluan.
		currentEcom := ""
		if order.EcomStatus != nil {
			currentEcom = *order.EcomStatus
		}
		if currentEcom == p.StatusBaru {
			s.Log.Info().Str("order_id", orderID).Str("status", p.StatusBaru).Msg("Webhook pembayaran: duplikat, dilewati")
			continue
		}

		updates := map[string]interface{}{"ecom_status": p.StatusBaru}
		if p.Referensi != "" {
			updates["payment_reference"] = p.Referensi
		}
		// Kanal baru diketahui setelah customer memilihnya di layar Snap,
		// jadi pesanannya kosong sampai notifikasi pertama datang.
		if p.Kanal != "" {
			updates["payment_channel"] = p.Kanal
		}
		if p.TandaiLunas {
			now := time.Now()
			updates["payment_paid_at"] = now
			updates["status"] = "completed" // POS side status
		}
		if err := tx.Model(&entity.Order{}).Where("id = ?", orderID).Updates(updates).Error; err != nil {
			tx.Rollback()
			return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to update order"}
		}

		if p.KembalikanStok {
			var items []entity.OrderItem
			tx.Where("order_id = ?", orderID).Find(&items)
			// Tempat pergerakan diambil dari pesanannya, bukan selalu "home".
			// Mencatat pengembalian stok Bekasi di rak rumah membuat dua
			// audit stok salah sekaligus.
			loc := TempatDariOrderSource(order.OrderSource)
			for _, it := range items {
				if it.ProductID == "" {
					continue
				}
				tx.Model(&entity.Product{}).Where("id = ?", it.ProductID).
					Update("stock", gorm.Expr("stock + ?", it.Quantity))
				tx.Create(&entity.StockMovement{
					ID:        uuid.New().String(),
					ProductID: it.ProductID,
					Type:      "in",
					Quantity:  it.Quantity,
					UnitType:  "individual",
					Location:  loc,
					UnitPrice: it.UnitPrice,
					Reason:    "cancel",
					Note:      fmt.Sprintf("Pembayaran online gagal/kedaluwarsa (Order #%s)", orderID[:8]),
					CreatedBy: order.CreatedBy,
				})
			}
		}
		diproses = append(diproses, orderID)
	}

	if len(diproses) == 0 {
		tx.Rollback()
		return nil // semuanya sudah di status itu — tidak ada yang perlu diubah
	}

	if err := tx.Commit().Error; err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to commit"}
	}

	s.Log.Info().
		Strs("order_ids", diproses).
		Str("new_status", p.StatusBaru).
		Str("gateway_status", p.AsalStatus).
		Str("channel", p.Kanal).
		Msg("Status pembayaran diterapkan")

	// Email konfirmasi per pesanan — best-effort di goroutine, tidak block
	// response webhook (Midtrans menganggap gagal kalau lambat dan mengirim
	// ulang). Satu email per pesanan karena tiap pesanan punya kurir dan
	// resinya sendiri.
	if p.TandaiLunas {
		for _, id := range diproses {
			go s.sendOrderPaidEmail(id)
		}
		// Kasir cabang perlu tahu ada paket yang harus dikemas: pesanan
		// Midtrans lunas sendiri tanpa ada orang toko yang menekan apa pun.
		for _, o := range orders {
			for _, id := range diproses {
				if o.ID == id {
					go KabariKaryawanPesananOnline(s.Push, s.DB, o.ID, "Pesanan online lunas",
						fmt.Sprintf("#%s · %s sudah dibayar. Siap dikemas.", potongID(o.ID), ringkasNominal(o.Total)))
				}
			}
		}
		// Sprint 2 #10 (loyalty ecom) di-HOLD atas permintaan Bu Santi
		// 30 Jul 2026 — flow member phone matching perlu review dulu.
	}

	return nil
}

// HandleMidtransNotification — webhook Midtrans setiap kali status
// pembayaran berubah.
//
// Verifikasi memakai signature_key = SHA512(order_id + status_code +
// gross_amount + server_key). Berbeda dengan Biteship yang cuma punya token
// tetap, tanda tangan ini terikat ke isi pesan, jadi notifikasi palsu tidak
// bisa dibuat tanpa server key.
func (s *EcomCheckoutService) HandleMidtransNotification(n midtrans.Notification) *dto.ApiError {
	// Tanpa server key, VerifySignature melewatkan apa pun (mode stub untuk
	// pengembangan). Di server yang key-nya lupa diisi, itu berarti siapa
	// pun bisa menandai pesanan lunas. Jadi notifikasi hanya diterima kalau
	// gateway-nya memang terpasang.
	if !s.Midtrans.IsConfigured() {
		return &dto.ApiError{StatusCode: fiber.ErrServiceUnavailable, Message: "Gateway pembayaran belum dikonfigurasi"}
	}
	if !s.Midtrans.VerifySignature(n.OrderID, n.StatusCode, n.GrossAmount, n.SignatureKey) {
		s.Log.Warn().Str("order_id", n.OrderID).Msg("Webhook Midtrans: signature tidak cocok")
		return &dto.ApiError{StatusCode: fiber.ErrUnauthorized, Message: "Invalid signature"}
	}

	p := perubahanPembayaran{
		Referensi:  n.TransactionID,
		Kanal:      n.PaymentType,
		AsalStatus: n.TransactionStatus,
	}
	switch {
	case midtrans.Lunas(n.TransactionStatus, n.FraudStatus):
		p.StatusBaru = "paid"
		p.TandaiLunas = true
	case midtrans.Batal(n.TransactionStatus):
		p.StatusBaru = "cancelled"
		p.KembalikanStok = true
	default:
		// `pending` (VA terbit, belum dibayar) dan `capture` dengan
		// fraud_status `challenge` sengaja tidak mengubah apa pun: yang
		// pertama memang keadaan awal, yang kedua masih bisa dibatalkan
		// Midtrans setelah ditinjau.
		s.Log.Info().Str("order_id", n.OrderID).Str("status", n.TransactionStatus).
			Str("fraud", n.FraudStatus).Msg("Webhook Midtrans: status belum final, diabaikan")
		return nil
	}

	return s.terapkanStatusPembayaran(RefPembayaranAsli(n.OrderID), p)
}

// sendOrderPaidEmail — dipanggil setelah order transition ke paid.
// Fetch order + user + items, render HTML sederhana, kirim via Brevo.
// Kalau Brevo tidak configured → Email.Send stub log ke stdout, tetap OK.
func (s *EcomCheckoutService) sendOrderPaidEmail(orderID string) {
	var order entity.Order
	if err := s.DB.Preload("Items").Where("id = ?", orderID).First(&order).Error; err != nil {
		s.Log.Warn().Err(err).Str("order_id", orderID).Msg("email: order fetch failed")
		return
	}
	if order.EcomUserID == nil || *order.EcomUserID == "" {
		return
	}
	var user entity.User
	if err := s.DB.Where("id = ?", *order.EcomUserID).First(&user).Error; err != nil {
		return
	}
	if user.Email == "" {
		return
	}

	// Recipient info dari shipping snapshot.
	recipientName := user.FullName
	if order.ShippingAddressSnapshot != nil {
		var snap map[string]interface{}
		if err := json.Unmarshal([]byte(*order.ShippingAddressSnapshot), &snap); err == nil {
			if n, ok := snap["recipient_name"].(string); ok && n != "" {
				recipientName = n
			}
		}
	}

	shortID := orderID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}

	// Build items row HTML.
	itemsHTML := ""
	for _, it := range order.Items {
		itemsHTML += fmt.Sprintf(
			`<tr><td style="padding:6px 0">%s <span style="color:#999">×%d</span></td><td align="right" style="padding:6px 0">Rp %s</td></tr>`,
			it.Name, it.Quantity, formatRpForEmail(it.UnitPrice*float64(it.Quantity)))
	}
	trackingURL := s.AppURL
	if trackingURL == "" {
		trackingURL = "https://tbksanti.id"
	}
	trackingURL += "/shop/pesanan/" + orderID

	subject := "Pembayaran diterima — Order #" + shortID + " TBK Santi"
	html := fmt.Sprintf(`<div style="font-family:Arial,sans-serif;max-width:520px;margin:0 auto;padding:24px">
<h2 style="color:#C4302B;margin:0 0 8px">Pembayaran Diterima</h2>
<p>Hai %s, terima kasih!</p>
<p>Pembayaran untuk order <b>#%s</b> sudah kami terima. Pesananmu segera diproses.</p>
<table style="width:100%%;border-collapse:collapse;font-size:14px;margin:12px 0">
%s
<tr><td colspan="2" style="border-top:1px solid #eee;padding-top:8px"></td></tr>
<tr><td>Subtotal</td><td align="right">Rp %s</td></tr>
<tr><td>Ongkir</td><td align="right">Rp %s</td></tr>
<tr style="font-weight:900;color:#C4302B"><td>Total</td><td align="right">Rp %s</td></tr>
</table>
<a href="%s" style="display:inline-block;padding:10px 20px;background:#C4302B;color:#fff;border-radius:8px;text-decoration:none;font-weight:bold;margin-top:8px">Lihat Detail Pesanan</a>
<p style="color:#999;font-size:12px;margin-top:24px">Toko Bahan Kue Santi · tbksanti.id</p>
</div>`,
		recipientName, shortID, itemsHTML,
		formatRpForEmail(order.Subtotal), formatRpForEmail(order.ShippingCost), formatRpForEmail(order.Total),
		trackingURL)

	text := fmt.Sprintf("Order #%s: pembayaran diterima. Total Rp %s. Lihat detail: %s",
		shortID, formatRpForEmail(order.Total), trackingURL)

	if err := s.Email.Send(user.Email, recipientName, subject, html, text); err != nil {
		s.Log.Warn().Err(err).Str("order_id", orderID).Str("email", user.Email).Msg("order paid email send failed")
	}
}

// formatRpForEmail — simple integer format dengan dot separator.
// Tidak pakai locale-aware library supaya dependency ringan.
func formatRpForEmail(n float64) string {
	i := int64(n)
	s := fmt.Sprintf("%d", i)
	// Insert dot tiap 3 digit dari kanan.
	if len(s) <= 3 {
		return s
	}
	out := ""
	for j, c := range []rune(s) {
		if j > 0 && (len(s)-j)%3 == 0 {
			out += "."
		}
		out += string(c)
	}
	return out
}

// UntukToko — salinan per permintaan yang hanya melayani satu toko.
// ongkirDariServer — ongkir setiap blok kirim diganti tarif yang dihitung
// ulang di server untuk kurir + layanan yang dipilih. Dulu `shipping_cost`
// dari browser dipakai apa adanya (cuma dicek >= 0), jadi customer bisa
// membayar ongkir Rp 0 dan Bu Santi yang menanggung kurirnya (temuan
// peninjau 5 Des 2026). Dihitung SEBELUM transaksi DB dibuka: memanggil
// Biteship sambil memegang kunci baris stok menahan kasir lain.
//
// Tarif yang berubah sedikit sejak halaman dibuka diterima (yang ditagih
// tarif terbaru); kurir yang hilang dari daftar ditolak dengan jelas.
func (s *EcomCheckoutService) ongkirDariServer(userID string, req *dto.CheckoutCreateRequest) *dto.ApiError {
	if s.Shipping == nil {
		return nil
	}
	res, fail := s.Shipping.UntukToko(s.Toko).GetRates(userID, dto.ShippingRateRequest{
		AddressID: req.AddressID, SelectedItemIDs: req.SelectedItemIDs, BuyNowItems: req.BuyNowItems,
	})
	if fail != nil {
		return fail
	}
	for i, g := range req.Groups {
		if g.Fulfillment == FulfillmentPickup {
			continue
		}
		loc := TempatSah(g.Location)
		ketemu := false
		for _, grup := range res.Groups {
			if grup.Location != loc {
				continue
			}
			for _, r := range grup.Rates {
				if strings.EqualFold(r.Courier, g.ShippingCourier) && strings.EqualFold(r.Service, g.ShippingService) {
					req.Groups[i].ShippingCost = r.Cost
					ketemu = true
					break
				}
			}
		}
		if !ketemu {
			return &dto.ApiError{StatusCode: fiber.ErrBadRequest,
				Message: "Ongkir " + NamaToko(s.DB, loc) + " berubah atau kurirnya tidak tersedia lagi. Muat ulang halaman lalu pilih kurir lagi."}
		}
	}
	return nil
}

func (s *EcomCheckoutService) UntukToko(toko string) *EcomCheckoutService {
	c := *s
	c.Toko = toko
	return &c
}

// diToko — barang ini boleh dilayani permintaan ini?
func (s *EcomCheckoutService) diToko(location string) bool {
	return s.Toko == "" || TempatSah(location) == s.Toko
}
