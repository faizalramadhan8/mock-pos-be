package repository

import (
	"strings"
	"testing"

	"github.com/faizalramadhan/pos-be/internal/domain/entity"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// DryRun: tidak butuh database, cukup memeriksa SQL yang dihasilkan.
func dbKering(t *testing.T) *gorm.DB {
	db, err := gorm.Open(mysql.New(mysql.Config{SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

type produkUji struct {
	ID       string
	BranchID string
	Stock    int
}

func (produkUji) TableName() string { return "products" }

func TestDiCabangMenyaring(t *testing.T) {
	db := dbKering(t)
	q := diCabang(db, "products", "cab-1")
	stmt := q.Find(&[]produkUji{}).Statement
	if got := stmt.SQL.String(); got != "SELECT * FROM `products` WHERE products.branch_id = ?" {
		t.Fatalf("SQL: %s", got)
	}
	// Pemakaian kedua tidak mewarisi kondisi pemakaian pertama.
	stmt2 := q.Where("id = ?", "x").Find(&[]produkUji{}).Statement
	if got := stmt2.SQL.String(); got != "SELECT * FROM `products` WHERE products.branch_id = ? AND id = ?" {
		t.Fatalf("SQL kedua: %s", got)
	}
	stmt3 := q.Find(&[]produkUji{}).Statement
	if got := stmt3.SQL.String(); got != "SELECT * FROM `products` WHERE products.branch_id = ?" {
		t.Fatalf("kondisi menumpuk: %s", got)
	}
}

func TestDiCabangKosongGagal(t *testing.T) {
	db := dbKering(t)
	if err := diCabang(db, "products", "").Find(&[]produkUji{}).Error; err == nil {
		t.Fatal("query tanpa cabang harus gagal")
	}
}

func TestDiCabangUpdateTersaring(t *testing.T) {
	db := dbKering(t)
	res := diCabang(db, "products", "cab-1").Model(&produkUji{}).Where("id = ?", "p1").
		Update("stock", 5)
	if res.Error != nil {
		t.Fatal(res.Error)
	}
	stmt := res.Statement
	if got := stmt.SQL.String(); got != "UPDATE `products` SET `stock`=? WHERE products.branch_id = ? AND id = ?" {
		t.Fatalf("SQL: %s", got)
	}
}

// Update produk lewat repository tersaring: tetap tersaring cabang dan
// tidak menulis stock/branch_id.
//
// Yang TIDAK bisa diuji di sini: cadangan INSERT ... ON DUPLICATE KEY yang
// dijalankan Save saat UPDATE mengenai 0 baris. GORM melewatinya dalam
// DryRun. Yang mematikannya adalah Select("*") di repository
// (gorm finisher_api.go: fallback hanya kalau Statement.Selects kosong).
func TestUpdateProdukTanpaCadanganInsert(t *testing.T) {
	r := &ProductRepository{DB: diCabang(dbKering(t), "products", "cab-1")}
	var sql string
	r.DB = r.DB.Session(&gorm.Session{})
	r.DB.Callback().Update().After("gorm:update").Register("tangkap", func(d *gorm.DB) { sql = d.Statement.SQL.String() })
	r.DB.Callback().Create().After("gorm:create").Register("tangkap_insert", func(d *gorm.DB) {
		t.Fatalf("Save jatuh ke INSERT: %s", d.Statement.SQL.String())
	})
	_ = r.Update(&entity.Product{ID: "p1", Name: "x", Stock: 99})
	if !strings.HasPrefix(sql, "UPDATE `products` SET") || !strings.Contains(sql, "products.branch_id = ?") {
		t.Fatalf("SQL: %s", sql)
	}
	if strings.Contains(sql, "`stock`=") || strings.Contains(sql, "`branch_id`=") {
		t.Fatalf("stock/branch_id ikut ditulis: %s", sql)
	}
}
