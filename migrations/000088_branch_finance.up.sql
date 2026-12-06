-- Tahap 4 multi-cabang (5 Des 2026): pembukuan per cabang.
--
-- Pengeluaran, saldo awal kas bulanan, dan modal/prive milik satu cabang.
-- Semua data yang ada = Bekasi (satu-satunya cabang yang pernah mencatat).
-- Kategori pengeluaran (Listrik, Plastik, dst.) tetap dipakai bersama:
-- isinya hanya nama jenis biaya.
--
-- WAJIB backup sebelum dijalankan di server:
--   mysqldump ... pos_db expenses cashbook_opening_balances capital_injections > backup_pra_000088.sql
SET @bekasi = (SELECT id FROM branches WHERE legacy_location = 'store');

ALTER TABLE expenses                  ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_expenses_branch (branch_id);
ALTER TABLE cashbook_opening_balances ADD COLUMN branch_id VARCHAR(36) NULL;
ALTER TABLE capital_injections        ADD COLUMN branch_id VARCHAR(36) NULL, ADD INDEX idx_capital_injections_branch (branch_id);

UPDATE expenses                  SET branch_id = @bekasi, expenses.updated_at = expenses.updated_at WHERE branch_id IS NULL;
UPDATE cashbook_opening_balances SET branch_id = @bekasi, cashbook_opening_balances.updated_at = cashbook_opening_balances.updated_at WHERE branch_id IS NULL;
UPDATE capital_injections        SET branch_id = @bekasi, capital_injections.updated_at = capital_injections.updated_at WHERE branch_id IS NULL;

ALTER TABLE expenses                  MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE cashbook_opening_balances MODIFY branch_id VARCHAR(36) NOT NULL;
ALTER TABLE capital_injections        MODIFY branch_id VARCHAR(36) NOT NULL;

-- Saldo awal: satu baris per CABANG per bulan (dulu satu per bulan).
ALTER TABLE cashbook_opening_balances DROP INDEX uq_year_month,
  ADD UNIQUE KEY uq_branch_year_month (branch_id, year, month);
