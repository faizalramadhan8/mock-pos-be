package usecase

import (
	"time"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"gorm.io/gorm"
)

// Ambil di toko (2 Des 2026). Lihat bagian "Ambil di toko" di CLAUDE.md.
const (
	FulfillmentDelivery = "delivery"
	FulfillmentPickup   = "pickup"
)

// LabelAmbilDiToko — diisi ke shipping_courier_name pesanan pickup, supaya
// setiap layar yang menampilkan "kurir" (daftar pesanan admin, email, ekspor
// Excel) otomatis terbaca benar tanpa diubah satu per satu.
const LabelAmbilDiToko = "Ambil di toko"

// IsPickup — pesanan diambil sendiri di toko.
func IsPickup(o *entity.Order) bool {
	return o != nil && o.Fulfillment == FulfillmentPickup
}

// CabangAmbil — cabang di `location` lama yang menerima ambil di toko, atau
// nil. Syaratnya: cabang aktif, punya toko fisik (bukan `online`), dan
// saklar `pickup_enabled` menyala. Dibaca setiap kali, bukan di-cache:
// mematikan saklar harus langsung menutup pilihan di checkout.
func CabangAmbil(db *gorm.DB, location string) *entity.Branch {
	var b entity.Branch
	err := db.Where("legacy_location = ? AND is_active = 1 AND pickup_enabled = 1 AND type <> 'online'",
		TempatSah(location)).First(&b).Error
	if err != nil {
		return nil
	}
	return &b
}

// IsiInfoAmbil — alamat, jam buka, dan WA toko untuk pesanan pickup, dari
// data cabang. Sengaja dibaca saat ditampilkan (bukan disalin ke pesanan):
// kalau jam buka berubah, customer yang belum mengambil harus melihat jam
// yang baru.
func IsiInfoAmbil(db *gorm.DB, order *entity.Order, detail *dto.CustomerOrderDetail) {
	if db == nil || order == nil || detail == nil {
		return
	}
	detail.Fulfillment = order.Fulfillment
	if detail.Fulfillment == "" {
		detail.Fulfillment = FulfillmentDelivery
	}
	if !IsPickup(order) {
		return
	}
	info := &dto.PickupInfo{CustomerName: order.Customer, CustomerPhone: order.CustomerPhone}
	if order.PickupReadyAt != nil {
		s := order.PickupReadyAt.Format(time.RFC3339)
		info.ReadyAt = &s
	}
	var b entity.Branch
	if err := db.Where("legacy_location = ?", TempatDariOrderSource(order.OrderSource)).First(&b).Error; err == nil {
		info.StoreName, info.Area = b.Name, b.Area
		info.Address, info.Phone, info.OpeningHours = b.Address, b.Phone, b.OpeningHours
		info.Latitude, info.Longitude = b.Latitude, b.Longitude
	} else {
		info.StoreName = NamaToko(db, TempatDariOrderSource(order.OrderSource))
	}
	detail.Pickup = info
}
