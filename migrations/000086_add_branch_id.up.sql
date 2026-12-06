-- Tahap 2a multi-cabang (2 Des 2026): branch_id di samping `location`.
--
-- HANYA MENAMBAH. Tidak ada kolom maupun baris yang dihapus. `location` dan
-- `order_source` tetap ada dan tetap dipakai kode sampai Tahap 2b; branch_id
-- diisi dari keduanya, dan baris baru diisi otomatis oleh hook BeforeCreate
-- di entity (lihat entity/cabang.go).
--
-- WAJIB sebelum dijalankan di server: backup tabel yang disentuh.
--   mysqldump ... pos_db users products orders stock_movements bank_accounts
--             ecom_vouchers members > backup_pra_000086.sql
--
-- Pemetaan (lihat legacy_location di 000084):
--   location 'store' / order_source 'pos','ecom'  → Bekasi
--   location 'home'  / order_source 'home'        → Cilangkap
--   members                                        → Bekasi (semuanya member kasir)
--   users admin/staff/cashier                      → Bekasi (satu-satunya cabang
--                                                     bertoko fisik)
--   users superadmin / user / ecom_*               → NULL (semua cabang / customer)
--
-- Kolom dibiarkan NULL-able di tahap ini. NOT NULL menyusul di 2b, setelah
-- angka per cabang terbukti cocok dengan angka per location.

ALTER TABLE users           ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_users_branch (branch_id);
ALTER TABLE products        ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_products_branch (branch_id);
ALTER TABLE orders          ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_orders_branch (branch_id);
ALTER TABLE stock_movements ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_stock_movements_branch (branch_id);
ALTER TABLE bank_accounts   ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_bank_accounts_branch (branch_id);
ALTER TABLE ecom_vouchers   ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_ecom_vouchers_branch (branch_id);
ALTER TABLE members         ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_members_branch (branch_id);

-- Satu-satunya FK: users. Karyawan yang menunjuk cabang yang tidak ada
-- berarti kasir yang tidak bisa membuka kasir mana pun. Tabel data besar
-- sengaja tanpa FK supaya insert penjualan tidak bertambah satu lookup.
ALTER TABLE users ADD CONSTRAINT fk_users_branch FOREIGN KEY (branch_id) REFERENCES branches(id);

-- Nilai location selain 'home' (termasuk kosong atau nilai asing dari data
-- lama) = Bekasi, sama dengan perilaku aplikasi (TempatSah hanya mengenal
-- 'home' sebagai rumah). JOIN langsung ke location akan meninggalkan baris
-- itu NULL dan 000087 (NOT NULL) gagal di tengah jalan.
UPDATE products p      JOIN branches b ON b.legacy_location = IF(p.location = 'home', 'home', 'store') SET p.branch_id = b.id, p.updated_at = p.updated_at WHERE p.branch_id IS NULL;
UPDATE bank_accounts a JOIN branches b ON b.legacy_location = IF(a.location = 'home', 'home', 'store') SET a.branch_id = b.id WHERE a.branch_id IS NULL;
UPDATE ecom_vouchers v JOIN branches b ON b.legacy_location = IF(v.location = 'home', 'home', 'store') SET v.branch_id = b.id, v.updated_at = v.updated_at WHERE v.branch_id IS NULL;
-- Pergerakan stok mengikuti PRODUKNYA, bukan kolom location-nya sendiri:
-- empat pencatatan lama mematok location 'home' untuk barang Bekasi
-- (lihat CLAUDE.md "Tiga bug lama"), jadi location di movement tidak bisa
-- dipercaya. Cabang produk = rak tempat stoknya benar-benar bergerak.
UPDATE stock_movements m JOIN products p ON p.id = m.product_id SET m.branch_id = p.branch_id, m.updated_at = m.updated_at WHERE m.branch_id IS NULL;
UPDATE stock_movements m JOIN branches b ON b.legacy_location = IF(m.location = 'home', 'home', 'store') SET m.branch_id = b.id, m.updated_at = m.updated_at WHERE m.branch_id IS NULL;

UPDATE orders o JOIN branches b
  ON b.legacy_location = CASE WHEN o.order_source = 'home' THEN 'home' ELSE 'store' END
SET o.branch_id = b.id, o.updated_at = o.updated_at WHERE o.branch_id IS NULL;

UPDATE members m JOIN branches b ON b.legacy_location = 'store' SET m.branch_id = b.id, m.updated_at = m.updated_at WHERE m.branch_id IS NULL;

UPDATE users u JOIN branches b ON b.legacy_location = 'store'
SET u.branch_id = b.id, u.updated_at = u.updated_at
WHERE u.branch_id IS NULL AND u.role IN ('admin', 'staff', 'cashier');
