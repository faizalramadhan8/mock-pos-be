package usecase

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/domain/enum"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/biteship"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/config"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/email"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// extractSnapshotField — decode 1 key dari JSON snapshot address. Kalau parse
// fail atau key tidak ada, return empty string (safe untuk display).
func extractSnapshotField(raw, key string) string {
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

// EcomAdminOrdersService — admin panel untuk kelola pesanan ecom.
// Bu Santi 27 Jul 2026 — Sprint 1 blocker: tanpa panel ini, order masuk
// tidak bisa di-fulfill (no view list, no mark shipped, no input resi).
type EcomAdminOrdersService struct {
	DB       *gorm.DB
	Log      *zerolog.Logger
	Biteship *biteship.Client
	Email    *email.Client
	Push     *PushService
	Cfg      *config.Config
	// Activity — jejak siapa mengubah status pesanan (panel maupun kasir).
	Activity *EcomAdminActivityService
	// Cabang — kalau terisi, hanya pesanan cabang ini yang terlihat dan bisa
	// diubah. Diisi lewat DiCabang untuk tab Pesanan Online di kasir; panel
	// /shop/admin memakai service tanpa cabang (semua pesanan online).
	Cabang string
}

// DiCabang — salinan service yang hanya melihat pesanan satu cabang.
// Id kosong = gagal tertutup: tidak ada pesanan yang terlihat, bukan semua.
func (s *EcomAdminOrdersService) DiCabang(branchID string) *EcomAdminOrdersService {
	c := *s
	c.Cabang = branchID
	if branchID == "" {
		c.Cabang = "-"
	}
	return &c
}

// cakupan — tambahkan penyaring cabang ke query pesanan kalau service ini
// dibatasi satu cabang.
func (s *EcomAdminOrdersService) cakupan(q *gorm.DB) *gorm.DB {
	if s.Cabang == "" {
		return q
	}
	return q.Where("orders.branch_id = ?", s.Cabang)
}

// catat — jejak aktivitas, best-effort (Record sendiri tidak pernah gagal
// keras). Dipanggil untuk setiap perubahan status supaya pesanan yang
// dikonfirmasi kasir bisa ditelusuri dari Aktivitas panel toko online.
func (s *EcomAdminOrdersService) catat(userID, aksi, orderID, keterangan string, meta interface{}) {
	if s.Activity == nil || userID == "" {
		return
	}
	s.Activity.Record(userID, aksi, "order:"+orderID, keterangan, meta)
}

func NewEcomAdminOrdersService(ctx context.Context, db *gorm.DB) *EcomAdminOrdersService {
	logger := ctx.Value(enum.LoggerCtxKey).(*zerolog.Logger)
	cfg := ctx.Value(enum.ConfigCtxKey).(*config.Config)
	return &EcomAdminOrdersService{
		DB:       db,
		Log:      logger,
		Biteship: NewBiteshipClient(cfg),
		Email:    email.NewClient(cfg.BrevoAPIKey, cfg.BrevoSenderEmail, cfg.BrevoSenderName),
		Push:     NewPushService(ctx, db),
		Cfg:      cfg,
		Activity: NewEcomAdminActivityService(ctx, db),
	}
}

// shippingClient — klien Biteship dengan titik asal dari ecom_settings.
// Lihat biteshipWithStoreOrigin di ecom_shipping_usecase.go.
func (s *EcomAdminOrdersService) shippingClient(location string) *biteship.Client {
	return biteshipWithStoreOrigin(s.DB, s.Biteship, location)
}

// SendOrderStatusEmail — kirim email notif ke customer setiap kali order
// status berubah ke milestone penting: shipped, delivered, completed.
// Best-effort (goroutine, no block webhook). Reuse Brevo — kalau not
// configured, log stub ke stdout.
//
// Dipanggil dari HandleBiteshipWebhook + UpdateStatus + customer
// ConfirmReceived (nanti perlu di-wire di ecom_orders_usecase.go).
func (s *EcomAdminOrdersService) SendOrderStatusEmail(orderID, newStatus string) {
	if s.Email == nil {
		return
	}
	var order entity.Order
	if err := s.DB.Preload("Items").Where("id = ?", orderID).First(&order).Error; err != nil {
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

	// Recipient dari address snapshot.
	recipientName := user.FullName
	if order.ShippingAddressSnapshot != nil {
		var snap map[string]interface{}
		if json.Unmarshal([]byte(*order.ShippingAddressSnapshot), &snap) == nil {
			if v, ok := snap["recipient_name"].(string); ok && v != "" {
				recipientName = v
			}
		}
	}

	shortID := orderID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}

	appURL := s.Cfg.AppURL
	if appURL == "" {
		appURL = "https://tbksanti.id"
	}
	orderURL := strings.TrimRight(appURL, "/") + "/shop/pesanan/" + orderID

	// Copy per status — friendly + actionable.
	//
	// `paid` dikirim DUA sumber yang tidak pernah bertabrakan: pembayaran
	// lewat payment gateway dikabari dari checkout_usecase saat webhook masuk,
	// sedangkan transfer manual dikabari dari sini saat admin menandai lunas.
	// Satu pesanan hanya melewati salah satunya.
	var subject, headline, body, cta, ctaLabel string
	switch newStatus {
	case "paid":
		subject = fmt.Sprintf("Pembayaran diterima — Pesanan #%s", shortID)
		headline = "Pembayaran sudah kami terima"
		lanjut := "Kami kabari lagi begitu paketnya dikirim."
		if IsPickup(&order) {
			// Jangan suruh datang sekarang: barangnya belum disiapkan.
			lanjut = "Kami kabari lagi begitu pesananmu siap diambil di toko. Mohon jangan datang sebelum ada kabar itu."
		}
		body = fmt.Sprintf("Hai %s, transfer untuk pesanan <b>#%s</b> sudah kami cek dan sesuai.<br><br>Pesananmu segera kami siapkan. %s", recipientName, shortID, lanjut)
		cta = orderURL
		ctaLabel = "Lihat Pesanan"

	case "shipped":
		subject = fmt.Sprintf("Pesanan #%s sudah dikirim — TBK Santi", shortID)
		headline = "Pesananmu sudah dikirim"
		awb := ""
		if order.ShippingAWB != nil {
			awb = *order.ShippingAWB
		}
		courier := ""
		if order.ShippingCourierName != nil && *order.ShippingCourierName != "" {
			courier = *order.ShippingCourierName
		} else if order.ShippingCourier != nil {
			courier = *order.ShippingCourier
		}
		body = fmt.Sprintf("Hai %s, pesanan <b>#%s</b> sedang dalam perjalanan.", recipientName, shortID)
		if awb != "" {
			body += fmt.Sprintf("<br><br>Kurir: <b>%s</b><br>No. Resi: <b>%s</b>", courier, awb)
		}
		body += "<br><br>Kamu bisa lacak paketmu di halaman pesanan."
		cta = orderURL
		ctaLabel = "Lacak Paket"

	case "delivered":
		subject = fmt.Sprintf("Paket #%s sudah sampai — TBK Santi", shortID)
		headline = "Paketmu sudah sampai"
		body = fmt.Sprintf("Hai %s, kurir menandai paket <b>#%s</b> sudah tiba di alamatmu.<br><br>Cek dulu barangnya, lalu konfirmasi supaya pesanan bisa ditandai selesai. Kalau tidak dikonfirmasi dalam 7 hari, sistem otomatis menandai selesai.", recipientName, shortID)
		cta = orderURL
		ctaLabel = "Konfirmasi Terima"

	case "ready_pickup":
		subject = fmt.Sprintf("Pesanan #%s siap diambil — TBK Santi", shortID)
		headline = "Pesananmu siap diambil"
		toko := NamaToko(s.DB, TempatDariOrderSource(order.OrderSource))
		alamat, jam := "", ""
		var b entity.Branch
		if s.DB.Where("legacy_location = ?", TempatDariOrderSource(order.OrderSource)).First(&b).Error == nil {
			toko = b.Name
			if b.Address != nil {
				alamat = *b.Address
			}
			if b.OpeningHours != nil {
				jam = *b.OpeningHours
			}
		}
		body = fmt.Sprintf("Hai %s, pesanan <b>#%s</b> sudah kami siapkan dan bisa diambil di <b>%s</b>.", recipientName, shortID, toko)
		if alamat != "" {
			body += "<br><br>Alamat: " + alamat
		}
		if jam != "" {
			body += "<br>Jam buka: " + jam
		}
		body += fmt.Sprintf("<br><br>Sebutkan nomor pesanan <b>#%s</b> kepada kasir saat mengambil.", shortID)
		cta = orderURL
		ctaLabel = "Lihat Pesanan"

	case "completed":
		subject = fmt.Sprintf("Terima kasih — Pesanan #%s selesai", shortID)
		headline = "Pesanan selesai"
		body = fmt.Sprintf("Hai %s, pesanan <b>#%s</b> sudah selesai.<br><br>Kami senang bisa melayanimu. Jangan lupa tulis ulasan supaya customer lain terbantu memilih produk.", recipientName, shortID)
		cta = orderURL
		ctaLabel = "Tulis Ulasan"

	default:
		return // status lain tidak fire email (paid handled di checkout_usecase)
	}

	html := fmt.Sprintf(`<div style="font-family:Arial,sans-serif;max-width:520px;margin:0 auto;padding:24px">
<h2 style="color:#C4302B;margin:0 0 8px">%s</h2>
<p style="color:#333;font-size:14px;line-height:1.6">%s</p>
<div style="margin:24px 0">
<a href="%s" style="display:inline-block;padding:12px 24px;background:#C4302B;color:#fff;border-radius:8px;text-decoration:none;font-weight:bold">%s</a>
</div>
<p style="color:#999;font-size:12px;margin-top:32px">Toko Bahan Kue Santi · tbksanti.id</p>
</div>`, headline, body, cta, ctaLabel)

	text := fmt.Sprintf("%s. %s. Lihat: %s", headline, subject, cta)

	if err := s.Email.Send(user.Email, recipientName, subject, html, text); err != nil {
		s.Log.Warn().Err(err).Str("order_id", orderID).Str("status", newStatus).Str("email", user.Email).Msg("status change email send failed")
	}

	// Sprint 2 #5: fire push notif juga — best-effort, kalau customer belum
	// subscribe atau VAPID belum di-set, silent skip.
	pushBody := headline
	// Body pendek untuk push (biar tidak truncated di notification tray).
	switch newStatus {
	case "shipped":
		pushBody = "Pesanan sudah dikirim, siap lacak paketmu."
	case "delivered":
		pushBody = "Paket sudah sampai. Cek dan konfirmasi ya."
	case "ready_pickup":
		pushBody = "Pesananmu siap diambil di toko."
	case "completed":
		pushBody = "Terima kasih! Jangan lupa tulis ulasan."
	}
	s.Push.SendToUser(*order.EcomUserID, headline, pushBody, orderURL)
}

// AdminList — semua ecom orders, filter by status/search, cursor pagination.
// Return list untuk table view di admin panel Pesanan Online.
// List — `location` kosong = Gabungan (dua toko), "home"/"store" = satu toko.
//
// Catatan: sampai 30 Okt 2026 penyaringnya `order_source = 'ecom'` — satu
// nilai, sementara semua fungsi lain di berkas ini memakai IN ('ecom','home').
// Artinya daftar pesanan admin TIDAK PERNAH menampilkan pesanan toko rumah,
// yaitu satu-satunya pesanan yang storefront buat sejak 21 Okt 2026. Tidak
// ketahuan hanya karena belum ada pesanan sungguhan di database.
func (s *EcomAdminOrdersService) List(status, search, cursor, location string, limit int) (*dto.EcomAdminOrderListResponse, *dto.ApiError) {
	sumber := SumberPesananTempat(location)
	q := s.cakupan(s.DB.Model(&entity.Order{}).
		Where("order_source IN ? AND deleted_at IS NULL", sumber))

	// Sprint 4 Chunk 4 (31 Jul 2026) — search mode auto-cover semua status.
	// Kalau admin sudah kasih search keyword, ignore status filter — dia lagi
	// cari order spesifik, tidak peduli statusnya apa.
	hasSearch := strings.TrimSpace(search) != ""
	if !hasSearch && status != "" && status != "all" {
		q = saringKelompokStatus(q, status)
	}
	if hasSearch {
		term := strings.TrimSpace(search)
		like := "%" + term + "%"
		// Match:
		//   - Order ID full atau prefix (mis. "abc12345" atau "abc")
		//   - Recipient name / phone (dari shipping snapshot JSON)
		//   - AWB / no resi (shipping_awb column)
		//   - Customer email (JOIN users via ecom_user_id)
		q = q.Where(`
			id LIKE ?
			OR JSON_EXTRACT(shipping_address_snapshot, '$.recipient_name') LIKE ?
			OR JSON_EXTRACT(shipping_address_snapshot, '$.recipient_phone') LIKE ?
			OR shipping_awb LIKE ?
			OR ecom_user_id IN (SELECT id FROM users WHERE email LIKE ? OR fullname LIKE ? OR phone LIKE ?)`,
			like, like, like, like, like, like, like)
	}
	if cursor != "" {
		if t, err := time.Parse(time.RFC3339, cursor); err == nil {
			q = q.Where("created_at < ?", t)
		}
	}

	var orders []entity.Order
	if err := q.Preload("Items").Order("created_at DESC").Limit(limit).Find(&orders).Error; err != nil {
		s.Log.Error().Err(err).Msg("admin orders list failed")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to fetch orders"}
	}

	items := make([]dto.EcomAdminOrderListItem, 0, len(orders))
	for _, o := range orders {
		ecomStatus := ""
		if o.EcomStatus != nil {
			ecomStatus = *o.EcomStatus
		}
		recipient := ""
		if o.ShippingAddressSnapshot != nil {
			recipient = extractSnapshotField(*o.ShippingAddressSnapshot, "recipient_name")
		}
		courier := ptrString(o.ShippingCourier)
		// Pesanan ambil di toko tidak punya alamat maupun kode kurir: tanpa
		// ini daftar + ekspor Excel menampilkan penerima dan kurir kosong.
		if IsPickup(&o) {
			courier = LabelAmbilDiToko
			if recipient == "" {
				recipient = o.Customer
			}
		}
		items = append(items, dto.EcomAdminOrderListItem{
			Fulfillment:   o.Fulfillment,
			HasProof:      strings.TrimSpace(o.PaymentProof) != "",
			Customer:      o.Customer,
			ID:            o.ID,
			Total:         o.Total,
			ShippingCost:  o.ShippingCost,
			EcomStatus:    ecomStatus,
			ItemCount:     len(o.Items),
			Recipient:     recipient,
			Courier:       courier,
			AWB:           ptrString(o.ShippingAWB),
			CreatedAt:     o.CreatedAt.Format(time.RFC3339),
			PaymentMethod: o.Payment,
			Location:      TempatDariOrderSource(o.OrderSource),
			StoreName:     NamaToko(s.DB, TempatDariOrderSource(o.OrderSource)),
			CheckoutGroupID: func() string {
				if o.CheckoutGroupID == nil {
					return ""
				}
				return *o.CheckoutGroupID
			}(),
		})
	}

	nextCursor := ""
	if len(orders) == limit && limit > 0 {
		nextCursor = orders[len(orders)-1].CreatedAt.Format(time.RFC3339)
	}

	// Count per status untuk badge di FE tabs.
	var counts []struct {
		EcomStatus string
		Cnt        int
	}
	// Hitungan badge ikut penyaring tempat — angka yang tidak sejalan dengan
	// daftar di bawahnya membuat orang mengira ada pesanan yang hilang.
	s.cakupan(s.DB.Model(&entity.Order{})).
		Select("ecom_status, COUNT(*) as cnt").
		Where("order_source IN ? AND deleted_at IS NULL", sumber).
		Group("ecom_status").Scan(&counts)
	countMap := map[string]int{}
	for _, c := range counts {
		countMap[c.EcomStatus] = c.Cnt
	}
	// Kelompok tab kasir. "perlu_konfirmasi" = menunggu bayar DAN bukti
	// transfer sudah ada; yang belum mengirim bukti tidak perlu tindakan toko.
	var buktiMenunggu int64
	s.cakupan(s.DB.Model(&entity.Order{})).
		Where("order_source IN ? AND deleted_at IS NULL", sumber).
		Where(sqlMenungguKonfirmasi).Count(&buktiMenunggu)
	countMap[KelompokPerluKonfirmasi] = int(buktiMenunggu)
	countMap[KelompokDikemas] = countMap["paid"] + countMap["processing"]
	countMap[KelompokDikirim] = countMap["shipped"] + countMap["delivered"]

	return &dto.EcomAdminOrderListResponse{
		Items:          items,
		NextCursor:     nextCursor,
		CountsByStatus: countMap,
	}, nil
}

// GetDetail — reuse customer detail structure (sudah lengkap), tapi
// tanpa filter user_id (admin lihat semua).
func (s *EcomAdminOrdersService) GetDetail(orderID string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	// Delegate ke customer GetDetail dengan wildcard user (query builder pattern
	// tidak clean — direct fetch di sini lebih explicit).
	var order entity.Order
	if err := s.cakupan(s.DB.Preload("Items").Preload("Member")).
		Where("id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID).
		First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order tidak ditemukan"}
	}
	// Build response mirror customer detail — kalau nanti admin butuh field
	// extra (mis. IP, device fingerprint) tinggal extend di sini.
	detail := buildEcomOrderDetail(&order)
	IsiInfoGrupCheckout(s.DB, &order, detail)
	IsiInfoAmbil(s.DB, &order, detail)
	// Rekening tujuan pesanan ini — yang dicocokkan dengan mutasi sebelum
	// mengonfirmasi. Tanpa ini daftar rekening terkirim sebagai null.
	IsiRekeningTujuan(s.DB, &order, detail)
	// Siapa yang menandai lunas — hanya untuk tampilan admin/kasir, tidak
	// pernah dikirim ke customer (GetDetail customer tidak lewat sini).
	if order.PaymentConfirmedBy != nil && *order.PaymentConfirmedBy != "" {
		var u entity.User
		if err := s.DB.Unscoped().Select("id", "fullname").Where("id = ?", *order.PaymentConfirmedBy).First(&u).Error; err == nil {
			detail.PaymentConfirmedBy = u.FullName
		} else {
			detail.PaymentConfirmedBy = "(akun dihapus)"
		}
	}
	detail.LabelBiteship = s.labelBiteshipAktif() && order.BiteshipOrderID != nil &&
		*order.BiteshipOrderID != "" && order.Fulfillment != "pickup"
	return detail, nil
}

// restoreStockForCancelled — kembalikan stok pesanan yang batal/retur +
// tulis jejaknya di Pergerakan Stok. Dipanggil di dalam transaksi pemanggil.
//
// Dipisah jadi satu fungsi karena pembatalan punya DUA jalur yang sempat
// menyimpang (ditemukan 12 Okt 2026): admin menekan Batal lewat UpdateStatus
// (mengembalikan stok, benar), dan kurir melaporkan returned/disposed/
// cancelled lewat webhook Biteship (TIDAK mengembalikan stok sama sekali).
// Akibat jalur kedua: barang fisik kembali ke Bu Santi, tapi sistem tetap
// menganggapnya terjual — stok kurang, dan `orders.status` tetap 'completed'
// sehingga nilainya ikut terhitung sebagai omzet di Arus Kas, Laba Rugi,
// dan Beranda.
//
// Jangan tulis ulang logika ini di tempat ketiga; panggil fungsi ini.
func restoreStockForCancelled(tx *gorm.DB, orderID, label, actorID string) error {
	var items []entity.OrderItem
	if err := tx.Where("order_id = ?", orderID).Find(&items).Error; err != nil {
		return err
	}
	shortID := orderID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	for _, it := range items {
		if it.ProductID == "" {
			continue // baris tebus poin — stoknya di tabel lain
		}
		if err := tx.Model(&entity.Product{}).Where("id = ?", it.ProductID).
			Update("stock", gorm.Expr("stock + ?", it.Quantity)).Error; err != nil {
			return err
		}
		if err := tx.Create(&entity.StockMovement{
			ID:        uuid.New().String(),
			ProductID: it.ProductID,
			Type:      "in",
			Quantity:  it.Quantity,
			UnitType:  "individual",
			Location:  TempatProduk(tx, it.ProductID),
			UnitPrice: it.UnitPrice,
			Reason:    "cancel",
			Note:      fmt.Sprintf("Pesanan online %s (Order #%s)", label, shortID),
			CreatedBy: actorID,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

// UpdateStatus — admin transition state. Validate transisi allowed supaya
// admin tidak accidentally "mark shipped" order yang belum bayar.
func (s *EcomAdminOrdersService) UpdateStatus(orderID, newStatus, changedBy string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	var order entity.Order
	if err := s.cakupan(s.DB).Where("id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID).First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order tidak ditemukan"}
	}

	current := ""
	if order.EcomStatus != nil {
		current = *order.EcomStatus
	}

	if !isValidTransition(current, newStatus, IsPickup(&order)) {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrBadRequest,
			Message:    "Tidak bisa ubah status " + current + " → " + newStatus,
		}
	}

	tx := s.DB.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Klaim transisinya lebih dulu, dengan status lama sebagai syarat. Status
	// diperiksa di luar transaksi, jadi tanpa ini pembatalan admin dan cron
	// kedaluwarsa (atau dua admin) bisa sama-sama lolos dan sama-sama
	// mengembalikan stok (temuan peninjau 5 Des 2026).
	klaim := tx.Model(&entity.Order{}).Where("id = ? AND ecom_status = ?", orderID, current).Update("ecom_status", newStatus)
	if klaim.Error != nil {
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to update status"}
	}
	if klaim.RowsAffected == 0 {
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrConflict, Message: "Status pesanan baru saja berubah. Muat ulang halaman."}
	}

	updates := map[string]interface{}{"ecom_status": newStatus}

	// Snapshot waktu tandai sampai — dipakai cron auto-complete 7 hari + FE
	// display "Sampai N hari lalu, konfirmasi ya!" reminder.
	if newStatus == "delivered" {
		updates["ecom_delivered_at"] = time.Now()
	}
	if newStatus == "ready_pickup" {
		updates["pickup_ready_at"] = time.Now()
	}

	// Cancel / expired → kembalikan stok ke pool bersama (migration 000073) +
	// mark POS-side status. Movement-nya dicatat supaya Bu Santi bisa telusuri
	// kenapa stok naik tanpa ada barang masuk.
	//
	// `expired` WAJIB ikut di sini. Sampai 30 Sep 2026 cuma `cancelled` yang
	// restore, padahal transisi pending_payment → expired diizinkan. Dulu
	// dampaknya kecil (cuma jatah stock_ecom), sekarang stok yang tertahan
	// adalah stok fisik toko yang tidak bisa dijual kasir.
	if newStatus == "cancelled" || newStatus == "expired" {
		label := "dibatalkan admin"
		if newStatus == "expired" {
			label = "kedaluwarsa (tidak dibayar)"
		}
		if err := restoreStockForCancelled(tx, orderID, label, changedBy); err != nil {
			tx.Rollback()
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to restore stock"}
		}
		updates["status"] = "cancelled"
	}

	// Paid → POS side completed + stempel waktu bayar.
	//
	// Komentar lama di bawah menyebut "sudah completed dari paid transition" —
	// itu benar HANYA untuk pembayaran lewat payment gateway, yang di-set oleh
	// HandlePGNotification. Untuk transfer manual, admin menandai lunas lewat
	// jalur ini, dan sampai 13 Okt 2026 tidak ada yang menyentuh `status`
	// maupun `payment_paid_at`.
	//
	// Akibatnya pesanan tetap `status='pending'` selamanya: uang sudah
	// diterima, barang sudah dikirim, tapi penjualannya TIDAK PERNAH muncul di
	// Arus Kas, Laba Rugi, maupun Beranda — semua laporan itu menyaring
	// `status='completed'`. Omzet hilang tanpa ada pesan salah.
	if newStatus == "paid" {
		updates["status"] = "completed"
		if order.PaymentPaidAt == nil {
			updates["payment_paid_at"] = time.Now()
		}
		// Konfirmasi manual — catat siapa. Bukti transfer bisa dipalsukan,
		// dan sejak kasir ikut mengonfirmasi (6 Des 2026) yang menekan
		// tombol ini tidak selalu Bu Santi.
		if changedBy != "" {
			updates["payment_confirmed_by"] = changedBy
		}
	}

	// Completed → POS side juga completed (kalau belum). Aman di-set ulang.
	if newStatus == "completed" {
		updates["status"] = "completed"
	}

	if err := tx.Model(&entity.Order{}).Where("id = ?", orderID).Updates(updates).Error; err != nil {
		tx.Rollback()
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to update status"}
	}
	if err := tx.Commit().Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to commit"}
	}

	s.Log.Info().Str("order_id", orderID).Str("from", current).Str("to", newStatus).Str("by", changedBy).Msg("ecom order status changed")
	s.catat(changedBy, "order_status_changed", orderID,
		fmt.Sprintf("Pesanan #%s: %s → %s", potongID(orderID), LabelStatusEcom(current), LabelStatusEcom(newStatus)),
		map[string]interface{}{"from": current, "to": newStatus, "total": order.Total})

	// Fire email milestone — shipped/delivered/completed (paid handled di
	// checkout_usecase saat webhook PG). Async, best-effort.
	// `paid` ikut dikirim sejak transfer manual dipakai (13 Okt 2026). Tanpa
	// ini customer yang sudah transfer dan mengunggah bukti tidak menerima
	// kabar apa pun setelah admin mengonfirmasi — dia akan bertanya lewat
	// WhatsApp, persis gesekan yang mau dihilangkan oleh unggah bukti di web.
	if newStatus == "paid" || newStatus == "shipped" || newStatus == "delivered" ||
		newStatus == "ready_pickup" || newStatus == "completed" {
		go s.SendOrderStatusEmail(orderID, newStatus)
	}

	return s.GetDetail(orderID)
}

// SetShipping — input AWB (nomor resi) + optional update courier/service.
// Auto-transition ke 'shipped' kalau saat ini 'processing' atau 'paid'.
func (s *EcomAdminOrdersService) SetShipping(orderID, awb, courier, service, changedBy string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	if strings.TrimSpace(awb) == "" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Nomor resi wajib"}
	}
	var order entity.Order
	if err := s.cakupan(s.DB).Where("id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID).First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order tidak ditemukan"}
	}
	current := ""
	if order.EcomStatus != nil {
		current = *order.EcomStatus
	}
	if IsPickup(&order) {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Pesanan ini diambil di toko, tidak memakai resi"}
	}
	if current != "paid" && current != "processing" && current != "shipped" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Set resi hanya untuk order paid/processing/shipped (current: " + current + ")"}
	}

	updates := map[string]interface{}{
		"shipping_awb": awb,
		"ecom_status":  "shipped",
	}
	if courier != "" {
		updates["shipping_courier"] = courier
	}
	if service != "" {
		updates["shipping_service"] = service
	}

	// Syarat status lama ikut di WHERE: kalau pesanan baru saja dibatalkan
	// (admin di panel, cron, atau webhook kurir) di sela pemeriksaan di atas,
	// resi tidak boleh menghidupkannya kembali jadi "dikirim".
	res := s.DB.Model(&entity.Order{}).Where("id = ? AND ecom_status = ?", orderID, current).Updates(updates)
	if res.Error != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to save resi"}
	}
	if res.RowsAffected == 0 {
		return nil, &dto.ApiError{StatusCode: fiber.ErrConflict, Message: "Status pesanan baru saja berubah. Muat ulang halaman."}
	}

	s.Log.Info().Str("order_id", orderID).Str("awb", awb).Str("by", changedBy).Msg("ecom order resi set + shipped")
	s.catat(changedBy, "order_resi_set", orderID,
		fmt.Sprintf("Pesanan #%s: resi %s", potongID(orderID), awb), nil)
	// Auto-transition ke shipped di SetShipping — email dengan info resi.
	go s.SendOrderStatusEmail(orderID, "shipped")
	return s.GetDetail(orderID)
}

