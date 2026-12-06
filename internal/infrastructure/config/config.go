package config

import (
	"fmt"
	"time"
)

type Config struct {
	AppPort    uint32  `koanf:"APP_PORT"`
	AppName    string  `koanf:"APP_NAME"`
	AppEnv     string  `koanf:"APP_ENV"`
	AppURL     string  `koanf:"APP_URL"`
	RootDir    string  `koanf:"ROOTDIR"`
	AppVersion float32 `koanf:"APP_VERSION"`

	DBHost         string `koanf:"MYSQL_HOST"`
	DBUserName     string `koanf:"MYSQL_USER"`
	DBUserPassword string `koanf:"MYSQL_PASSWORD"`
	DBName         string `koanf:"MYSQL_DB"`
	DBPort         string `koanf:"MYSQL_PORT"`
	DBTimeZone     string `koanf:"DB_TIME_ZONE"`

	RedisAddr string `koanf:"REDIS_HOST"`
	RedisPass string `koanf:"REDIS_PASSWORD"`
	RedisDB   int    `koanf:"REDIS_DB"`

	JwtSecret               string        `koanf:"JWT_SECRET"`
	JwtAccessTokenExpiresIn time.Duration `koanf:"JWT_ACCESS_TOKEN_EXPIRED_IN"`
	LogFile                 string        `koanf:"LOGFILE"`

	InstanceID string `koanf:"INSTANCE_ID"`

	VAPIDPublicKey  string `koanf:"VAPID_PUBLIC_KEY"`
	VAPIDPrivateKey string `koanf:"VAPID_PRIVATE_KEY"`

	WahaURL          string `koanf:"WAHA_URL"`
	WahaAPIKey       string `koanf:"WAHA_API_KEY"`
	WahaSession      string `koanf:"WAHA_SESSION"`
	WAReceiptEnabled bool   `koanf:"WA_RECEIPT_ENABLED"`

	// E-commerce Fase 3 integrations (Bu Santi 24 Jul 2026).
	// Semua optional — kalau kosong, fallback ke stub/manual mode.
	// Midtrans Snap — satu-satunya payment gateway sejak 24 Nov 2026.
	// Sebelumnya sempat pindah ke wrapper alifworks (DOKU) pada 28 Jul 2026
	// karena tidak perlu approval merchant; dikembalikan ke Midtrans setelah
	// merchantnya disetujui.
	//
	// Kalau ServerKey kosong, checkout jatuh ke transfer manual: pesanan
	// tetap terbuat, customer transfer ke rekening dan mengunggah bukti.
	//
	//   - Sandbox: MIDTRANS_IS_PROD=false, key berawalan "SB-Mid-*"
	//   - Produksi: MIDTRANS_IS_PROD=true, key berawalan "Mid-*"
	//
	// Prefix dan saklar ini HARUS sepadan. Key produksi dengan IS_PROD=false
	// dijawab 401 oleh Midtrans, dan gejalanya di layar cuma "pembayaran
	// gagal" tanpa petunjuk sama sekali.
	//
	// ClientKey hanya dibutuhkan kalau Snap dipasang sebagai popup di
	// halaman kita. Alur sekarang mengalihkan customer ke halaman Midtrans,
	// jadi boleh kosong.
	MidtransServerKey string `koanf:"MIDTRANS_SERVER_KEY"`
	MidtransClientKey string `koanf:"MIDTRANS_CLIENT_KEY"`
	MidtransIsProd    bool   `koanf:"MIDTRANS_IS_PROD"`
	// MidtransSignatureKey — "Signature Secret Key" di dasbor Midtrans, untuk
	// memverifikasi notifikasi. Pada akun yang memilikinya, nilainya berbeda
	// dari server key dan TANPA awalan "SB-" bahkan di sandbox, jadi jangan
	// dikira key produksi. Kosong = notifikasi diverifikasi dengan server key.
	MidtransSignatureKey string `koanf:"MIDTRANS_SIGNATURE_KEY"`

	BiteshipAPIKey     string `koanf:"BITESHIP_API_KEY"`
	BiteshipOriginArea string `koanf:"BITESHIP_ORIGIN_AREA_ID"` // area ID toko Bu Santi
	// Fallback selain area_id — Biteship API accept postal_code juga
	// (docs: https://biteship.com/id/docs/api/rates). Kalau area_id kosong
	// tapi postal_code di-set, request tetap jalan.
	BiteshipOriginPostal string `koanf:"BITESHIP_ORIGIN_POSTAL_CODE"`
	// BiteshipLabelAPI — Shipping Label API (label resmi berbarcode). Butuh
	// paket Biteship Grow ke atas; di Starter API-nya menjawab 422. Mati =
	// tombol "Label Biteship" tidak ditampilkan sama sekali.
	BiteshipLabelAPI bool `koanf:"BITESHIP_LABEL_API"`

	// Biteship Order API — untuk buat shipping order beneran + trigger pickup.
	// Origin (shipper) info di-attach ke setiap request Create Order.
	// Kalau salah satu kosong = FE tampil warning "setup dulu di admin".
	BiteshipOriginName    string `koanf:"BITESHIP_ORIGIN_NAME"`    // "Toko Bahan Kue Santi"
	BiteshipOriginPhone   string `koanf:"BITESHIP_ORIGIN_PHONE"`   // "628123..." E.164
	BiteshipOriginAddress string `koanf:"BITESHIP_ORIGIN_ADDRESS"` // full alamat toko
	BiteshipOriginNote    string `koanf:"BITESHIP_ORIGIN_NOTE"`    // "Ruko PG II no 29"
	// Webhook auth — Biteship tidak menandatangani body. Di form "Tambah
	// Webhook" ada dua isian opsional yang kita tentukan sendiri, lalu
	// dikirim apa adanya sebagai header di tiap permintaan:
	//   BITESHIP_WEBHOOK_HEADER = "Headers Signature Key"    (nama header)
	//   BITESHIP_WEBHOOK_SECRET = "Headers Signature Secret" (nilainya)
	// Keduanya HARUS sama persis dengan yang diisi di dasbor. Secret kosong
	// = lewati verifikasi (mode dev). Header kosong = pakai bawaan
	// biteship.DefaultWebhookHeader.
	BiteshipWebhookHeader string `koanf:"BITESHIP_WEBHOOK_HEADER"`
	BiteshipWebhookSecret string `koanf:"BITESHIP_WEBHOOK_SECRET"`

	// Fallback shipping stub (kalau BITESHIP_API_KEY kosong).
	// Rate per kg flat untuk MVP validate demand.
	ShippingFlatBaseRate int `koanf:"SHIPPING_FLAT_BASE_RATE"` // default 15000

	// Brevo (formerly Sendinblue) — transactional email untuk OTP reset
	// password + order confirmation. Free tier: 300 email/hari.
	// Kalau kosong → OTP di-log ke console (dev mode fallback).
	BrevoAPIKey      string `koanf:"BREVO_API_KEY"`
	BrevoSenderEmail string `koanf:"BREVO_SENDER_EMAIL"` // e.g. noreply@tbksanti.id
	BrevoSenderName  string `koanf:"BREVO_SENDER_NAME"`  // e.g. "TBK Santi"

	// Login Google (6 Des 2026). Client ID OAuth "Web application" dari Google
	// Cloud Console. Bukan rahasia (tampil di setiap halaman login), dan
	// client secret TIDAK dipakai: token diverifikasi dengan kunci publik
	// Google. Kosong = tombol Google tidak tampil.
	GoogleClientID string `koanf:"GOOGLE_CLIENT_ID"`
}

func (c *Config) GetGormAddress() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8&parseTime=True&loc=Asia%%2FJakarta",
		c.DBUserName,
		c.DBUserPassword,
		c.DBHost,
		c.DBPort,
		c.DBName,
	)
}
