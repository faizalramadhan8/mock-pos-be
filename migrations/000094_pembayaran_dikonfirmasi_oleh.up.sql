-- Siapa yang menandai pesanan online lunas (6 Des 2026).
--
-- Sejak kasir boleh mengonfirmasi transfer pesanan online dari aplikasi
-- kasir, konfirmasi pembayaran tidak lagi selalu dilakukan Bu Santi. Bukti
-- transfer gampang dipalsukan, jadi kalau ada yang lolos harus jelas siapa
-- yang mengonfirmasinya. NULL = lunas otomatis dari Midtrans, atau pesanan
-- yang dikonfirmasi sebelum kolom ini ada.
ALTER TABLE orders
  ADD COLUMN payment_confirmed_by VARCHAR(36) NULL AFTER payment_paid_at;
