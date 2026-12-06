-- Produk khusus online (6 Des 2026). Dijalankan SEBELUM 000093 menggabungkan
-- toko rumah ke Bekasi: penanda 'home' dipakai di sini untuk terakhir kali.
--
-- Fai 6 Des 2026: produk toko online rumah yang digabung ke Bekasi tetap
-- KHUSUS ONLINE. Barangnya ada di rumah, bukan di rak Bekasi, jadi tidak
-- boleh tampil atau terjual di kasir, dan stoknya bukan stok rak toko.
--
-- online_only = 1: tampil di toko online Bekasi, dikelola dari panel toko
-- online; TIDAK tampil di daftar produk kasir, pencarian, scan barcode,
-- stok tipis, maupun hitungan produk kasir, dan transaksi kasir menolaknya.
ALTER TABLE products ADD COLUMN online_only TINYINT(1) NOT NULL DEFAULT 0 AFTER location;
UPDATE products SET online_only = 1, products.updated_at = products.updated_at WHERE location = 'home';
