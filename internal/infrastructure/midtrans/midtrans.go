package midtrans

import (
	"bytes"
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Midtrans Snap API client (Bu Santi 24 Jul 2026).
// Docs: https://docs.midtrans.com/reference/getting-started-snap-api
//
// Kalau ServerKey kosong = stub mode (return dummy token). Cocok untuk dev
// belum daftar Midtrans, tapi flow checkout tetap bisa di-test.

type Client struct {
	ServerKey string
	// SignatureKey — kunci untuk memverifikasi notifikasi. Di dasbor Midtrans
	// berlabel "Signature Secret Key", dan pada akun yang memilikinya nilainya
	// BERBEDA dari server key yang dipakai untuk memanggil API. Kosong = akun
	// lama, notifikasinya ditandatangani dengan server key.
	SignatureKey string
	IsProd       bool
	http         *http.Client
}

func NewClient(serverKey, signatureKey string, isProd bool) *Client {
	return &Client{
		ServerKey:    serverKey,
		SignatureKey: signatureKey,
		IsProd:       isProd,
		http:         &http.Client{Timeout: 15 * time.Second},
	}
}

// IsConfigured — true kalau ServerKey set. Consumer bisa branch stub vs real.
func (c *Client) IsConfigured() bool { return c.ServerKey != "" }

func (c *Client) baseURL() string {
	if c.IsProd {
		return "https://app.midtrans.com/snap/v1"
	}
	return "https://app.sandbox.midtrans.com/snap/v1"
}

// apiBaseURL — Core API, host-nya BEDA dari Snap. Dipakai cek status.
func (c *Client) apiBaseURL() string {
	if c.IsProd {
		return "https://api.midtrans.com"
	}
	return "https://api.sandbox.midtrans.com"
}

type ItemDetail struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Price    float64 `json:"price"`
	Quantity int     `json:"quantity"`
	Category string  `json:"category,omitempty"`
}

type CustomerDetail struct {
	FirstName string `json:"first_name,omitempty"`
	Email     string `json:"email,omitempty"`
	Phone     string `json:"phone,omitempty"`
}

type TransactionDetails struct {
	OrderID     string  `json:"order_id"`
	GrossAmount float64 `json:"gross_amount"`
}

type SnapRequest struct {
	TransactionDetails TransactionDetails `json:"transaction_details"`
	ItemDetails        []ItemDetail       `json:"item_details,omitempty"`
	CustomerDetails    *CustomerDetail    `json:"customer_details,omitempty"`
	// Enabled payment methods — Midtrans default: all. Pin dulu ke QRIS + VA
	// + ewallet + card supaya fokus payment yang common di Indonesia.
	EnabledPayments []string `json:"enabled_payments,omitempty"`
	// Expiry — auto-cancel kalau tidak bayar.
	Expiry *SnapExpiry `json:"expiry,omitempty"`
}

type SnapExpiry struct {
	StartTime string `json:"start_time"`
	Unit      string `json:"unit"`     // "hour" / "minute" / "day"
	Duration  int    `json:"duration"` // 24 hour default
}

type SnapResponse struct {
	Token       string   `json:"token"`
	RedirectURL string   `json:"redirect_url"`
	ErrorMsg    []string `json:"error_messages,omitempty"`
}

