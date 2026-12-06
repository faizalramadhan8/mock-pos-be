package biteship

import (
	"bytes"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"
)

// DefaultWebhookHeader — dipakai kalau BITESHIP_WEBHOOK_HEADER tidak diisi.
// Nilai ini HARUS sama dengan "Headers Signature Key" di dasbor Biteship.
const DefaultWebhookHeader = "X-Biteship-Signature"

// Biteship shipping rate client — matches Postman collection reference
// (Rates API By Area Id / By Postal Code / By Mix).
// Docs: https://biteship.com/id/docs/api/rates
//
// Configured = punya APIKey. Origin bisa area_id, postal_code, atau keduanya
// (Biteship pakai area_id kalau ada, else fallback ke postal_code).
// Kalau APIKey kosong → stub mode (flat rate per kg).

type Client struct {
	APIKey       string
	OriginArea   string
	OriginPostal string
	// Koordinat titik jemput. WAJIB untuk kurir instan (Gojek/Grab/Borzo/
	// Lalamove) yang menghitung tarif dari jarak tempuh, bukan dari area.
	// Kosong = kurir instan tidak akan muncul sama sekali.
	OriginLat *float64
	OriginLng *float64
	Couriers  string // comma-separated: "jne,jnt,sicepat"
	FlatBase  int    // fallback stub Rp/kg
	// Origin (shipper) info untuk Create Order API (bukan cuma rate lookup).
	OriginName    string
	OriginPhone   string
	OriginAddress string
	OriginNote    string
	// Webhook auth. Biteship TIDAK menandatangani body — di form "Tambah
	// Webhook" ada dua isian opsional, "Headers Signature Key" (nama header)
	// dan "Headers Signature Secret" (nilainya), yang dikirim apa adanya di
	// tiap permintaan. Jadi yang kita terima token tetap, bukan HMAC.
	// WebhookSecret kosong = lewati verifikasi (mode dev).
	WebhookHeader string
	WebhookSecret string
	http          *http.Client
}

// ErrAsalBelumLengkap — kunci Biteship ada, tapi area/kode pos asal toko
// kosong (panel toko online → Pengaturan → Info Toko → Biteship Area ID).
var ErrAsalBelumLengkap = fmt.Errorf("titik asal toko belum lengkap (area id / kode pos jemput kosong)")

// SemuaKurir — seluruh kode kurir di katalog Biteship (GET /v1/couriers,
// diambil 6 Des 2026). Selalu dipakai sejak BITESHIP_COURIERS dihapus.
//
// Aman meminta semuanya: Biteship sendiri hanya menjawab kurir yang
// TERPASANG di dasbor akun (Integrasi → Kurir). Diuji 6 Des 2026 dengan akun
// paket Starter (Gojek, Grab, JNE terpasang): meminta 22 kurir menghasilkan
// persis layanan ketiga kurir itu, dalam < 1 detik. Jadi dasbor Biteship yang
// menentukan kurir mana yang tampil; memasang atau melepas kurir di sana
// langsung terasa tanpa ubah .env atau deploy.
//
// Daftar statis, bukan diambil saat jalan: kurir yang baru masuk katalog
// Biteship baru ikut setelah ditambahkan di sini.
const SemuaKurir = "gojek,grab,deliveree,jne,tiki,ninja,lion,sicepat,sentralcargo,jnt,idexpress,rpx,wahana,pos,tlx,jntcargo,anteraja,sap,paxel,borzo,lalamove,dash_express"

func NewClient(apiKey, originArea, originPostal, couriers string, flatBase int) *Client {
	if flatBase <= 0 {
		flatBase = 15000
	}
	if couriers == "" {
		couriers = SemuaKurir
	}
	return &Client{
		APIKey:       apiKey,
		OriginArea:   originArea,
		OriginPostal: originPostal,
		Couriers:     couriers,
		FlatBase:     flatBase,
		http:         &http.Client{Timeout: 20 * time.Second},
	}
}

// WithShipper — chainable setter untuk info origin. Dipisah dari NewClient
// biar backward compat + arg count NewClient tidak meledak.
func (c *Client) WithShipper(name, phone, address, note string) *Client {
	c.OriginName = name
	c.OriginPhone = phone
	c.OriginAddress = address
	c.OriginNote = note
	return c
}

