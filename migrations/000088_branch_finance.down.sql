-- Gagal kalau dua cabang sudah mengisi saldo awal kas di bulan yang sama
-- (indeks uq_year_month global). Disengaja: datanya yang melanggar.
ALTER TABLE cashbook_opening_balances DROP INDEX uq_branch_year_month, ADD UNIQUE KEY uq_year_month (year, month);
ALTER TABLE expenses                  DROP INDEX idx_expenses_branch, DROP COLUMN branch_id;
ALTER TABLE cashbook_opening_balances DROP COLUMN branch_id;
ALTER TABLE capital_injections        DROP INDEX idx_capital_injections_branch, DROP COLUMN branch_id;