// CreateSnapToken — POST /snap/v1/transactions.
func (c *Client) CreateSnapToken(req SnapRequest) (*SnapResponse, error) {
	if !c.IsConfigured() {
		// Stub — return fake token untuk dev mode. Frontend akan handle: kalau
		// token dimulai dengan "stub-", skip Snap popup, langsung tampil
		// "Sedang menunggu konfirmasi" state.
		return &SnapResponse{
			Token:       "stub-" + req.TransactionDetails.OrderID,
			RedirectURL: "",
		}, nil
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequest("POST", c.baseURL()+"/transactions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	// Midtrans auth: Basic base64(SERVER_KEY:) — password kosong, colon
	// tetap ada. Standar HTTP Basic Auth.
	auth := base64.StdEncoding.EncodeToString([]byte(c.ServerKey + ":"))
	httpReq.Header.Set("Authorization", "Basic "+auth)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	var snapResp SnapResponse
	if err := json.Unmarshal(respBody, &snapResp); err != nil {
		return nil, fmt.Errorf("midtrans decode: %w (body: %s)", err, string(respBody))
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("midtrans error (%d): %v", resp.StatusCode, snapResp.ErrorMsg)
	}
	return &snapResp, nil
}

// VerifySignature — cek signature_key dari webhook Midtrans authentic.
// Formula: SHA512(order_id + status_code + gross_amount + server_key)
// Docs: https://docs.midtrans.com/reference/http-notification-and-signature-key
//
// Return true kalau:
//   - Client belum configured (stub mode) — dev mode auto-pass
//   - Signature match
//
// Return false kalau live mode dan hash tidak match (potensi spoofing).
//
// Kunci yang dipakai Midtrans untuk menandatangani belum tentu server key.
// Akun yang punya "Signature Secret Key" terpisah menandatangani dengannya,
// dan memverifikasi dengan server key membuat SETIAP notifikasi ditolak 401
// (insiden 25 Nov 2026: pembayaran sandbox lunas di Midtrans, webhook gagal
// terus, pesanan tercatat lunas hanya karena sinkronisasi saat halaman dibuka).
// Jadi dicoba keduanya; dua-duanya rahasia, menerima salah satu tidak
// melemahkan apa pun.
func (c *Client) VerifySignature(orderID, statusCode, grossAmount, signature string) bool {
	if !c.IsConfigured() {
		return true // stub mode — bypass, tidak ada real signature dari sandbox
	}
	for _, k := range []string{c.SignatureKey, c.ServerKey} {
		if k == "" {
			continue
		}
		sum := sha512.Sum512([]byte(orderID + statusCode + grossAmount + k))
		expected := hex.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(expected), []byte(signature)) == 1 {
			return true
		}
	}
	return false
}

// Notification — payload dari webhook. Handler subset — Midtrans kirim banyak
// field, kita hanya butuh identifier + status.
type Notification struct {
	TransactionTime   string `json:"transaction_time"`
	TransactionStatus string `json:"transaction_status"` // settlement, capture, pending, expire, cancel, deny
	TransactionID     string `json:"transaction_id"`
	StatusCode        string `json:"status_code"`
	PaymentType       string `json:"payment_type"`
	OrderID           string `json:"order_id"`
	SignatureKey      string `json:"signature_key"`
	FraudStatus       string `json:"fraud_status,omitempty"`
	SettlementTime    string `json:"settlement_time,omitempty"`
	GrossAmount       string `json:"gross_amount"`
}

// StatusResponse — GET /v2/{order_id}/status.
type StatusResponse struct {
	StatusCode        string `json:"status_code"`
	StatusMessage     string `json:"status_message"`
	TransactionID     string `json:"transaction_id"`
	TransactionStatus string `json:"transaction_status"`
	PaymentType       string `json:"payment_type"`
	OrderID           string `json:"order_id"`
	GrossAmount       string `json:"gross_amount"`
	FraudStatus       string `json:"fraud_status"`
}

// GetStatus — tanya Midtrans status sebuah order_id.
//
// Dipakai dua tempat: self-heal saat customer membuka halaman pesanan, dan
// sebelum membuat ulang link bayar (cegah dobel tagih kalau ternyata sudah
// lunas tapi webhooknya tidak sampai).
//
// 404 dari Midtrans berarti transaksinya memang belum pernah ada, bukan
// kegagalan sistem, jadi dikembalikan sebagai (nil, nil) supaya pemanggil
// tidak perlu membedakan galat jaringan dari "belum ada".
func (c *Client) GetStatus(ctx context.Context, orderID string) (*StatusResponse, error) {
	if !c.IsConfigured() || orderID == "" {
		return nil, nil
	}
	httpReq, err := http.NewRequestWithContext(ctx, "GET", c.apiBaseURL()+"/v2/"+url.PathEscape(orderID)+"/status", nil)
	if err != nil {
		return nil, err
	}
	auth := base64.StdEncoding.EncodeToString([]byte(c.ServerKey + ":"))
	httpReq.Header.Set("Authorization", "Basic "+auth)
	httpReq.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)

	var out StatusResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("midtrans status decode: %w (body: %s)", err, string(respBody))
	}
	// 404/"Transaction doesn\'t exist" — belum ada transaksinya.
	if resp.StatusCode == http.StatusNotFound || out.StatusCode == "404" {
		return nil, nil
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("midtrans status error (%d): %s", resp.StatusCode, out.StatusMessage)
	}
	return &out, nil
}

// Lunas — benar kalau status transaksi berarti uangnya sudah diterima.
//
// `capture` khusus kartu kredit: uangnya baru benar-benar aman kalau
// fraud_status `accept`. Saat `challenge`, Midtrans menahan transaksinya
// untuk ditinjau manual, jadi menganggapnya lunas berarti mengirim barang
// untuk pembayaran yang masih bisa dibatalkan.
func Lunas(transactionStatus, fraudStatus string) bool {
	switch strings.ToLower(transactionStatus) {
	case "settlement":
		return true
	case "capture":
		return strings.ToLower(fraudStatus) != "challenge"
	}
	return false
}

// Batal — status akhir yang berarti pembayaran tidak akan pernah terjadi.
func Batal(transactionStatus string) bool {
	switch strings.ToLower(transactionStatus) {
	case "deny", "cancel", "expire", "failure":
		return true
	}
	return false
}