// WithWebhookAuth — nama header + nilainya, persis seperti yang diisi di
// kolom "Headers Signature Key" / "Headers Signature Secret" di dasbor
// Biteship. Dipisah dari WithShipper karena ini urusan autentikasi masuk,
// bukan informasi pengirim.
func (c *Client) WithWebhookAuth(header, secret string) *Client {
	c.WebhookHeader = header
	c.WebhookSecret = secret
	return c
}

// WebhookHeaderName — nama header yang dibaca dari permintaan masuk.
func (c *Client) WebhookHeaderName() string {
	if c.WebhookHeader == "" {
		return DefaultWebhookHeader
	}
	return c.WebhookHeader
}

// WithOriginOverride — timpa titik asal pengiriman dengan nilai dari
// ecom_settings. Field yang kosong DIBIARKAN memakai nilai env, jadi admin
// cukup mengisi yang ingin diubah.
//
// Kenapa ada (9 Okt 2026): panel admin ecom punya isian "Alamat Pickup",
// "No HP Pickup", dan "Biteship Area ID" dengan keterangan "Kurir jemput di
// sini" — tapi backend tidak pernah membacanya. Satu-satunya sumber titik
// asal adalah variabel lingkungan, yang berarti memindahkan alamat
// penjemputan menuntut edit `.env` + restart backend. Bu Santi mengisi
// layarnya, tidak terjadi apa-apa, dan tidak ada pesan salah apa pun.
//
// Mengembalikan SALINAN supaya permintaan yang jalan bersamaan tidak saling
// menimpa titik asal satu sama lain.
func (c *Client) WithOriginOverride(areaID, postal, name, phone, address, note string) *Client {
	cp := *c
	if areaID != "" {
		cp.OriginArea = areaID
	}
	if postal != "" {
		cp.OriginPostal = postal
	}
	if name != "" {
		cp.OriginName = name
	}
	if phone != "" {
		cp.OriginPhone = phone
	}
	if address != "" {
		cp.OriginAddress = address
	}
	if note != "" {
		cp.OriginNote = note
	}
	return &cp
}

// WithOriginCoords — titik jemput presisi untuk kurir instan. Nil = biarkan.
func (c *Client) WithOriginCoords(lat, lng *float64) *Client {
	cp := *c
	if lat != nil && lng != nil && (*lat != 0 || *lng != 0) {
		cp.OriginLat = lat
		cp.OriginLng = lng
	}
	return &cp
}

// CanCreateOrder — semua field wajib untuk POST /orders sudah di-set.
// Rate API cuma butuh area/postal + items; Order API butuh full shipper info +
// destination contact/address.
func (c *Client) CanCreateOrder() bool {
	return c.IsConfigured() && c.OriginName != "" && c.OriginPhone != "" && c.OriginAddress != ""
}

// IsConfigured — punya API key + minimal salah satu origin identifier.
func (c *Client) IsConfigured() bool {
	return c.APIKey != "" && (c.OriginArea != "" || c.OriginPostal != "")
}

// Rate — 1 shipping option (kurir × service).
type Rate struct {
	Courier     string  `json:"courier"`
	CourierName string  `json:"courier_name"`
	Service     string  `json:"service"`
	ServiceName string  `json:"service_name"`
	Cost        float64 `json:"cost"`
	ETD         string  `json:"etd"`
}

