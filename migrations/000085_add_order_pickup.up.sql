-- Ambil di toko (2 Des 2026).
--
-- `fulfillment`: 'delivery' (dikirim kurir, perilaku lama) atau 'pickup'
-- (customer mengambil sendiri di toko). Semua pesanan lama = delivery.
--
-- Pesanan pickup tidak punya alamat, kurir, ongkir, maupun resi. Alurnya:
--   pending_payment → paid → processing → ready_pickup → completed
-- `pickup_ready_at` dicatat saat admin menandai "Siap diambil", supaya
-- terlihat berapa lama barang menunggu di toko.
ALTER TABLE orders
  ADD COLUMN fulfillment VARCHAR(10) NOT NULL DEFAULT 'delivery' AFTER shipping_cost,
  ADD COLUMN pickup_ready_at DATETIME NULL AFTER fulfillment;
