-- Tahap 2b multi-cabang (5 Des 2026): semua data POS per cabang.
--
-- Keputusan 5 Des 2026: cabang baru mulai KOSONG. Produk, harga, supplier,
-- kategori, faktur, sesi kas, barang tebus poin — semuanya milik satu cabang.
--
-- WAJIB sebelum dijalankan di server: backup.
--   mysqldump ... pos_db products categories suppliers purchase_invoices \
--     cash_sessions redeemable_items orders stock_movements members \
--     bank_accounts ecom_vouchers > backup_pra_000087.sql
--
-- Hanya MENAMBAH dan MENYALIN; tidak ada baris yang dihapus. Satu-satunya
-- yang dibuang adalah indeks unik SKU global, diganti unik per cabang.

-- ─── 1. Kolom baru ───────────────────────────────────────────────────────
ALTER TABLE categories        ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_categories_branch (branch_id);
ALTER TABLE suppliers         ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_suppliers_branch (branch_id);
ALTER TABLE purchase_invoices ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_purchase_invoices_branch (branch_id);
ALTER TABLE cash_sessions     ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_cash_sessions_branch (branch_id);
ALTER TABLE redeemable_items  ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_redeemable_items_branch (branch_id);

SET @bekasi    = (SELECT id FROM branches WHERE legacy_location = 'store');
SET @cilangkap = (SELECT id FROM branches WHERE legacy_location = 'home');

-- ─── 2. Kategori + supplier yang dipakai DUA toko → dipecah ──────────────
-- Produk toko rumah memakai tabel kategori/supplier yang sama dengan POS.
-- Yang dipakai produk dua toko disalin untuk Cilangkap, lalu produk rumah
-- dialihkan ke salinannya. Yang hanya dipakai produk rumah langsung jadi
-- milik Cilangkap. Sisanya milik Bekasi.
CREATE TEMPORARY TABLE _kat_salin (lama VARCHAR(36) PRIMARY KEY, baru VARCHAR(36));
INSERT INTO _kat_salin (lama, baru)
SELECT c.id, UUID() FROM categories c
WHERE EXISTS (SELECT 1 FROM products p WHERE p.category_id = c.id AND p.location = 'home')
  AND EXISTS (SELECT 1 FROM products p WHERE p.category_id = c.id AND p.location <> 'home');
INSERT INTO categories (id, name, name_id, icon, color, created_at, updated_at, deleted_at, branch_id)
SELECT k.baru, c.name, c.name_id, c.icon, c.color, c.created_at, NOW(), c.deleted_at, @cilangkap
FROM categories c JOIN _kat_salin k ON k.lama = c.id;
UPDATE products p JOIN _kat_salin k ON k.lama = p.category_id
SET p.category_id = k.baru, p.updated_at = p.updated_at WHERE p.location = 'home';

UPDATE categories c SET c.branch_id = @cilangkap, c.updated_at = c.updated_at
WHERE c.branch_id IS NULL
  AND EXISTS (SELECT 1 FROM products p WHERE p.category_id = c.id AND p.location = 'home');
UPDATE categories SET branch_id = @bekasi, categories.updated_at = categories.updated_at WHERE branch_id IS NULL;

CREATE TEMPORARY TABLE _sup_salin (lama VARCHAR(36) PRIMARY KEY, baru VARCHAR(36));
INSERT INTO _sup_salin (lama, baru)
SELECT s.id, UUID() FROM suppliers s
WHERE (EXISTS (SELECT 1 FROM products p WHERE p.supplier_id = s.id AND p.location = 'home')
       -- Barang masuk Cilangkap yang mencatat supplier ini, walau produknya
       -- memakai supplier lain (temuan peninjau migrasi 5 Des 2026).
       OR EXISTS (SELECT 1 FROM stock_movements m WHERE m.supplier_id = s.id AND m.branch_id = @cilangkap))
  AND (EXISTS (SELECT 1 FROM products p WHERE p.supplier_id = s.id AND p.location <> 'home')
       OR EXISTS (SELECT 1 FROM purchase_invoices i WHERE i.supplier_id = s.id)
       -- Riwayat barang masuk Bekasi yang mencatat supplier ini. Tanpa
       -- syarat ini supplier-nya pindah utuh ke Cilangkap dan riwayat
       -- Bekasi menunjuk supplier cabang lain.
       OR EXISTS (SELECT 1 FROM stock_movements m WHERE m.supplier_id = s.id AND m.branch_id <> @cilangkap));