// Item — matches Postman rate item shape. Field wajib untuk pricing akurat:
// weight (gram), quantity, value (Rp). Length/width/height opsional untuk
// kurir yang hitung volumetric weight.
type Item struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Category: penting untuk kurir tertentu (Lion, Pos, kurir udara) yang
	// enforce aturan "food/consumable". Values Biteship: fashion, food,
	// beauty, electronic, others. Bahan kue = "food".
	Category string `json:"category,omitempty"`
	Value    int    `json:"value"`  // harga per unit (Rp)
	Weight   int    `json:"weight"` // per unit (gram)
	Quantity int    `json:"quantity"`
	Length   int    `json:"length,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

type RateRequest struct {
	DestinationAreaID string
	DestinationPostal string
	DestinationLat    *float64
	DestinationLng    *float64
	Items             []Item
	// TotalWeightGrams — dipakai stub fallback. Real Biteship pakai items[].weight.
	TotalWeightGrams int
}

// GetRates — Biteship POST /v1/rates/couriers. Kirim origin+destination
// pakai area_id kalau ada, fallback postal_code, fallback coordinates
// (untuk instant courier). Prioritas: area_id > postal_code > coordinates.
func (c *Client) GetRates(req RateRequest) ([]Rate, error) {
	if !c.IsConfigured() {
		// Tarif cadangan HANYA saat kunci Biteship memang tidak ada (lokal /
		// pengembangan). Kalau kunci ada tapi titik asal toko belum lengkap
		// (6 Des 2026: toko Bekasi belum punya alamat jemput setelah toko
		// rumah digabung), tarif cadangan berarti menawarkan JNE/J&T/SiCepat
		// berharga rata yang tidak bisa dipesan, dan customer membayar ongkir
		// karangan. Gagal terang-terangan jauh lebih baik.
		if c.APIKey != "" {
			return nil, ErrAsalBelumLengkap
		}
		return c.stubRates(req.TotalWeightGrams), nil
	}

	body := map[string]interface{}{
		"couriers": c.Couriers,
		"items":    c.itemsForRequest(req),
	}

	// Origin — area_id DAN koordinat dikirim BERSAMAAN kalau dua-duanya ada.
	//
	// Dulu ini saling meniadakan (area_id menang, koordinat tidak pernah
	// terkirim). Akibatnya kurir instan tidak pernah muncul: Gojek/Grab/Borzo/
	// Lalamove menghitung tarif dari jarak tempuh, jadi tanpa koordinat mereka
	// tidak bisa memberi harga sama sekali.
	//
	// Terbukti 12 Okt 2026 dengan rute Cilangkap → Mekar Jaya (±7 km):
	//   area_id saja        → 4 kurir  (jne, jnt, sicepat, anteraja)
	//   koordinat saja      → 10 kurir (+ gojek, grab, borzo, lalamove, …)
	//   area_id + koordinat → dua-duanya muncul
	// Jadi mengirim keduanya tidak ada ruginya, dan kehilangan salah satu
	// berarti kehilangan pilihan kurir untuk customer.
	if c.OriginArea != "" {
		body["origin_area_id"] = c.OriginArea
	} else if c.OriginPostal != "" {
		body["origin_postal_code"] = c.OriginPostal
	}
	if c.OriginLat != nil && c.OriginLng != nil {
		body["origin_latitude"] = *c.OriginLat
		body["origin_longitude"] = *c.OriginLng
	}

	// Destination — prefer area_id, fallback postal_code, fallback coordinates.
	// Sama seperti origin: area_id dan koordinat saling melengkapi, bukan
	// saling menggantikan.
	hasDest := false
	if req.DestinationAreaID != "" {
		body["destination_area_id"] = req.DestinationAreaID
		hasDest = true
	} else if req.DestinationPostal != "" {
		body["destination_postal_code"] = req.DestinationPostal
		hasDest = true
	}
	if req.DestinationLat != nil && req.DestinationLng != nil {
		body["destination_latitude"] = *req.DestinationLat
		body["destination_longitude"] = *req.DestinationLng
		hasDest = true
	}
	if !hasDest {
		// Tidak cukup info destination — fallback stub.
		return c.stubRates(req.TotalWeightGrams), nil
	}

	buf, _ := json.Marshal(body)
	httpReq, err := http.NewRequest("POST", "https://api.biteship.com/v1/rates/couriers", bytes.NewReader(buf))
	if err != nil {
		return c.stubRates(req.TotalWeightGrams), nil
	}
	httpReq.Header.Set("Authorization", c.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		// Network down — jangan block checkout; fallback stub.
		return c.stubRates(req.TotalWeightGrams), nil
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		// Biteship reject request (400 area/postal invalid, 401 key salah,
		// 429 rate limit, 5xx down). Jangan fail checkout — fallback stub +
		// log detail supaya operator bisa debug.
		log.Printf("biteship rates error (%d): %s", resp.StatusCode, string(respBody))
		return c.stubRates(req.TotalWeightGrams), nil
	}

	var raw struct {
		Success bool `json:"success"`
		Pricing []struct {
			Courier     string  `json:"courier_code"`
			CourierName string  `json:"courier_name"`
			Service     string  `json:"courier_service_code"`
			ServiceName string  `json:"courier_service_name"`
			Price       float64 `json:"price"`
			ETD         string  `json:"duration"`
		} `json:"pricing"`
	}
	if err := json.Unmarshal(respBody, &raw); err != nil {
		log.Printf("biteship rates decode error: %v", err)
		return c.stubRates(req.TotalWeightGrams), nil
	}
	rates := make([]Rate, 0, len(raw.Pricing))
	for _, p := range raw.Pricing {
		rates = append(rates, Rate{
			Courier: p.Courier, CourierName: p.CourierName,
			Service: p.Service, ServiceName: p.ServiceName,
			Cost: p.Price, ETD: p.ETD,
		})
	}
	if len(rates) == 0 {
		return c.stubRates(req.TotalWeightGrams), nil
	}
	return rates, nil
}

// itemsForRequest — kalau caller supply real items pakai itu, else buat
// 1 aggregated line item pakai total weight (backward compat).
//
// Category field TIDAK di-default — Biteship validate enum ketat (docs
// sample "fashion" tapi "food" reject dengan code 40002038). Kalau caller
// tahu value valid, di-set eksplisit. Skip kalau kosong.
func (c *Client) itemsForRequest(req RateRequest) []map[string]interface{} {
	if len(req.Items) > 0 {
		out := make([]map[string]interface{}, 0, len(req.Items))
		for _, it := range req.Items {
			m := map[string]interface{}{
				"name":     it.Name,
				"value":    it.Value,
				"weight":   it.Weight,
				"quantity": it.Quantity,
			}
			if it.Category != "" {
				m["category"] = it.Category
			}
			if it.Description != "" {
				m["description"] = it.Description
			}
			if it.Length > 0 {
				m["length"] = it.Length
			}
			if it.Width > 0 {
				m["width"] = it.Width
			}
			if it.Height > 0 {
				m["height"] = it.Height
			}
			out = append(out, m)
		}
		return out
	}
	w := req.TotalWeightGrams
	if w < 1 {
		w = 1000
	}
	return []map[string]interface{}{
		{
			"name":     "Bahan Kue",
			"value":    10000,
			"weight":   w,
			"quantity": 1,
		},
	}
}

// stubRates — flat rate fallback ketika Biteship tidak configured / down.
func (c *Client) stubRates(weightGrams int) []Rate {
	kg := (weightGrams + 999) / 1000
	if kg < 1 {
		kg = 1
	}
	base := c.FlatBase * kg
	return []Rate{
		{Courier: "jne", CourierName: "JNE", Service: "REG", ServiceName: "Reguler", Cost: float64(base), ETD: "2-3 hari"},
		{Courier: "jne", CourierName: "JNE", Service: "YES", ServiceName: "YES (Next Day)", Cost: float64(base) * 1.5, ETD: "1 hari"},
		{Courier: "jnt", CourierName: "J&T Express", Service: "REG", ServiceName: "Reguler", Cost: float64(base - 2000), ETD: "2-3 hari"},
		{Courier: "sicepat", CourierName: "SiCepat", Service: "REG", ServiceName: "Reguler", Cost: float64(base - 1000), ETD: "2-4 hari"},
	}
}

// ─── Order API (Sprint 3) ────────────────────────────────────────────

// CreateOrderRequest — payload internal. Matches Postman "Order API Create
// By postal code" pattern. Destination info diisi caller dari order shipping
// address; origin diisi dari config toko.
type CreateOrderRequest struct {
	// Destination
	DestinationName    string
	DestinationPhone   string
	DestinationEmail   string
	DestinationAddress string
	DestinationPostal  string
	DestinationAreaID  string
	DestinationNote    string
	// Courier picked oleh customer di checkout
	CourierCode    string // "jne"
	CourierService string // "reg" / "yes"
	// Items snapshot (untuk kurir hitung insurance)
	Items []Item
	// Optional
	OrderNote        string
	CourierInsurance int
	// Tag untuk cross-reference dari webhook back ke order.id kita.
	// Biteship echo balik di response + notif via `reference_id`.
	ReferenceID string
}

// CreateOrderResponse — subset field yang kita butuh dari Biteship response.
type CreateOrderResponse struct {
	OrderID     string `json:"id"`
	Status      string `json:"status"`
	CourierCode string `json:"-"` // populated dari nested pricing
	Waybill     string `json:"-"` // biasanya baru terisi setelah pickup — kosong di awal
	TrackingID  string `json:"-"` // untuk GetTracking API
	TrackingURL string `json:"-"` // public link untuk customer track paket
	Price       int    `json:"-"` // final ongkir dari Biteship
}

// CreateOrder — POST /v1/orders. Return order_id + status. Waybill (nomor
// resi) biasanya belum ada di respon awal — masuk lewat webhook `order.waybill_id`.
func (c *Client) CreateOrder(req CreateOrderRequest) (*CreateOrderResponse, error) {
	if !c.CanCreateOrder() {
		return nil, fmt.Errorf("biteship: origin shipper info belum lengkap (name/phone/address)")
	}

	body := map[string]interface{}{
		"shipper_contact_name":      c.OriginName,
		"shipper_contact_phone":     c.OriginPhone,
		"origin_contact_name":       c.OriginName,
		"origin_contact_phone":      c.OriginPhone,
		"origin_address":            c.OriginAddress,
		"destination_contact_name":  req.DestinationName,
		"destination_contact_phone": req.DestinationPhone,
		"destination_address":       req.DestinationAddress,
		"courier_company":           req.CourierCode,
		"courier_type":              req.CourierService,
		"delivery_type":             "now",
		"items":                     c.itemsForRequest(RateRequest{Items: req.Items}),
	}
	if c.OriginNote != "" {
		body["origin_note"] = c.OriginNote
	}
	if req.DestinationEmail != "" {
		body["destination_contact_email"] = req.DestinationEmail
	}
	if req.DestinationNote != "" {
		body["destination_note"] = req.DestinationNote
	}
	if req.OrderNote != "" {
		body["order_note"] = req.OrderNote
	}
	if req.CourierInsurance > 0 {
		body["courier_insurance"] = req.CourierInsurance
	}
	if req.ReferenceID != "" {
		body["reference_id"] = req.ReferenceID
	}
	// Origin — prefer area_id; else postal.
	if c.OriginArea != "" {
		body["origin_area_id"] = c.OriginArea
	} else if c.OriginPostal != "" {
		body["origin_postal_code"] = c.OriginPostal
	}
	// Destination — prefer area_id; else postal.
	if req.DestinationAreaID != "" {
		body["destination_area_id"] = req.DestinationAreaID
	} else if req.DestinationPostal != "" {
		body["destination_postal_code"] = req.DestinationPostal
	} else {
		return nil, fmt.Errorf("biteship: destination area_id atau postal_code wajib")
	}

	buf, _ := json.Marshal(body)
	httpReq, err := http.NewRequest("POST", "https://api.biteship.com/v1/orders", bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", c.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("biteship create order (%d): %s", resp.StatusCode, string(respBody))
	}

	// Response Biteship punya struktur nested — kita ambil id + status + tracking.
	var raw struct {
		Success bool   `json:"success"`
		Object  string `json:"object"`
		ID      string `json:"id"`
		Status  string `json:"status"`
		Courier struct {
			WaybillID  string `json:"waybill_id"`
			TrackingID string `json:"tracking_id"`
			Company    string `json:"company"`
			Type       string `json:"type"`
			Link       string `json:"link"`
		} `json:"courier"`
		Price int `json:"price"`
	}
	if err := json.Unmarshal(respBody, &raw); err != nil {
		return nil, fmt.Errorf("biteship decode: %w (body: %s)", err, string(respBody))
	}
	if !raw.Success && raw.ID == "" {
		return nil, fmt.Errorf("biteship response tidak sukses: %s", string(respBody))
	}
	return &CreateOrderResponse{
		OrderID:     raw.ID,
		Status:      raw.Status,
		CourierCode: raw.Courier.Company,
		Waybill:     raw.Courier.WaybillID,
		TrackingID:  raw.Courier.TrackingID,
		TrackingURL: raw.Courier.Link,
		Price:       raw.Price,
	}, nil
}

// CancelOrder — POST /v1/orders/:id/cancel. Dipanggil kalau admin batalkan
// order yang sudah terlanjur di-create di Biteship (belum di-pickup kurir).
//
// Biteship 28 Jul 2026 update: body wajib `cancellation_reason_code` (dari
// GET /v1/orders/cancellation_reasons). Value valid: change_courier,
// pickup_delay, change_address, others. Kita pass "others" + reason bebas
// dari admin — cover semua kasus tanpa harus prompt dropdown.
func (c *Client) CancelOrder(biteshipOrderID, reason string) error {
	if !c.IsConfigured() {
		return nil // silent no-op — order tidak pernah di-create di real Biteship
	}
	if reason == "" {
		reason = "Cancelled by seller"
	}
	body := map[string]interface{}{
		"cancellation_reason_code": "others",
		"cancellation_reason":      reason,
	}
	buf, _ := json.Marshal(body)
	httpReq, err := http.NewRequest("POST", "https://api.biteship.com/v1/orders/"+biteshipOrderID+"/cancel", bytes.NewReader(buf))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", c.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("biteship cancel (%d): %s", resp.StatusCode, string(b))
	}
	return nil
}

// TrackingStatus — subset field dari GET /v1/orders/:id ATAU
// GET /v1/trackings/:tracking_id. Kedua endpoint return payload sedikit
// berbeda tapi field yang kita butuh sama.
type TrackingStatus struct {
	OrderID   string `json:"order_id"`
	WaybillID string `json:"waybill_id"`
	Courier   string `json:"courier"`
	Status    string `json:"status"`
	Link      string `json:"link"`
	History   []struct {
		Status    string `json:"status"`
		Note      string `json:"note"`
		UpdatedAt string `json:"updated_at"`
	} `json:"history"`
}

// GetTracking — GET /v1/trackings/:tracking_id. Lightweight — cuma return
// status + history, no full order metadata. Prefer ini dari GetOrder untuk
// polling status via cron. tracking_id di-populate saat CreateOrder response
// atau webhook `order.waybill_id`.
func (c *Client) GetTracking(trackingID string) (*TrackingStatus, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("biteship not configured")
	}
	httpReq, err := http.NewRequest("GET", "https://api.biteship.com/v1/trackings/"+trackingID, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", c.APIKey)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("biteship get tracking (%d): %s", resp.StatusCode, string(respBody))
	}
	var raw struct {
		Success   bool   `json:"success"`
		ID        string `json:"id"`
		WaybillID string `json:"waybill_id"`
		Status    string `json:"status"`
		Link      string `json:"link"`
		OrderID   string `json:"order_id"`
		Courier   struct {
			Company string `json:"company"`
		} `json:"courier"`
		History []struct {
			Status    string `json:"status"`
			Note      string `json:"note"`
			UpdatedAt string `json:"updated_at"`
		} `json:"history"`
	}
	if err := json.Unmarshal(respBody, &raw); err != nil {
		return nil, fmt.Errorf("biteship get tracking decode: %w", err)
	}
	return &TrackingStatus{
		OrderID:   raw.OrderID,
		WaybillID: raw.WaybillID,
		Courier:   raw.Courier.Company,
		Status:    raw.Status,
		Link:      raw.Link,
		History:   raw.History,
	}, nil
}

// GetOrder — GET /v1/orders/:id. Full order metadata incl. courier info +
// items + destination. Dipakai sync manual admin panel + fallback kalau
// tracking_id belum ke-set.
func (c *Client) GetOrder(biteshipOrderID string) (*TrackingStatus, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("biteship not configured")
	}
	httpReq, err := http.NewRequest("GET", "https://api.biteship.com/v1/orders/"+biteshipOrderID, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", c.APIKey)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("biteship get order (%d): %s", resp.StatusCode, string(respBody))
	}
	var raw struct {
		Success bool   `json:"success"`
		ID      string `json:"id"`
		Status  string `json:"status"`
		Courier struct {
			WaybillID  string `json:"waybill_id"`
			TrackingID string `json:"tracking_id"`
			Company    string `json:"company"`
			Link       string `json:"link"`
			History    []struct {
				Status    string `json:"status"`
				Note      string `json:"note"`
				UpdatedAt string `json:"updated_at"`
			} `json:"history"`
		} `json:"courier"`
	}
	if err := json.Unmarshal(respBody, &raw); err != nil {
		return nil, fmt.Errorf("biteship get order decode: %w", err)
	}
	return &TrackingStatus{
		OrderID:   raw.ID,
		WaybillID: raw.Courier.WaybillID,
		Courier:   raw.Courier.Company,
		Status:    raw.Status,
		Link:      raw.Courier.Link,
		History:   raw.Courier.History,
	}, nil
}

// Area — subset field Maps API /v1/maps/areas. Dipakai FE address combobox
// untuk resolve area_id (dibutuhkan Anteraja, Ninja, ID Express untuk quote
// rate accurate — postal code sering ambigu multi-kelurahan).
type Area struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	CountryCode string `json:"country_code"`
	PostalCode  int    `json:"postal_code"`
	Level1Name  string `json:"administrative_division_level_1_name"`
	Level2Name  string `json:"administrative_division_level_2_name"`
	Level3Name  string `json:"administrative_division_level_3_name"`
}

// SearchAreas — GET /v1/maps/areas?countries=ID&input=...&type=single.
// Dipakai autocomplete di address form. Docs bilang trigger call setelah user
// selesai ngetik (debounce di FE) supaya tidak spam Biteship.
func (c *Client) SearchAreas(input string) ([]Area, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("biteship not configured")
	}
	if input == "" {
		return nil, nil
	}
	q := url.Values{}
	q.Set("countries", "ID")
	q.Set("input", input)
	q.Set("type", "single")
	httpReq, err := http.NewRequest("GET", "https://api.biteship.com/v1/maps/areas?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", c.APIKey)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("biteship maps areas (%d): %s", resp.StatusCode, string(respBody))
	}
	var raw struct {
		Success bool   `json:"success"`
		Areas   []Area `json:"areas"`
	}
	if err := json.Unmarshal(respBody, &raw); err != nil {
		return nil, fmt.Errorf("biteship maps decode: %w", err)
	}
	return raw.Areas, nil
}

// GetBalance — GET /v1/balance. Admin monitor saldo Biteship + trigger alert
// kalau di bawah threshold. Panggilan CreateOrder gagal 402 kalau saldo tidak
// cukup — Bu Santi harus top-up manual di dashboard.
type Balance struct {
	Amount   float64 `json:"balance"`
	Currency string  `json:"currency"`
}

func (c *Client) GetBalance() (*Balance, error) {
	if !c.IsConfigured() {
		return nil, fmt.Errorf("biteship not configured")
	}
	httpReq, err := http.NewRequest("GET", "https://api.biteship.com/v1/balance", nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", c.APIKey)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("biteship balance (%d): %s", resp.StatusCode, string(respBody))
	}
	var raw struct {
		Success  bool    `json:"success"`
		Balance  float64 `json:"balance"`
		Currency string  `json:"currency"`
	}
	if err := json.Unmarshal(respBody, &raw); err != nil {
		return nil, fmt.Errorf("biteship balance decode: %w", err)
	}
	return &Balance{Amount: raw.Balance, Currency: raw.Currency}, nil
}

// VerifyWebhookToken — cocokkan token yang datang di header dengan secret
// yang dikonfigurasi. Kalau WebhookSecret kosong = auto-pass (mode dev).
//
// Biteship TIDAK menghitung tanda tangan apa pun atas body. Yang dikirim
// adalah pasangan header tetap yang kita sendiri tentukan di dasbor mereka
// ("Headers Signature Key" + "Headers Signature Secret"). Sampai 18 Okt 2026
// fungsi ini membandingkan HMAC-SHA256 atas body dengan header
// `X-Biteship-Signature` — yang tidak pernah Biteship kirim, jadi SETIAP
// event sejak webhook dibuat 28 Jul 2026 dijawab 401 dan tidak satu pun
// pernah diproses: resi tidak pernah masuk, status tidak pernah maju, dan
// pengembalian stok untuk paket `returned`/`disposed` tidak pernah jalan.
//
// Token tetap memang lebih lemah daripada HMAC — tidak terikat ke isi pesan
// jadi bisa diputar ulang kalau bocor. Tapi itu yang Biteship sediakan;
// jalurnya HTTPS, dan usecase tetap memeriksa ulang status pesanan di dalam
// transaksi sebelum mengubah apa pun.
func (c *Client) VerifyWebhookToken(token string) bool {
	if c.WebhookSecret == "" {
		return true
	}
	// hmac.Equal = perbandingan waktu-tetap; cegah penebakan lewat selisih waktu.
	return hmac.Equal([]byte(c.WebhookSecret), []byte(token))
}

// ─── Label pengiriman resmi (Shipping Label API, 6 Des 2026) ───────────────
//
// GET /v1/orders/:id/shipping_labels → PDF siap cetak berisi logo kurir,
// barcode resi, kode routing, penerima, dan pengirim. Lebih lengkap daripada
// label buatan kita (barcode + routing code dipakai hub kurir saat sortir).
//
// Butuh paket Biteship "Grow" ke atas. Di paket lain API menjawab 422
// (kode 42200002) — label tetap bisa diunduh manual dari dasbor Biteship.

var (
	// ErrLabelPaket — paket Biteship belum mencakup Shipping Label API.
	ErrLabelPaket = fmt.Errorf("paket Biteship belum mencakup label otomatis")
	// ErrLabelSedangDibuat — Biteship masih membuat PDF-nya (503).
	ErrLabelSedangDibuat = fmt.Errorf("label sedang dibuat Biteship")
	// ErrLabelOrderTakAda — id order Biteship tidak dikenal (400 / 40002057).
	ErrLabelOrderTakAda = fmt.Errorf("order tidak ditemukan di Biteship")
)

// GetShippingLabel mengembalikan URL PDF label 10×15 cm. Pengaturannya
// dikirim eksplisit (bukan ikut bawaan dasbor) supaya isinya sejalan dengan
// label toko: tanpa ongkir, tanpa nilai asuransi, tanpa daftar barang (harga
// dan isi paket di luar kemasan mengundang risiko saat berpindah tangan), dan
// nama penerima TIDAK disensor (kurir butuh nama lengkap saat mengantar).
func (c *Client) GetShippingLabel(biteshipOrderID string) (string, error) {
	if !c.IsConfigured() {
		return "", fmt.Errorf("biteship not configured")
	}
	q := url.Values{}
	q.Set("paper_size", "10x15cm")
	q.Set("shipping_fee_shown", "false")
	q.Set("insurance_fee_shown", "false")
	q.Set("items_shown", "false")
	q.Set("censor_receiver_name", "false")
	httpReq, err := http.NewRequest("GET",
		"https://api.biteship.com/v1/orders/"+url.PathEscape(biteshipOrderID)+"/shipping_labels?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Authorization", c.APIKey)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	var raw struct {
		Success       bool   `json:"success"`
		Code          int    `json:"code"`
		Error         string `json:"error"`
		Message       string `json:"message"`
		ShippingLabel struct {
			FileURL string `json:"file_url"`
		} `json:"shipping_label"`
	}
	_ = json.Unmarshal(body, &raw)

	switch {
	case resp.StatusCode == http.StatusUnprocessableEntity || raw.Code == 42200002:
		return "", ErrLabelPaket
	case resp.StatusCode == http.StatusServiceUnavailable || raw.Code == 50300000:
		return "", ErrLabelSedangDibuat
	case raw.Code == 40002057:
		return "", ErrLabelOrderTakAda
	case resp.StatusCode >= 400:
		return "", fmt.Errorf("biteship shipping label (%d): %s", resp.StatusCode, string(body))
	}
	if raw.ShippingLabel.FileURL == "" {
		return "", fmt.Errorf("biteship shipping label: file_url kosong")
	}
	return raw.ShippingLabel.FileURL, nil
}