// isValidTransition — enforce state machine. Kalau invalid, tolak — cegah
// admin accidentally klik tombol yang tidak masuk akal.
//
// Flow customer-confirmation (28 Jul 2026, mirip Tokopedia/Shopee):
//
//	shipped   → delivered  (kurir tandai sampai via Biteship webhook, atau
//	                        admin manual)
//	delivered → completed  (customer klik "Konfirmasi Diterima")
//	shipped   → completed  (admin force complete kalau customer complain
//	                        sudah terima tapi lupa konfirmasi — edge case)
//	delivered → cancelled  (kalau ada dispute / komplain valid → refund flow)
func isValidTransition(from, to string, pickup bool) bool {
	// Ambil di toko (2 Des 2026): tidak ada kurir, jadi tidak pernah
	// shipped/delivered. "Siap diambil" menggantikan keduanya, dan "Sudah
	// diambil" adalah completed. Pesanan kirim tidak boleh masuk ready_pickup:
	// customer akan datang ke toko untuk paket yang sedang di jalan.
	if pickup {
		allowedPickup := map[string][]string{
			"pending_payment": {"paid", "cancelled", "expired"},
			"paid":            {"processing", "ready_pickup", "cancelled"},
			"processing":      {"ready_pickup", "cancelled"},
			"ready_pickup":    {"completed", "cancelled"},
		}
		for _, t := range allowedPickup[from] {
			if t == to {
				return true
			}
		}
		return false
	}
	allowed := map[string][]string{
		"pending_payment": {"paid", "cancelled", "expired"},
		"paid":            {"processing", "shipped", "cancelled"},
		"processing":      {"shipped", "cancelled"},
		"shipped":         {"delivered", "completed", "cancelled"},
		"delivered":       {"completed", "cancelled"},
		// Terminal states — no transition out.
		"completed": {},
		"cancelled": {},
		"expired":   {},
	}
	for _, t := range allowed[from] {
		if t == to {
			return true
		}
	}
	return false
}

