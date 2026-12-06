-- Gagal kalau dua cabang sudah memakai SKU yang sama (indeks uk_products_sku
-- global tidak bisa dipasang lagi). Disengaja: datanya yang melanggar.
-- Salinan kategori/supplier untuk Cilangkap TIDAK digabung balik: produk
-- rumah sudah menunjuknya. Yang dikembalikan hanya struktur kolom/indeks.
ALTER TABLE products DROP INDEX uk_products_branch_sku, ADD UNIQUE KEY uk_products_sku (sku);
ALTER TABLE products          MODIFY branch_id VARCHAR(36) NULL;
ALTER TABLE orders            MODIFY branch_id VARCHAR(36) NULL;
ALTER TABLE stock_movements   MODIFY branch_id VARCHAR(36) NULL;
ALTER TABLE members           MODIFY branch_id VARCHAR(36) NULL;
ALTER TABLE bank_accounts     MODIFY branch_id VARCHAR(36) NULL;
ALTER TABLE ecom_vouchers     MODIFY branch_id VARCHAR(36) NULL;
ALTER TABLE categories        DROP INDEX idx_categories_branch,        DROP COLUMN branch_id;
ALTER TABLE suppliers         DROP INDEX idx_suppliers_branch,         DROP COLUMN branch_id;
ALTER TABLE purchase_invoices DROP INDEX idx_purchase_invoices_branch, DROP COLUMN branch_id;
ALTER TABLE cash_sessions     DROP INDEX idx_cash_sessions_branch,     DROP COLUMN branch_id;
ALTER TABLE redeemable_items  DROP INDEX idx_redeemable_items_branch,  DROP COLUMN branch_id;
