package usecase

import (
	"strings"
	"testing"

	"github.com/faizalramadhan/pos-be/internal/domain/entity"
)

func TestBolehDijualOnline(t *testing.T) {
	nol, lima := 0.0, 5000.0
	dasar := func() entity.Product {
		return entity.Product{IsActive: true, EcomIsAvailable: true, OnlineOnly: true, SellingPrice: 10000}
	}
	kasus := []struct {
		nama string
		ubah func(*entity.Product)
		mau  bool
	}{
		{"produk khusus online berharga", func(p *entity.Product) {}, true},
		{"produk kasir (online_only=0)", func(p *entity.Product) { p.OnlineOnly = false }, false},
		{"tidak dicentang tampil", func(p *entity.Product) { p.EcomIsAvailable = false }, false},
		{"nonaktif", func(p *entity.Product) { p.IsActive = false }, false},
		{"harga jual 0 tanpa harga online", func(p *entity.Product) { p.SellingPrice = 0 }, false},
		{"harga online diisi 0", func(p *entity.Product) { p.EcomPrice = &nol }, false},
		{"harga jual 0 tapi harga online ada", func(p *entity.Product) { p.SellingPrice = 0; p.EcomPrice = &lima }, true},
	}
	for _, k := range kasus {
		p := dasar()
		k.ubah(&p)
		if got := BolehDijualOnline(&p); got != k.mau {
			t.Errorf("%s: dapat %v, mau %v", k.nama, got, k.mau)
		}
	}
	if BolehDijualOnline(nil) {
		t.Error("nil harus false")
	}
}

func TestSQLTayangOnline(t *testing.T) {
	s := SQLTayangOnline("p")
	for _, w := range []string{"p.online_only = 1", "p.ecom_is_available = 1", "p.is_active = 1", "COALESCE(p.ecom_price, p.selling_price) > 0"} {
		if !strings.Contains(s, w) {
			t.Errorf("tanpa %q: %s", w, s)
		}
	}
	if strings.Contains(SQLTayangOnline(""), ".") {
		t.Errorf("tanpa alias tidak boleh ada titik: %s", SQLTayangOnline(""))
	}
}