// buildEcomOrderDetail — build DTO shared antara admin + customer view.
// Ini di-extract dari EcomOrdersService.GetDetail supaya bisa di-reuse.
func buildEcomOrderDetail(order *entity.Order) *dto.CustomerOrderDetail {
	ecomStatus := ""
	if order.EcomStatus != nil {
		ecomStatus = *order.EcomStatus
	}
	detail := &dto.CustomerOrderDetail{
		// Toko pesanan: dipakai label cetak admin untuk alamat pengirim.
		// Dulu hanya detail versi customer yang mengisinya, jadi label
		// pesanan Bekasi dari panel admin mencetak toko rumah sebagai
		// pengirim (temuan peninjau frontend 5 Des 2026).
		Location:     TempatDariOrderSource(order.OrderSource),
		ID:           order.ID,
		Subtotal:     order.Subtotal,
		ShippingCost: order.ShippingCost,
		Total:        order.Total,
		EcomStatus:   ecomStatus,
		CreatedAt:    order.CreatedAt.Format(time.RFC3339),
		PaymentProof: order.PaymentProof,
	}
	if order.EcomDeliveredAt != nil {
		dstr := order.EcomDeliveredAt.Format(time.RFC3339)
		detail.EcomDeliveredAt = &dstr
	}
	for _, it := range order.Items {
		detail.Items = append(detail.Items, dto.CustomerOrderItemDetail{
			ProductID: it.ProductID,
			Name:      it.Name,
			Quantity:  it.Quantity,
			UnitPrice: it.UnitPrice,
			Subtotal:  it.UnitPrice * float64(it.Quantity),
		})
	}
	// Shipping — prefer *_name (display) untuk FE, fallback ke code kalau
	// order lama pre-migration 000061.
	if order.ShippingCourierName != nil && *order.ShippingCourierName != "" {
		detail.Shipping.Courier = *order.ShippingCourierName
	} else if order.ShippingCourier != nil {
		detail.Shipping.Courier = *order.ShippingCourier
	}
	if order.ShippingServiceName != nil && *order.ShippingServiceName != "" {
		detail.Shipping.ServiceName = *order.ShippingServiceName
	} else if order.ShippingService != nil {
		detail.Shipping.ServiceName = *order.ShippingService
	}
	if order.ShippingETD != nil {
		detail.Shipping.ETD = *order.ShippingETD
	}
	if order.ShippingAWB != nil {
		detail.Shipping.AWB = *order.ShippingAWB
	}
	if order.ShippingTrackingURL != nil {
		detail.Shipping.TrackingURL = *order.ShippingTrackingURL
	}
	if order.BiteshipOrderID != nil {
		detail.Shipping.BiteshipOrderID = *order.BiteshipOrderID
	}
	if order.ShippingAddressSnapshot != nil {
		snap := *order.ShippingAddressSnapshot
		detail.Shipping.Address.Label = extractSnapshotField(snap, "label")
		detail.Shipping.Address.RecipientName = extractSnapshotField(snap, "recipient_name")
		detail.Shipping.Address.RecipientPhone = extractSnapshotField(snap, "recipient_phone")
		detail.Shipping.Address.StreetAddress = extractSnapshotField(snap, "street_address")
		detail.Shipping.Address.Subdistrict = extractSnapshotField(snap, "subdistrict")
		detail.Shipping.Address.District = extractSnapshotField(snap, "district")
		detail.Shipping.Address.City = extractSnapshotField(snap, "city")
		detail.Shipping.Address.Province = extractSnapshotField(snap, "province")
		detail.Shipping.Address.Zipcode = extractSnapshotField(snap, "zipcode")
		detail.Shipping.Address.Notes = extractSnapshotField(snap, "notes")
	}
	// Admin cukup melihat mode, kanal, dan referensinya; tombol "Bayar"
	// hanya ada di sisi customer.
	if order.PaymentURL != nil && *order.PaymentURL != "" && !isStubToken(*order.PaymentURL) {
		detail.Payment.Mode = "pg"
		// PaymentURL sengaja tidak di-expose ke admin — supaya admin tidak
		// accidentally klik + tercatat sebagai "customer buka" di analytics PG.
	} else {
		detail.Payment.Mode = "manual"
	}
	if order.PaymentChannel != nil {
		detail.Payment.Channel = *order.PaymentChannel
	}
	if order.PaymentChannelCategory != nil {
		detail.Payment.ChannelCategory = *order.PaymentChannelCategory
	}
	if order.PaymentReference != nil {
		detail.Payment.Reference = *order.PaymentReference
	}
	if order.PaymentPaidAt != nil {
		s := order.PaymentPaidAt.Format(time.RFC3339)
		detail.Payment.PaidAt = &s
	}
	if order.PaymentExpiredAt != nil {
		s := order.PaymentExpiredAt.Format(time.RFC3339)
		detail.Payment.ExpiredAt = &s
	}
	return detail
}

