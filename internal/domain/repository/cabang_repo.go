package repository

// DiCabang untuk setiap repository data per cabang (Tahap 2b). Lihat
// cabang.go. Salinan ini dibuat per permintaan; repository aslinya (tanpa
// cabang) tetap dipakai jalur yang belum dipindah (cron, toko online).

func (r *MemberRepository) DiCabang(id string) *MemberRepository {
	return &MemberRepository{DB: diCabang(r.DB, "members", id)}
}

func (r *CategoryRepository) DiCabang(id string) *CategoryRepository {
	return &CategoryRepository{DB: diCabang(r.DB, "categories", id)}
}

func (r *SupplierRepository) DiCabang(id string) *SupplierRepository {
	return &SupplierRepository{DB: diCabang(r.DB, "suppliers", id)}
}

func (r *RedeemableItemRepository) DiCabang(id string) *RedeemableItemRepository {
	return &RedeemableItemRepository{DB: diCabang(r.DB, "redeemable_items", id)}
}

func (r *PurchaseInvoiceRepository) DiCabang(id string) *PurchaseInvoiceRepository {
	return &PurchaseInvoiceRepository{DB: diCabang(r.DB, "purchase_invoices", id)}
}

func (r *OrderRepository) DiCabang(id string) *OrderRepository {
	return &OrderRepository{DB: diCabang(r.DB, "orders", id)}
}

func (r *CashSessionRepository) DiCabang(id string) *CashSessionRepository {
	return &CashSessionRepository{DB: diCabang(r.DB, "cash_sessions", id)}
}

func (r *StockMovementRepository) DiCabang(id string) *StockMovementRepository {
	return &StockMovementRepository{DB: diCabang(r.DB, "stock_movements", id), Online: "sembunyi"}
}

// StockBatchRepository — batch tidak punya branch_id; miliknya ditentukan
// produknya.
func (r *StockBatchRepository) DiCabang(id string) *StockBatchRepository {
	return &StockBatchRepository{DB: diCabangLewat(r.DB,
		"stock_batches.product_id IN (SELECT id FROM products WHERE branch_id = ?)", id)}
}

// RefundRepository — refund milik cabang pesanannya.
func (r *RefundRepository) DiCabang(id string) *RefundRepository {
	return &RefundRepository{DB: diCabangLewat(r.DB,
		"refunds.order_id IN (SELECT id FROM orders WHERE branch_id = ?)", id)}
}

// MemberPointMovementRepository — riwayat poin milik cabang membernya.
func (r *MemberPointMovementRepository) DiCabang(id string) *MemberPointMovementRepository {
	return &MemberPointMovementRepository{DB: diCabangLewat(r.DB,
		"member_point_movements.member_id IN (SELECT id FROM members WHERE branch_id = ?)", id)}
}

func (r *ExpenseRepository) DiCabang(id string) *ExpenseRepository {
	return &ExpenseRepository{DB: diCabang(r.DB, "expenses", id), Kategori: r.Kategori}
}

func (r *CashbookRepository) DiCabang(id string) *CashbookRepository {
	return &CashbookRepository{DB: diCabang(r.DB, "cashbook_opening_balances", id)}
}

func (r *CapitalInjectionRepository) DiCabang(id string) *CapitalInjectionRepository {
	return &CapitalInjectionRepository{DB: diCabang(r.DB, "capital_injections", id)}
}