INSERT INTO suppliers (id, name, phone, email, address, created_at, updated_at, deleted_at, branch_id)
SELECT k.baru, s.name, s.phone, s.email, s.address, s.created_at, NOW(), s.deleted_at, @cilangkap
FROM suppliers s JOIN _sup_salin k ON k.lama = s.id;
UPDATE products p JOIN _sup_salin k ON k.lama = p.supplier_id
SET p.supplier_id = k.baru, p.updated_at = p.updated_at WHERE p.location = 'home';
UPDATE stock_movements m JOIN _sup_salin k ON k.lama = m.supplier_id
SET m.supplier_id = k.baru, m.updated_at = m.updated_at WHERE m.branch_id = @cilangkap;

UPDATE suppliers s SET s.branch_id = @cilangkap, s.updated_at = s.updated_at
WHERE s.branch_id IS NULL
  AND (EXISTS (SELECT 1 FROM products p WHERE p.supplier_id = s.id AND p.location = 'home')
       OR EXISTS (SELECT 1 FROM stock_movements m WHERE m.supplier_id = s.id AND m.branch_id = @cilangkap));
UPDATE suppliers SET branch_id = @bekasi, suppliers.updated_at = suppliers.updated_at WHERE branch_id IS NULL;

DROP TEMPORARY TABLE _kat_salin;
DROP TEMPORARY TABLE _sup_salin;

-- ─── 3. Data yang hanya ada di POS → Bekasi ─────────────────────────────
UPDATE purchase_invoices SET branch_id = @bekasi, purchase_invoices.updated_at = purchase_invoices.updated_at WHERE branch_id IS NULL;
UPDATE cash_sessions     SET branch_id = @bekasi, cash_sessions.updated_at = cash_sessions.updated_at WHERE branch_id IS NULL;
UPDATE redeemable_items  SET branch_id = @bekasi, redeemable_items.updated_at = redeemable_items.updated_at WHERE branch_id IS NULL;

-- ─── 4. Jaring pengaman 000086 (baris yang masuk di sela deploy) ─────────
UPDATE products p        JOIN branches b ON b.legacy_location = IF(p.location = 'home', 'home', 'store') SET p.branch_id = b.id, p.updated_at = p.updated_at WHERE p.branch_id IS NULL;
UPDATE stock_movements m JOIN branches b ON b.legacy_location = IF(m.location = 'home', 'home', 'store') SET m.branch_id = b.id, m.updated_at = m.updated_at WHERE m.branch_id IS NULL;
UPDATE bank_accounts a   JOIN branches b ON b.legacy_location = IF(a.location = 'home', 'home', 'store') SET a.branch_id = b.id WHERE a.branch_id IS NULL;
UPDATE ecom_vouchers v   JOIN branches b ON b.legacy_location = IF(v.location = 'home', 'home', 'store') SET v.branch_id = b.id, v.updated_at = v.updated_at WHERE v.branch_id IS NULL;
UPDATE orders o JOIN branches b
  ON b.legacy_location = CASE WHEN o.order_source = 'home' THEN 'home' ELSE 'store' END
SET o.branch_id = b.id, o.updated_at = o.updated_at WHERE o.branch_id IS NULL;
UPDATE members SET branch_id = @bekasi, members.updated_at = members.updated_at WHERE branch_id IS NULL;

-- ─── 5. NOT NULL — query lupa cabang gagal keras saat menulis ────────────
ALTER TABLE products          MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE orders            MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE stock_movements   MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE members           MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE bank_accounts     MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE ecom_vouchers     MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE categories        MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE suppliers         MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE purchase_invoices MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE cash_sessions     MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE redeemable_items  MODIFY branch_id VARCHAR(36) NOT NULL;

-- ─── 5b. HP staf kosong → NULL ────────────────────────────────────────
-- users.phone unik; string kosong ikut dihitung, jadi hanya SATU akun tanpa
-- HP yang bisa ada. Staf tanpa HP berikutnya selalu gagal dibuat.
UPDATE users SET phone = NULL, users.updated_at = users.updated_at WHERE phone = '';

-- ─── 6. SKU unik PER CABANG ─────────────────────────────────────────────
-- Barcode pabrik sama di toko mana pun, dan SKU yang sama boleh dipakai dua
-- cabang. Barcode memang tidak pernah unik (idx_products_barcode biasa).
ALTER TABLE products DROP INDEX uk_products_sku, ADD UNIQUE KEY uk_products_branch_sku (branch_id, sku);