func ptrString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// normalizeCourierCompany — mapping display name → Biteship courier_company
// code. Sejak migration 000061 semua order ecom baru simpan CODE, tapi
// fungsi ini jadi safety net untuk order lama yang belum di-backfill / admin
// input manual dari dashboard yang salah ketik.
//
// Biteship courier codes umum (docs: /v1/couriers):
//
//	jne, jnt (J&T Express, BUKAN "jt"), sicepat, anteraja, ninja (BUKAN
//	"ninjaexpress"), pos (Pos Indonesia, BUKAN "posindonesia"), tiki, lion,
//	rex, wahana, sap, gojek, grab.
func normalizeCourierCompany(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	// Sudah code (whitelist) — pass-through.
	switch s {
	case "jne", "jnt", "sicepat", "anteraja", "ninja", "pos", "tiki",
		"lion", "rex", "wahana", "sap", "gojek", "grab", "idexpress",
		"paxel", "sentral":
		return s
	}
	// Display name → code.
	switch {
	case strings.Contains(s, "j&t"), strings.Contains(s, "jnt"),
		strings.Contains(s, "j t express"), s == "jt":
		return "jnt"
	case strings.Contains(s, "sicepat"):
		return "sicepat"
	case strings.Contains(s, "jne"):
		return "jne"
	case strings.Contains(s, "anteraja"):
		return "anteraja"
	case strings.Contains(s, "ninja"):
		return "ninja"
	case strings.Contains(s, "pos indonesia"), s == "pos":
		return "pos"
	case strings.Contains(s, "tiki"):
		return "tiki"
	case strings.Contains(s, "lion parcel"), strings.Contains(s, "lionparcel"):
		return "lion"
	case strings.Contains(s, "id express"), strings.Contains(s, "idexpress"):
		return "idexpress"
	case strings.Contains(s, "paxel"):
		return "paxel"
	case strings.Contains(s, "wahana"):
		return "wahana"
	case strings.Contains(s, "gojek"), strings.Contains(s, "gosend"):
		return "gojek"
	case strings.Contains(s, "grab"):
		return "grab"
	}
	// Fallback — strip spaces + &, coba as-is.
	stripped := strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "&", "")
	return stripped
}

