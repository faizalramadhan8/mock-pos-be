ALTER TABLE users DROP FOREIGN KEY fk_users_branch;
ALTER TABLE users           DROP INDEX idx_users_branch,           DROP COLUMN branch_id;
ALTER TABLE products        DROP INDEX idx_products_branch,        DROP COLUMN branch_id;
ALTER TABLE orders          DROP INDEX idx_orders_branch,          DROP COLUMN branch_id;
ALTER TABLE stock_movements DROP INDEX idx_stock_movements_branch, DROP COLUMN branch_id;
ALTER TABLE bank_accounts   DROP INDEX idx_bank_accounts_branch,   DROP COLUMN branch_id;
ALTER TABLE ecom_vouchers   DROP INDEX idx_ecom_vouchers_branch,   DROP COLUMN branch_id;
ALTER TABLE members         DROP INDEX idx_members_branch,         DROP COLUMN branch_id;
