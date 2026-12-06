package usecase

import (
	"fmt"
	"strings"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Pesanan online di aplikasi kasir (6 Des 2026).
//
// Bu Santi ingin kasir ikut mengurus pesanan online: mengonfirmasi transfer,
// mengemas, menandai siap diambil / dikirim, dan menyerahkan pesanan ambil di
// toko. Semua perubahan status tetap lewat EcomAdminOrdersService.UpdateStatus
// / SetShipping (jalur yang sama dengan panel /shop/admin), supaya pengembalian
// stok, email customer, dan pencatatan ke laporan tidak bercabang. Yang
// ditambahkan di sini hanya: penyaring cabang, aturan role, dan notifikasi.

// Kelompok tab di kasir. Bukan nilai ecom_status, tapi gabungan beberapa.
const (
	KelompokPerluKonfirmasi = "perlu_konfirmasi" // menunggu bayar + bukti transfer sudah ada
	KelompokDikemas         = "dikemas"          // paid + processing
	KelompokDikirim         = "dikirim"          // shipped + delivered
)

// sqlMenungguKonfirmasi — pesanan yang menunggu toko memeriksa mutasi.
// Pesanan menunggu bayar TANPA bukti tidak butuh tindakan toko.
const sqlMenungguKonfirmasi = "ecom_status = 'pending_payment' AND payment_proof IS NOT NULL AND payment_proof <> ''"

// saringKelompokStatus — status tunggal atau salah satu kelompok di atas.
func saringKelompokStatus(q *gorm.DB, status string) *gorm.DB {
	switch status {
	case KelompokPerluKonfirmasi:
		return q.Where(sqlMenungguKonfirmasi)
	case KelompokDikemas:
		return q.Where("ecom_status IN ?", []string{"paid", "processing"})
	case KelompokDikirim:
		return q.Where("ecom_status IN ?", []string{"shipped", "delivered"})
	default:
		return q.Where("ecom_status = ?", status)
	}
}

func potongID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// LabelStatusEcom — nama status yang dibaca orang toko.
func LabelStatusEcom(s string) string {
	switch s {
	case "pending_payment":
		return "Menunggu bayar"
	case "paid":
		return "Lunas"
	case "processing":
		return "Dikemas"
	case "ready_pickup":
		return "Siap diambil"
	case "shipped":
		return "Dikirim"
	case "delivered":
		return "Sampai"
	case "completed":
		return "Selesai"
	case "cancelled":
		return "Dibatalkan"
	case "expired":
		return "Kedaluwarsa"
	case "":
		return "-"
	}
	return s
}

// perannyaKasir — kasir & staf toko. Admin cabang dan superadmin punya
// wewenang lebih (membatalkan pesanan).
func perannyaKasir(role string) bool {
	return role == "cashier" || role == "staff"
}

// UbahStatusDariKasir — perubahan status dari tab Pesanan Online di kasir.
//
// Aturan yang disepakati dengan Bu Santi (6 Des 2026):
//   - Kasir/staf boleh: konfirmasi lunas, kemas, siap diambil, dan "sudah
//     diambil" untuk pesanan ambil di toko. Membatalkan TIDAK (stok kembali
//     dan customer sudah membayar; itu keputusan admin).
//   - Konfirmasi lunas oleh kasir/staf WAJIB ada bukti transfer. Tanpa bukti,
//     kasir tidak punya apa pun untuk dicocokkan dengan mutasi; dan pesanan
//     Midtrans yang belum dibayar akan lunas sendiri lewat webhook.
//   - Admin cabang & superadmin: semua transisi yang sah, termasuk batal.
//
// Siapa yang mengonfirmasi lunas tercatat di orders.payment_confirmed_by.
func (s *EcomAdminOrdersService) UbahStatusDariKasir(orderID, newStatus, role, userID string) (*dto.CustomerOrderDetail, *dto.ApiError) {
	var order entity.Order
	if err := s.cakupan(s.DB).Select("id", "ecom_status", "fulfillment", "payment_proof").
		Where("id = ? AND order_source IN ('ecom','home') AND deleted_at IS NULL", orderID).
		First(&order).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Pesanan tidak ditemukan"}
	}

	if fail := cekWewenangKasir(role, IsPickup(&order), strings.TrimSpace(order.PaymentProof) != "", newStatus); fail != nil {
		return nil, fail
	}
	return s.UpdateStatus(orderID, newStatus, userID)
}