// normalizeCourierService — mapping display name → Biteship service code.
// Sejak 28 Jul 2026 FE kirim service CODE langsung (mis. "reg"). Fungsi ini
// safety net untuk order lama yang backfill display name atau admin input
// manual dari dropdown yang salah label.
//
// Reference list resmi Biteship (Couriers API):
//
//	jne:     reg | yes | oke | jtr...
//	jnt:     ez (ONLY — no "reg" for J&T)
//	sicepat: reg | best | sds | gokil
//	ninja:   standard (no "reg" for Ninja)
//	pos:     kilat_khusus | q9_same_day | same_day | next_day | jumbo_ekonomi
//	anteraja: reg | same_day | next_day
//	tiki:    eko | sds | reg | ons
//	lion:    reg_pack | land_pack | one_pack | jago_pack | docu_pack | big_pack
//	idexpress: reg | smd | idtruck
//	sap:     reg | ods | sds | cargo
//
// Untuk case dimana display "Reguler" dipakai untuk multiple courier dengan
// service code beda (JNT tidak punya "reg", pakai "ez"), caller HARUS pastikan
// pakai code langsung dari FE Rates response — bukan hasil normalize.
func normalizeCourierService(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	// Whitelist code yang sudah pass-through (spelling exact Biteship).
	switch s {
	case "reg", "yes", "ez", "oke", "best", "sds", "gokil", "standard",
		"kilat_khusus", "q9_same_day", "same_day", "next_day", "jumbo_ekonomi",
		"reg_pack", "land_pack", "one_pack", "jago_pack", "docu_pack", "big_pack",
		"eko", "ons", "ods", "cargo", "smd", "idtruck", "instant",
		"jtr", "jtr_150_250", "jtr_150", "jtr_250":
		return s
	}
	// Display name → code (best-effort, ambigu untuk multi-courier).
	switch {
	case strings.Contains(s, "reguler"), strings.Contains(s, "regular"):
		return "reg"
	case strings.Contains(s, "yes"):
		return "yes"
	case strings.Contains(s, "best"), strings.Contains(s, "besok sampai"):
		return "best"
	case strings.Contains(s, "next day"):
		return "next_day"
	case strings.Contains(s, "same day"):
		return "same_day"
	case strings.Contains(s, "oke"):
		return "oke"
	case strings.Contains(s, "instant"):
		return "instant"
	}
	// Fallback — strip spaces + lowercase, coba as-is.
	return strings.ReplaceAll(s, " ", "")
}

