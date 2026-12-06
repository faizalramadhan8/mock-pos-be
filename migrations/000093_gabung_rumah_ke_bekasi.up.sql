-- Toko online rumah (cabang Cilangkap, "Tobaku Kaya Bersama") digabung ke
-- Bekasi (keputusan 6 Des 2026). Tidak ada cabang online terpisah lagi;
-- cabang baru dibuka dari Pengaturan → Cabang kalau nanti dibutuhkan.
--
-- Produk rumah sudah ditandai online_only = 1 oleh 000092: setelah digabung
-- mereka milik Bekasi tapi tetap khusus online (tidak tampil di kasir).
--
-- TIDAK ADA DATA YANG DIHAPUS:
--   * semua baris milik Cilangkap pindah ke Bekasi
--   * tanda tempat lama ikut diganti: location 'home' → 'store',
--     order_source 'home' → 'ecom' (pesanan online Bekasi)
--   * kategori/supplier yang 000087 salin untuk Cilangkap dan punya
--     kembaran bernama sama di Bekasi: produk/riwayatnya kembali memakai
--     milik Bekasi, salinannya ditandai terhapus (soft delete)
--   * baris ecom_settings 'home' dibiarkan (cadangan) tapi tidak tayang
--   * hanya baris cabang Cilangkap di tabel branches yang dihapus
--
-- Aman dijalankan ulang: kalau Cilangkap sudah tidak ada, @cilangkap NULL
-- dan semua pemindahan cabang tidak mengenai apa pun.
--
-- Setiap UPDATE mempertahankan updated_at (lihat CLAUDE.md).

SET @bekasi    = (SELECT id FROM branches WHERE legacy_location = 'store');
SET @cilangkap = (SELECT id FROM branches WHERE legacy_location = 'home');

-- ─── 1. Kategori: salinan Cilangkap → kembaran Bekasi ───────────────────
CREATE TEMPORARY TABLE _kat (lama VARCHAR(36) PRIMARY KEY, baru VARCHAR(36) NOT NULL);
INSERT INTO _kat (lama, baru)
SELECT c.id,
       (SELECT b.id FROM categories b
         WHERE b.branch_id = @bekasi AND b.name = c.name
         ORDER BY b.deleted_at IS NULL DESC, b.created_at LIMIT 1)
FROM categories c
WHERE c.branch_id = @cilangkap
  AND EXISTS (SELECT 1 FROM categories b WHERE b.branch_id = @bekasi AND b.name = c.name);

UPDATE products p JOIN _kat k ON k.lama = p.category_id
SET p.category_id = k.baru, p.updated_at = p.updated_at;
UPDATE categories c JOIN _kat k ON k.lama = c.id
SET c.deleted_at = COALESCE(c.deleted_at, NOW()), c.updated_at = c.updated_at;
UPDATE categories SET branch_id = @bekasi, categories.updated_at = categories.updated_at WHERE branch_id = @cilangkap;
DROP TEMPORARY TABLE _kat;

-- ─── 2. Supplier: sama, termasuk riwayat barang masuk dan faktur ─────────
CREATE TEMPORARY TABLE _sup (lama VARCHAR(36) PRIMARY KEY, baru VARCHAR(36) NOT NULL);
INSERT INTO _sup (lama, baru)
SELECT s.id,
       (SELECT b.id FROM suppliers b
         WHERE b.branch_id = @bekasi AND b.name = s.name
         ORDER BY b.deleted_at IS NULL DESC, b.created_at LIMIT 1)
FROM suppliers s
WHERE s.branch_id = @cilangkap
  AND EXISTS (SELECT 1 FROM suppliers b WHERE b.branch_id = @bekasi AND b.name = s.name);

UPDATE products p JOIN _sup k ON k.lama = p.supplier_id
SET p.supplier_id = k.baru, p.updated_at = p.updated_at;
UPDATE stock_movements m JOIN _sup k ON k.lama = m.supplier_id
SET m.supplier_id = k.baru, m.updated_at = m.updated_at;
UPDATE purchase_invoices i JOIN _sup k ON k.lama = i.supplier_id
SET i.supplier_id = k.baru, i.updated_at = i.updated_at;
UPDATE suppliers s JOIN _sup k ON k.lama = s.id
SET s.deleted_at = COALESCE(s.deleted_at, NOW()), s.updated_at = s.updated_at;
UPDATE suppliers SET branch_id = @bekasi, suppliers.updated_at = suppliers.updated_at WHERE branch_id = @cilangkap;
DROP TEMPORARY TABLE _sup;

