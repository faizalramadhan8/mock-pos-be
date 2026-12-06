-- branch_id tidak boleh string kosong (5 Des 2026, temuan peninjau migrasi).
-- Kolom NOT NULL menerima '' tanpa protes, dan baris ber-branch_id '' tidak
-- terlihat di cabang mana pun: tersimpan tapi hilang dari layar. CHECK
-- (MySQL 8.0.16+) membuat kesalahan itu gagal keras saat ditulis.
-- NULL tetap boleh di kolom yang NULL-able (users: superadmin & customer).
--
-- Gagal kalau sudah ada baris ''. Periksa dulu (runbook langkah 3).
ALTER TABLE bank_accounts ADD CONSTRAINT chk_bank_accounts_branch CHECK (branch_id <> '');
ALTER TABLE capital_injections ADD CONSTRAINT chk_capital_injections_branch CHECK (branch_id <> '');
ALTER TABLE cash_sessions ADD CONSTRAINT chk_cash_sessions_branch CHECK (branch_id <> '');
ALTER TABLE cashbook_opening_balances ADD CONSTRAINT chk_cashbook_opening_balances_branch CHECK (branch_id <> '');
ALTER TABLE categories ADD CONSTRAINT chk_categories_branch CHECK (branch_id <> '');
ALTER TABLE ecom_vouchers ADD CONSTRAINT chk_ecom_vouchers_branch CHECK (branch_id <> '');
ALTER TABLE expenses ADD CONSTRAINT chk_expenses_branch CHECK (branch_id <> '');
ALTER TABLE members ADD CONSTRAINT chk_members_branch CHECK (branch_id <> '');
ALTER TABLE orders ADD CONSTRAINT chk_orders_branch CHECK (branch_id <> '');
ALTER TABLE products ADD CONSTRAINT chk_products_branch CHECK (branch_id <> '');
ALTER TABLE purchase_invoices ADD CONSTRAINT chk_purchase_invoices_branch CHECK (branch_id <> '');
ALTER TABLE redeemable_items ADD CONSTRAINT chk_redeemable_items_branch CHECK (branch_id <> '');
ALTER TABLE stock_movements ADD CONSTRAINT chk_stock_movements_branch CHECK (branch_id <> '');
ALTER TABLE suppliers ADD CONSTRAINT chk_suppliers_branch CHECK (branch_id <> '');
ALTER TABLE users ADD CONSTRAINT chk_users_branch CHECK (branch_id <> '');