// ─── Biteship Order API (Sprint 3) ───────────────────────────────────

// CreateBiteshipShipment — trigger Biteship Order API untuk generate resi
// auto. Prereq:
//   - Order status = 'paid' atau 'processing' (customer sudah bayar, siap kirim)
//   - Belum ada biteship_order_id (cegah double create → double charge Biteship)
//   - Biteship client punya shipper info lengkap (config)
//
// Setelah sukses:
//   - Simpan biteship_order_id + waybill (kalau langsung ada — sering baru
//     terisi via webhook setelah pickup)
//   - Status TIDAK auto-jump ke 'shipped' — tunggu waybill dulu (webhook fires
//     saat kurir konfirmasi pickup). Admin bisa mark shipped manual kalau
//     tidak sabar.
func (s *EcomAdminOrdersService) CreateBiteshipShipment(orderID, changedBy string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	// Order dimuat DULU: titik jemputnya tergantung toko mana yang menjual,
	// jadi kelengkapan shipper info pun harus diperiksa untuk toko itu.
	var order entity.Order
	if err := s.DB.Preload("Items").Where("id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID).First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order tidak ditemukan"}
	}
	if IsPickup(&order) {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Pesanan ini diambil di toko, tidak perlu kurir"}
	}
	tempat := TempatDariOrderSource(order.OrderSource)
	if !s.shippingClient(tempat).CanCreateOrder() {
		return nil, &dto.ApiError{
			StatusCode: fiber.ErrBadRequest,
			Message:    "Alamat penjemputan toko ini belum lengkap. Isi di Pengaturan → Info Toko (nama, nomor HP, alamat jemput).",
		}
	}
	current := ""
	if order.EcomStatus != nil {
		current = *order.EcomStatus
	}
	if current != "paid" && current != "processing" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Buat resi Biteship hanya untuk order paid/processing (current: " + current + ")"}
	}
	if order.BiteshipOrderID != nil && *order.BiteshipOrderID != "" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Order sudah punya resi Biteship (id: " + *order.BiteshipOrderID + ")"}
	}

	// Destination info dari shipping_address_snapshot.
	if order.ShippingAddressSnapshot == nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Order tidak punya alamat pengiriman"}
	}
	var snap map[string]interface{}
	if err := json.Unmarshal([]byte(*order.ShippingAddressSnapshot), &snap); err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Address snapshot corrupt"}
	}
	get := func(k string) string {
		if v, ok := snap[k].(string); ok {
			return v
		}
		return ""
	}
	destName := get("recipient_name")
	destPhone := get("recipient_phone")
	destPostal := get("zipcode")
	destAreaID := get("biteship_area_id") // baru sejak migration 000063
	destAddress := strings.Join([]string{
		get("street_address"),
		get("subdistrict"),
		get("district"),
		get("city"),
		get("province"),
	}, ", ")
	destNote := get("notes")

	// Courier + Service = CODE Biteship langsung (sejak migration 000061).
	// Backward-compat: kalau isi masih display name (order lama pre-migration),
	// normalize helper convert. Setelah backfill migration 000061, semua order
	// ecom seharusnya sudah code — normalize jadi safety net.
	courierCode := ""
	if order.ShippingCourier != nil {
		courierCode = normalizeCourierCompany(*order.ShippingCourier)
	}
	if courierCode == "" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Order tidak punya kurir terpilih"}
	}
	courierService := "reg"
	if order.ShippingService != nil && *order.ShippingService != "" {
		courierService = normalizeCourierService(*order.ShippingService)
	}

	// Preload product weight untuk items (Bu Santi 28 Jul 2026). Sebelumnya
	// hardcode 200g bikin dimensional weight salah untuk item berat (tepung
	// 1kg, minyak 900g). Fallback tetap 200g kalau produk tidak set weight.
	productIDs := make([]string, 0, len(order.Items))
	for _, it := range order.Items {
		if it.ProductID != "" {
			productIDs = append(productIDs, it.ProductID)
		}
	}
	weightByProduct := map[string]int{}
	if len(productIDs) > 0 {
		var prods []entity.Product
		s.DB.Select("id, ecom_weight_grams").Where("id IN ?", productIDs).Find(&prods)
		for _, p := range prods {
			if p.EcomWeightGrams != nil && *p.EcomWeightGrams > 0 {
				weightByProduct[p.ID] = *p.EcomWeightGrams
			}
		}
	}

	// Items untuk insurance calc + Biteship dimensional weight.
	items := make([]biteship.Item, 0, len(order.Items))
	for _, it := range order.Items {
		if it.ProductID == "" {
			continue
		}
		weight := 200 // fallback konservatif untuk bahan kue dry pack
		if w, ok := weightByProduct[it.ProductID]; ok {
			weight = w
		}
		// Dimensi (l/w/h) hardcoded default supaya kurir yang hitung
		// dimensional weight (JNE, J&T) tidak reject request. Bahan kue rata
		// kemasan mirip; kalau ada produk oversize nanti tambah kolom dimensi.
		// Category "food_and_drink" — value valid Biteship (bukan "food" yang
		// reject 40002038). Docs bilang category ini "important for instant
		// delivery to ensure the courier assignment and avoid longer pick up
		// & delivery time" — bahan kue masuk kategori ini. Alternatif untuk
		// item non-consumable nanti: groceries / frozen_food / others.
		items = append(items, biteship.Item{
			Name:        it.Name,
			Description: it.Name,
			Category:    "food_and_drink",
			Value:       int(it.UnitPrice),
			Weight:      weight,
			Quantity:    it.Quantity,
			Length:      15,
			Width:       10,
			Height:      5,
		})
	}

	// Total value untuk insurance.
	insurance := int(order.Subtotal)
	if insurance < 10000 {
		insurance = 0 // insurance minimum di kebanyakan kurir; skip kalau kecil
	}

	req := biteship.CreateOrderRequest{
		DestinationName:    destName,
		DestinationPhone:   destPhone,
		DestinationAddress: destAddress,
		DestinationPostal:  destPostal,
		DestinationAreaID:  destAreaID, // prefer area_id atas postal (accurate)
		DestinationNote:    destNote,
		CourierCode:        courierCode,
		CourierService:     courierService,
		Items:              items,
		OrderNote:          "Order #" + orderID[:8],
		CourierInsurance:   insurance,
		ReferenceID:        orderID, // supaya webhook bisa lookup order kita
	}

	resp, err := s.shippingClient(tempat).CreateOrder(req)
	if err != nil {
		s.Log.Error().Err(err).Str("order_id", orderID).Msg("biteship create order failed")
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadGateway, Message: "Gagal buat order Biteship: " + err.Error()}
	}

	// Simpan biteship_order_id (+ waybill kalau langsung ada + auto-transition
	// ke 'processing' untuk tanda admin sudah trigger create).
	updates := map[string]interface{}{
		"biteship_order_id": resp.OrderID,
		"ecom_status":       "processing",
	}
	if resp.Waybill != "" {
		updates["shipping_awb"] = resp.Waybill
	}
	if resp.TrackingURL != "" {
		updates["shipping_tracking_url"] = resp.TrackingURL
	}
	if resp.TrackingID != "" {
		updates["shipping_tracking_id"] = resp.TrackingID
	}
	if err := s.DB.Model(&entity.Order{}).Where("id = ?", orderID).Updates(updates).Error; err != nil {
		s.Log.Error().Err(err).Str("order_id", orderID).Msg("save biteship_order_id failed")
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Order Biteship dibuat tapi gagal simpan id. Cek log server."}
	}

	s.Log.Info().
		Str("order_id", orderID).
		Str("biteship_id", resp.OrderID).
		Str("status", resp.Status).
		Str("by", changedBy).
		Msg("biteship shipment created")

	return s.GetDetail(orderID)
}

