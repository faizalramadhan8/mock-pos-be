package usecase

import (
	"errors"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/internal/infrastructure/biteship"
	"github.com/gofiber/fiber/v2"
)

// labelBiteshipAktif — saklar BITESHIP_LABEL_API. Paket Starter (yang
// dipakai per 6 Des 2026) tidak mencakup Shipping Label API, jadi bawaannya
// mati: tombol yang selalu ditolak lebih buruk daripada tidak ada tombol.
func (s *EcomAdminOrdersService) labelBiteshipAktif() bool {
	return s.Cfg != nil && s.Cfg.BiteshipLabelAPI
}

// LabelBiteship — URL PDF label resmi Biteship untuk pesanan yang kurirnya
// dipesan lewat Biteship (6 Des 2026). Dipakai panel toko online dan tab
// Pesanan Online di kasir; di kasir service-nya sudah DiCabang, jadi cakupan()
// membatasi ke pesanan cabang itu.
//
// Pesanan tanpa biteship_order_id (resi diketik manual, atau ambil di toko)
// tidak punya label Biteship: FE memakai label toko untuk itu.
func (s *EcomAdminOrdersService) LabelBiteship(orderID string) (string, *dto.ApiError) {
	if !s.labelBiteshipAktif() {
		return "", &dto.ApiError{StatusCode: fiber.ErrNotFound,
			Message: "Label otomatis Biteship belum diaktifkan (butuh paket Biteship Grow). Cetak label toko."}
	}
	var order entity.Order
	if err := s.cakupan(s.DB.Where("orders.id = ? AND orders.order_source IN ('ecom','home') AND orders.deleted_at IS NULL", orderID)).
		First(&order).Error; err != nil {
		return "", &dto.ApiError{StatusCode: fiber.ErrNotFound, Message: "Pesanan tidak ditemukan"}
	}
	if order.BiteshipOrderID == nil || *order.BiteshipOrderID == "" {
		return "", &dto.ApiError{StatusCode: fiber.ErrBadRequest,
			Message: "Kurir pesanan ini tidak dipesan lewat Biteship. Pakai label toko."}
	}

	url, err := s.shippingClient(TempatDariOrderSource(order.OrderSource)).GetShippingLabel(*order.BiteshipOrderID)
	switch {
	case err == nil:
		return url, nil
	case errors.Is(err, biteship.ErrLabelPaket):
		return "", &dto.ApiError{StatusCode: fiber.ErrUnprocessableEntity,
			Message: "Paket Biteship toko belum mendukung label otomatis (butuh paket Grow). Unduh dari dasbor Biteship, atau cetak label toko."}
	case errors.Is(err, biteship.ErrLabelSedangDibuat):
		return "", &dto.ApiError{StatusCode: fiber.ErrServiceUnavailable,
			Message: "Biteship sedang membuat labelnya. Coba lagi beberapa detik lagi."}
	case errors.Is(err, biteship.ErrLabelOrderTakAda):
		return "", &dto.ApiError{StatusCode: fiber.ErrBadGateway,
			Message: "Order tidak ditemukan di Biteship. Cetak label toko, atau cek di dasbor Biteship."}
	}
	s.Log.Error().Err(err).Str("order_id", orderID).Msg("LabelBiteship gagal")
	return "", &dto.ApiError{StatusCode: fiber.ErrBadGateway, Message: "Gagal mengambil label dari Biteship. Coba lagi, atau cetak label toko."}
}
