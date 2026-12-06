package biteship

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type jawabPalsu struct {
	status int
	body   string
	terima *http.Request
}

func (j *jawabPalsu) RoundTrip(r *http.Request) (*http.Response, error) {
	j.terima = r
	return &http.Response{StatusCode: j.status, Body: io.NopCloser(strings.NewReader(j.body)), Header: http.Header{}}, nil
}

func klienUji(j *jawabPalsu) *Client {
	c := NewClient("biteship_test.xxx", "IDNP6", "", "", 0)
	c.http = &http.Client{Transport: j}
	return c
}

func TestGetShippingLabel(t *testing.T) {
	j := &jawabPalsu{status: 200, body: `{"success":true,"code":20000000,"shipping_label":{"file_url":"https://cdn.example/label.pdf"}}`}
	u, err := klienUji(j).GetShippingLabel("abc123")
	if err != nil || u != "https://cdn.example/label.pdf" {
		t.Fatalf("sukses: %q %v", u, err)
	}
	q := j.terima.URL.Query()
	if j.terima.URL.Path != "/v1/orders/abc123/shipping_labels" || q.Get("paper_size") != "10x15cm" ||
		q.Get("censor_receiver_name") != "false" || q.Get("shipping_fee_shown") != "false" || q.Get("items_shown") != "false" {
		t.Fatalf("permintaan salah: %s", j.terima.URL.String())
	}
	if j.terima.Header.Get("Authorization") != "biteship_test.xxx" {
		t.Fatal("kunci API tidak dikirim")
	}

	kasus := []struct {
		status int
		body   string
		mau    error
	}{
		{422, `{"success":false,"code":42200002,"error":"plan"}`, ErrLabelPaket},
		{503, `{"success":false,"code":50300000}`, ErrLabelSedangDibuat},
		{400, `{"success":false,"error":"order not found","code":40002057}`, ErrLabelOrderTakAda},
	}
	for _, k := range kasus {
		_, err := klienUji(&jawabPalsu{status: k.status, body: k.body}).GetShippingLabel("x")
		if !errors.Is(err, k.mau) {
			t.Errorf("HTTP %d: mau %v, dapat %v", k.status, k.mau, err)
		}
	}
	if _, err := klienUji(&jawabPalsu{status: 500, body: `oops`}).GetShippingLabel("x"); err == nil {
		t.Error("HTTP 500 harus galat")
	}
	if _, err := klienUji(&jawabPalsu{status: 200, body: `{"success":true}`}).GetShippingLabel("x"); err == nil {
		t.Error("file_url kosong harus galat")
	}
}

func TestGetRatesTanpaAsal(t *testing.T) {
	// Kunci ada, asal kosong → galat, bukan tarif karangan.
	if _, err := NewClient("biteship_live.xxx", "", "", "", 0).GetRates(RateRequest{TotalWeightGrams: 1000}); !errors.Is(err, ErrAsalBelumLengkap) {
		t.Fatalf("harus ErrAsalBelumLengkap, dapat %v", err)
	}
	// Tanpa kunci (lokal) → tarif cadangan tetap ada.
	r, err := NewClient("", "", "", "", 0).GetRates(RateRequest{TotalWeightGrams: 1000})
	if err != nil || len(r) == 0 {
		t.Fatalf("tanpa kunci harus tarif cadangan: %v %v", r, err)
	}
}

func TestSemuaKurirBawaan(t *testing.T) {
	if c := NewClient("k", "a", "", "", 0); c.Couriers != SemuaKurir {
		t.Fatalf("bawaan harus semua kurir, dapat %q", c.Couriers)
	}
	for _, k := range []string{"gojek", "grab", "jne"} {
		if !strings.Contains(SemuaKurir, k) {
			t.Fatalf("%s hilang dari SemuaKurir", k)
		}
	}
}