// HandleBiteshipWebhook — dipanggil dari handler webhook publik.
// Biteship kirim event `order.status` + `order.waybill_id` — kita update
// mapping ke internal ecom_status kita.
//
// Payload signature verified di handler layer (raw body).
func (s *EcomAdminOrdersService) HandleBiteshipWebhook(payload BiteshipWebhookPayload) *dto.ApiError {
	// Cari order via biteship_order_id atau reference_id (kita set = orderID).
	var order entity.Order
	q := s.DB.Where("order_source IN ('ecom','home') AND deleted_at IS NULL")
	if payload.OrderID != "" {
		q = q.Where("biteship_order_id = ?", payload.OrderID)
	} else if payload.ReferenceID != "" {
		q = q.Where("id = ?", payload.ReferenceID)
	} else {
		return &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Payload tidak punya order_id atau reference_id"}
	}
	if err := q.First(&order).Error; err != nil {
		return &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order tidak ditemukan"}
	}

	updates := map[string]interface{}{}
	if payload.WaybillID != "" {
		updates["shipping_awb"] = payload.WaybillID
	}
	if payload.TrackingID != "" {
		updates["shipping_tracking_id"] = payload.TrackingID
	}
	if payload.TrackingURL != "" {
		updates["shipping_tracking_url"] = payload.TrackingURL
	}

	// Event `order.price` — Biteship charge tambahan karena real weight >
	// declared. Log warn + alert admin manual. Cegah margin ongkir tergerus
	// tanpa audit. Kolom `shipping_cost` di-adjust supaya dashboard cashflow
	// akurat.
	if payload.Event == "order.price" && payload.Price > 0 {
		s.Log.Warn().
			Str("order_id", order.ID).
			Float64("old_cost", order.ShippingCost).
			Int("new_price", payload.Price).
			Msg("biteship price adjustment — real weight > declared, saldo terpotong tambahan")
		// Simpan price baru sebagai shipping_cost real supaya Reports akurat.
		updates["shipping_cost"] = float64(payload.Price)
	}

	// Map Biteship status → ecom_status kita.
	// Biteship status: allocated, picking_up, picked, dropping_off, delivered,
	// returned, cancelled, on_hold, disposed.
	// Paket berbalik arah — belum terminal, tapi admin wajib tahu. Tanpa
	// baris ini status `return_in_transit` lewat tanpa jejak apa pun.
	if payload.Status == "return_in_transit" {
		s.Log.Warn().
			Str("order_id", order.ID).
			Str("awb", payload.WaybillID).
			Msg("biteship: paket sedang diretur ke pengirim — siapkan penerimaan barang")
	}

	if payload.Status != "" {
		mapped := mapBiteshipStatus(payload.Status, ptrString(order.EcomStatus))
		if mapped != "" {
			updates["ecom_status"] = mapped
			// Kurir tandai sampai — stamp delivered_at supaya cron auto-complete
			// dan FE reminder tau umur-nya.
			if mapped == "delivered" {
				updates["ecom_delivered_at"] = time.Now()
			}
			// Batal/retur/musnah dari kurir = barang TIDAK jadi sampai ke
			// customer. Sampai 12 Okt 2026 jalur ini cuma menulis ecom_status,
			// jadi stoknya tidak pernah kembali dan `orders.status` tetap
			// 'completed' — nilainya masih terhitung omzet padahal barangnya
			// balik ke rak. Sekarang diperlakukan sama persis dengan admin
			// menekan Batal.
			if mapped == "cancelled" {
				label := map[string]string{
					"returned": "diretur kurir",
					"disposed": "dimusnahkan kurir",
				}[payload.Status]
				if label == "" {
					label = "dibatalkan kurir"
				}
				if err := s.DB.Transaction(func(tx *gorm.DB) error {
					return restoreStockForCancelled(tx, order.ID, label, order.CreatedBy)
				}); err != nil {
					s.Log.Error().Err(err).Str("order_id", order.ID).
						Msg("biteship webhook: gagal kembalikan stok pesanan batal")
					return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to restore stock"}
				}
				updates["status"] = "cancelled"
			}
		}
	}

	if len(updates) == 0 {
		return nil // nothing to do
	}
	if err := s.DB.Model(&entity.Order{}).Where("id = ?", order.ID).Updates(updates).Error; err != nil {
		s.Log.Error().Err(err).Str("order_id", order.ID).Msg("biteship webhook update failed")
		return &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Failed to update order"}
	}
	s.Log.Info().
		Str("order_id", order.ID).
		Str("biteship_id", payload.OrderID).
		Str("biteship_status", payload.Status).
		Str("waybill", payload.WaybillID).
		Msg("biteship webhook processed")

	// Fire email notif kalau milestone status berubah (shipped/delivered).
	// Best-effort di goroutine — jangan block webhook response.
	if newStatus, ok := updates["ecom_status"].(string); ok && (newStatus == "shipped" || newStatus == "delivered") {
		go s.SendOrderStatusEmail(order.ID, newStatus)
	}
	return nil
}