// cekWewenangKasir — aturan role, dipisah supaya bisa diuji tanpa database.
// Transisi mana yang sah (mis. pending → siap diambil) tetap diatur
// isValidTransition di UpdateStatus.
func cekWewenangKasir(role string, pickup, adaBukti bool, newStatus string) *dto.ApiError {
	if !perannyaKasir(role) {
		return nil
	}
	boleh := map[string]bool{"paid": true, "processing": true, "ready_pickup": true, "completed": true}
	if !boleh[newStatus] {
		return &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Hanya admin yang bisa melakukan ini"}
	}
	if newStatus == "completed" && !pickup {
		// Pesanan kirim selesai lewat konfirmasi customer / kurir.
		return &dto.ApiError{StatusCode: fiber.ErrForbidden, Message: "Pesanan kirim diselesaikan oleh customer atau admin"}
	}
	if newStatus == "paid" && !adaBukti {
		return &dto.ApiError{StatusCode: fiber.ErrBadRequest, Message: "Customer belum mengirim bukti transfer"}
	}
	return nil
}

// RingkasanKasir — angka badge "Pesanan Online" di kasir: yang menunggu
// tindakan toko (bukti transfer perlu dicek + pesanan lunas yang belum
// selesai dikemas).
func (s *EcomAdminOrdersService) RingkasanKasir() (map[string]int64, *dto.ApiError) {
	base := func() *gorm.DB {
		return s.cakupan(s.DB.Model(&entity.Order{})).
			Where("order_source IN ('ecom','home') AND deleted_at IS NULL")
	}
	var konfirmasi, kemas, ambil int64
	if err := base().Where(sqlMenungguKonfirmasi).Count(&konfirmasi).Error; err != nil {
		return nil, &dto.ApiError{StatusCode: fiber.ErrInternalServerError, Message: "Gagal menghitung pesanan"}
	}
	base().Where("ecom_status IN ?", []string{"paid", "processing"}).Count(&kemas)
	base().Where("ecom_status = 'ready_pickup'").Count(&ambil)
	return map[string]int64{
		KelompokPerluKonfirmasi: konfirmasi,
		KelompokDikemas:         kemas,
		"ready_pickup":          ambil,
		"perlu_tindakan":        konfirmasi + kemas,
	}, nil
}

// PengirimLabel — identitas pengirim untuk label paket, dari pengaturan toko
// online yang sama dengan titik jemput kurir.
func PengirimLabel(db *gorm.DB, location string) dto.PengirimLabel {
	var st entity.EcomSettings
	out := dto.PengirimLabel{Nama: "Toko Bahan Kue Santi"}
	if err := db.Where("location = ?", TempatSah(location)).First(&st).Error; err != nil {
		return out
	}
	if strings.TrimSpace(st.StoreName) != "" {
		out.Nama = st.StoreName
	}
	if st.StorePickupAddress != nil {
		out.Alamat = *st.StorePickupAddress
	}
	if st.StorePickupPhone != nil {
		out.Telepon = *st.StorePickupPhone
	}
	return out
}

// KabariKaryawanPesananOnline — push ke karyawan cabang pemilik pesanan
// (+ superadmin). Best-effort, panggil di goroutine.
func KabariKaryawanPesananOnline(push *PushService, db *gorm.DB, orderID, judul, isi string) {
	if push == nil {
		return
	}
	var o entity.Order
	if err := db.Select("id", "branch_id").Where("id = ?", orderID).First(&o).Error; err != nil ||
		o.BranchID == nil || *o.BranchID == "" {
		return
	}
	push.SendToKaryawanCabang(*o.BranchID, judul, isi, "/kasir/?buka=online&pesanan="+orderID)
}

// ringkasNominal — "Rp 125.000" untuk isi notifikasi.
func ringkasNominal(v float64) string {
	n := int64(v + 0.5)
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return "Rp " + b.String()
}

// DetailKasir — detail pesanan + pengirim label + nama pemesan.
func (s *EcomAdminOrdersService) DetailKasir(orderID string) (*dto.PesananOnlineKasir, *dto.ApiError) {
	detail, fail := s.GetDetail(orderID)
	if fail != nil {
		return nil, fail
	}
	var o entity.Order
	s.DB.Select("id", "customer").Where("id = ?", orderID).First(&o)
	return &dto.PesananOnlineKasir{
		CustomerOrderDetail: detail,
		Pengirim:            PengirimLabel(s.DB, detail.Location),
		Customer:            o.Customer,
	}, nil
}
