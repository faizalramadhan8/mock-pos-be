package usecase

import (
	"strings"
	"testing"

	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestWewenangKasirPesananOnline(t *testing.T) {
	kasus := []struct {
		nama     string
		role     string
		pickup   bool
		bukti    bool
		status   string
		bolehnya bool
	}{
		{"kasir konfirmasi dengan bukti", "cashier", false, true, "paid", true},
		{"kasir konfirmasi tanpa bukti", "cashier", false, false, "paid", false},
		{"staf konfirmasi tanpa bukti", "staff", true, false, "paid", false},
		{"admin konfirmasi tanpa bukti", "admin", false, false, "paid", true},
		{"kasir kemas", "cashier", false, false, "processing", true},
		{"kasir siap diambil", "cashier", true, false, "ready_pickup", true},
		{"kasir sudah diambil", "cashier", true, false, "completed", true},
		{"kasir selesaikan pesanan kirim", "cashier", false, false, "completed", false},
		{"kasir batalkan", "cashier", true, true, "cancelled", false},
		{"kasir tandai sampai", "cashier", false, false, "delivered", false},
		{"admin batalkan", "admin", true, true, "cancelled", true},
		{"superadmin batalkan", "superadmin", false, false, "cancelled", true},
	}
	for _, k := range kasus {
		fail := cekWewenangKasir(k.role, k.pickup, k.bukti, k.status)
		if (fail == nil) != k.bolehnya {
			t.Errorf("%s: boleh=%v, diharapkan %v (%v)", k.nama, fail == nil, k.bolehnya, fail)
		}
	}
}

func dbKeringUsecase(t *testing.T) *gorm.DB {
	db, err := gorm.Open(mysql.New(mysql.Config{SkipInitializeWithVersion: true}),
		&gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// Pesanan cabang lain tidak boleh terlihat dari kasir, dan id cabang kosong
// tidak boleh berarti "semua cabang".
func TestPesananOnlineDisaringCabang(t *testing.T) {
	db := dbKeringUsecase(t)
	svc := &EcomAdminOrdersService{DB: db}

	sql := func(s *EcomAdminOrdersService) string {
		st := s.cakupan(db.Model(&entity.Order{})).Where("id = ?", "x").Find(&[]entity.Order{}).Statement
		return st.SQL.String()
	}
	if strings.Contains(sql(svc), "branch_id") {
		t.Fatal("panel tanpa cabang tidak boleh disaring cabang")
	}
	if got := sql(svc.DiCabang("cab-1")); !strings.Contains(got, "orders.branch_id = ?") {
		t.Fatalf("tidak disaring cabang: %s", got)
	}
	kosong := svc.DiCabang("")
	if kosong.Cabang == "" {
		t.Fatal("id cabang kosong harus gagal tertutup, bukan melihat semua cabang")
	}
	if svc.Cabang != "" {
		t.Fatal("DiCabang tidak boleh mengubah service asal")
	}
}

func TestKelompokStatusKasir(t *testing.T) {
	db := dbKeringUsecase(t)
	q := func(status string) string {
		return saringKelompokStatus(db.Model(&entity.Order{}), status).Find(&[]entity.Order{}).Statement.SQL.String()
	}
	if got := q(KelompokPerluKonfirmasi); !strings.Contains(got, "payment_proof <> ''") || !strings.Contains(got, "pending_payment") {
		t.Fatalf("perlu_konfirmasi salah: %s", got)
	}
	if got := q(KelompokDikemas); !strings.Contains(got, "ecom_status IN") {
		t.Fatalf("dikemas salah: %s", got)
	}
	if got := q("ready_pickup"); !strings.Contains(got, "ecom_status = ?") {
		t.Fatalf("status tunggal salah: %s", got)
	}
}

func TestRingkasNominal(t *testing.T) {
	for in, want := range map[float64]string{0: "Rp 0", 999: "Rp 999", 125000: "Rp 125.000", 1234567: "Rp 1.234.567"} {
		if got := ringkasNominal(in); got != want {
			t.Errorf("%v: %s, diharapkan %s", in, got, want)
		}
	}
}