// SyncBiteshipStatus — admin panel tombol "Sync dari Biteship". Fallback
// kalau webhook missed (server down, IP block, deploy). Panggil GET /orders/:id
// untuk fresh status + waybill + tracking URL. Update kolom terkait di DB.
//
// Bu Santi 28 Jul 2026: cegah order stuck di 'processing' selamanya walau
// resi sudah 'delivered' — sekarang admin bisa refresh dengan 1 klik.
func (s *EcomAdminOrdersService) SyncBiteshipStatus(orderID, changedBy string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	var order entity.Order
	if err := s.DB.Where("id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID).First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Order tidak ditemukan"}
	}
	if order.BiteshipOrderID == nil || *order.BiteshipOrderID == "" {
		return nil, &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Order belum di-generate resi Biteship"}
	}

	// Prefer GetTracking (lightweight endpoint) kalau tracking_id sudah ke-set.
	// Fallback GetOrder (heavy endpoint) untuk order lama yang belum ada
	// tracking_id — mis. pre-migration 000062 atau webhook belum fire.
	var tracking *biteship.TrackingStatus
	if order.ShippingTrackingID != nil && *order.ShippingTrackingID != "" {
		t, err := s.shippingClient(TempatDariOrderSource(order.OrderSource)).GetTracking(*order.ShippingTrackingID)
		if err != nil {
			s.Log.Error().Err(err).Str("order_id", orderID).Msg("biteship sync GetTracking failed")
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadGateway, Message: "Gagal ambil tracking dari Biteship: " + err.Error()}
		}
		tracking = t
	} else {
		t, err := s.shippingClient(TempatDariOrderSource(order.OrderSource)).GetOrder(*order.BiteshipOrderID)
		if err != nil {
			s.Log.Error().Err(err).Str("order_id", orderID).Msg("biteship sync GetOrder failed")
			return nil, &dto.ApiError{StatusCode: fiber.ErrBadGateway, Message: "Gagal ambil status dari Biteship: " + err.Error()}
		}
		tracking = t
	}

	updates := map[string]interface{}{}
	if tracking.WaybillID != "" && (order.ShippingAWB == nil || *order.ShippingAWB != tracking.WaybillID) {
		updates["shipping_awb"] = tracking.WaybillID
	}
	if tracking.Link != "" && (order.ShippingTrackingURL == nil || *order.ShippingTrackingURL != tracking.Link) {
		updates["shipping_tracking_url"] = tracking.Link
	}
	if tracking.Status != "" {
		mapped := mapBiteshipStatus(tracking.Status, ptrString(order.EcomStatus))
		if mapped != "" && (order.EcomStatus == nil || *order.EcomStatus != mapped) {
			updates["ecom_status"] = mapped
			if mapped == "delivered" {
				updates["ecom_delivered_at"] = time.Now()
			}
		}
	}

	if len(updates) > 0 {
		if err := s.DB.Model(&entity.Order{}).Where("id = ?", orderID).Updates(updates).Error; err != nil {
			s.Log.Error().Err(err).Str("order_id", orderID).Msg("biteship sync update failed")
			return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal simpan hasil sync"}
		}
	}

	s.Log.Info().
		Str("order_id", orderID).
		Str("biteship_status", tracking.Status).
		Int("updates", len(updates)).
		Str("by", changedBy).
		Msg("biteship status synced manual")

	return s.GetDetail(orderID)
}

// BiteshipWebhookPayload — subset field yang kita butuh dari webhook.
// Biteship pakai flat structure di top-level plus optional nested `courier`.
// 3 event resmi: "order.status", "order.waybill_id", "order.price".
type BiteshipWebhookPayload struct {
	Event       string `json:"event"`        // "order.status" | "order.waybill_id" | "order.price"
	OrderID     string `json:"order_id"`     // Biteship order id
	ReferenceID string `json:"reference_id"` // = orderID kita (yang di-set saat CreateOrder)
	Status      string `json:"status"`
	WaybillID   string `json:"waybill_id"`
	TrackingID  string `json:"tracking_id"`
	TrackingURL string `json:"link"`  // Biteship pakai "link" untuk public tracking URL
	Price       int    `json:"price"` // untuk event order.price (weight adjustment)
	Courier     struct {
		Company    string `json:"company"`
		WaybillID  string `json:"waybill_id"`
		TrackingID string `json:"tracking_id"`
		Link       string `json:"link"`
	} `json:"courier"`
}

// Normalize — pindahkan nested courier.* ke top-level kalau kosong.
func (p *BiteshipWebhookPayload) Normalize() {
	if p.WaybillID == "" && p.Courier.WaybillID != "" {
		p.WaybillID = p.Courier.WaybillID
	}
	if p.TrackingID == "" && p.Courier.TrackingID != "" {
		p.TrackingID = p.Courier.TrackingID
	}
	if p.TrackingURL == "" && p.Courier.Link != "" {
		p.TrackingURL = p.Courier.Link
	}
}

// mapBiteshipStatus — konvert Biteship internal status ke ecom_status kita.
// current = status saat ini, dipakai untuk cegah backwards transition
// (mis. Biteship kirim 'allocated' setelah kita sudah 'shipped', jangan
// downgrade).
func mapBiteshipStatus(biteshipStatus, current string) string {
	// Terminal — tidak boleh berubah.
	if current == "completed" || current == "cancelled" {
		return ""
	}
	switch biteshipStatus {
	case "confirmed", "allocated", "picking_up", "on_hold":
		// Kurir sudah accept, sedang proses pickup — di kita masih "processing".
		if current == "paid" {
			return "processing"
		}
		return ""
	case "picked", "dropping_off":
		return "shipped"
	case "delivered":
		// Kurir bilang sampai — TIDAK langsung completed. Marketplace pattern
		// (Tokopedia/Shopee/Blibli): customer harus konfirmasi manual, sebab
		// kurir kadang salah tag (dititip, salah alamat, dsb). Fallback:
		// cron auto-complete 7 hari kalau customer lupa.
		return "delivered"
	case "return_in_transit":
		// Paket sedang dibawa balik ke Bu Santi. BELUM terminal — barangnya
		// masih di jalan, jadi stok belum boleh dikembalikan (nanti dobel saat
		// `returned` tiba). Status dibiarkan apa adanya; pemanggil menulis
		// peringatan ke log supaya admin tahu ada paket yang berbalik arah.
		return ""
	case "cancelled", "returned", "disposed":
		return "cancelled"
	}
	return ""
}