-- ─── 3. Semua baris milik Cilangkap → Bekasi ────────────────────────────
-- products: UNIQUE(branch_id, sku). Sebelum 000087 SKU unik di seluruh
-- database, jadi tidak ada SKU yang bentrok. Kalau tetap bentrok (produk
-- dibuat di sela deploy), migrasi BERHENTI di sini. Langkah 1-2 sudah
-- terpakai, tapi berkas ini aman dijalankan ulang: perbaiki SKU gandanya
-- lalu jalankan lagi dari awal.
UPDATE products          SET branch_id = @bekasi, products.updated_at = products.updated_at WHERE branch_id = @cilangkap;
UPDATE stock_movements   SET branch_id = @bekasi, stock_movements.updated_at = stock_movements.updated_at WHERE branch_id = @cilangkap;
UPDATE orders            SET branch_id = @bekasi, orders.updated_at = orders.updated_at WHERE branch_id = @cilangkap;
UPDATE bank_accounts     SET branch_id = @bekasi WHERE branch_id = @cilangkap;
UPDATE ecom_vouchers     SET branch_id = @bekasi, ecom_vouchers.updated_at = ecom_vouchers.updated_at WHERE branch_id = @cilangkap;
UPDATE members           SET branch_id = @bekasi, members.updated_at = members.updated_at WHERE branch_id = @cilangkap;
UPDATE users             SET branch_id = @bekasi, users.updated_at = users.updated_at WHERE branch_id = @cilangkap;
UPDATE purchase_invoices SET branch_id = @bekasi, purchase_invoices.updated_at = purchase_invoices.updated_at WHERE branch_id = @cilangkap;
UPDATE cash_sessions     SET branch_id = @bekasi, cash_sessions.updated_at = cash_sessions.updated_at WHERE branch_id = @cilangkap;
UPDATE redeemable_items  SET branch_id = @bekasi, redeemable_items.updated_at = redeemable_items.updated_at WHERE branch_id = @cilangkap;
UPDATE expenses          SET branch_id = @bekasi, expenses.updated_at = expenses.updated_at WHERE branch_id = @cilangkap;
UPDATE cashbook_opening_balances SET branch_id = @bekasi, cashbook_opening_balances.updated_at = cashbook_opening_balances.updated_at WHERE branch_id = @cilangkap;
UPDATE capital_injections SET branch_id = @bekasi, capital_injections.updated_at = capital_injections.updated_at WHERE branch_id = @cilangkap;

-- ─── 4. Tanda tempat lama: rumah → Bekasi ───────────────────────────────
-- Toko online masih menyaring lewat location/order_source (sampai toko
-- online per cabang). Tanpa ini produk rumah tidak tampil di toko Bekasi.
UPDATE products        SET location = 'store', products.updated_at = products.updated_at WHERE location = 'home';
UPDATE stock_movements SET location = 'store', stock_movements.updated_at = stock_movements.updated_at WHERE location = 'home';
UPDATE bank_accounts   SET location = 'store' WHERE location = 'home';
UPDATE ecom_vouchers   SET location = 'store', ecom_vouchers.updated_at = ecom_vouchers.updated_at WHERE location = 'home';
UPDATE orders          SET order_source = 'ecom', orders.updated_at = orders.updated_at WHERE order_source = 'home';

-- Pengaturan toko online rumah: disimpan, tidak tayang.
UPDATE ecom_settings SET storefront_enabled = 0, ecom_settings.updated_at = ecom_settings.updated_at WHERE location = 'home';

-- Kategori penampung produk panel ("Toko Rumah", dibuat panel rumah) kini
-- milik Bekasi: namanya disesuaikan dengan isinya.
UPDATE categories SET name = 'Khusus Online', name_id = 'Khusus Online', categories.updated_at = categories.updated_at
WHERE name = 'Toko Rumah' AND branch_id = @bekasi AND deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM (SELECT id FROM categories WHERE name = 'Khusus Online' AND branch_id = @bekasi AND deleted_at IS NULL) x);

-- ─── 5. Hapus cabang Cilangkap ─────────────────────────────────────────
DELETE FROM branches WHERE id = @cilangkap;
