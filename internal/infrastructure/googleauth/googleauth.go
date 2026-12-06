// Package googleauth memeriksa ID token dari tombol "Masuk dengan Google"
// (Google Identity Services). Ditulis sendiri di atas golang-jwt supaya tidak
// menarik google.golang.org/api yang besar hanya untuk satu pemeriksaan.
//
// Yang diperiksa (sesuai panduan Google "Verify the Google ID token"):
//   - tanda tangan RS256 dengan kunci publik Google (JWKS, di-cache sesuai
//     Cache-Control, diambil ulang kalau kid tidak dikenal)
//   - iss = accounts.google.com / https://accounts.google.com
//   - aud = Client ID kita (token untuk aplikasi lain ditolak)
//   - exp / iat (golang-jwt)
//   - email_verified = true
package googleauth

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const urlKunci = "https://www.googleapis.com/oauth2/v3/certs"

var (
	ErrBelumDiatur      = errors.New("login Google belum diatur")
	ErrTokenTidakSah    = errors.New("token Google tidak sah")
	ErrEmailBelumDicek  = errors.New("email Google belum terverifikasi")
	ErrKunciTakTersedia = errors.New("kunci Google tidak bisa diambil")
)

// Profil yang dipakai dari token.
type Profil struct {
	Sub   string
	Email string
	Nama  string
	// Berwenang = Google adalah pemilik sah alamat email ini (akun Gmail, atau
	// akun Google Workspace yang membawa klaim hd). Untuk alamat lain
	// (misalnya Yahoo yang dipakai membuat akun Google) email_verified hanya
	// berarti "pernah diverifikasi", bukan "masih milik orang ini". Hanya
	// email berwenang yang boleh ditautkan ke akun lama.
	Berwenang bool
}

type klaim struct {
	Email         string `json:"email"`
	EmailVerified any    `json:"email_verified"`
	Name          string `json:"name"`
	HD            string `json:"hd"`
	jwt.RegisteredClaims
}

type Verifikator struct {
	ClientID string
	HTTP     *http.Client

	mu            sync.Mutex
	kunci         map[string]*rsa.PublicKey
	kedaluwarsa   time.Time
	terakhirAmbil time.Time
}

func Baru(clientID string) *Verifikator {
	return &Verifikator{ClientID: strings.TrimSpace(clientID), HTTP: &http.Client{Timeout: 8 * time.Second}}
}

func (v *Verifikator) Aktif() bool { return v != nil && v.ClientID != "" }

// Periksa memvalidasi ID token dan mengembalikan profilnya.
func (v *Verifikator) Periksa(token string) (*Profil, error) {
	if !v.Aktif() {
		return nil, ErrBelumDiatur
	}
	var k klaim
	parsed, err := jwt.ParseWithClaims(token, &k, v.kunciUntuk,
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithAudience(v.ClientID),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(60*time.Second),
	)
	if err != nil {
		if errors.Is(err, ErrKunciTakTersedia) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrTokenTidakSah, err)
	}
	if !parsed.Valid {
		return nil, ErrTokenTidakSah
	}
	if k.Issuer != "accounts.google.com" && k.Issuer != "https://accounts.google.com" {
		return nil, fmt.Errorf("%w: penerbit %q", ErrTokenTidakSah, k.Issuer)
	}
	if k.Subject == "" || k.Email == "" {
		return nil, ErrTokenTidakSah
	}
	if !benar(k.EmailVerified) {
		return nil, ErrEmailBelumDicek
	}
	email := strings.ToLower(strings.TrimSpace(k.Email))
	return &Profil{
		Sub:       k.Subject,
		Email:     email,
		Nama:      strings.TrimSpace(k.Name),
		Berwenang: strings.HasSuffix(email, "@gmail.com") || k.HD != "",
	}, nil
}

// email_verified kadang dikirim sebagai boolean, kadang string "true".
func benar(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true"
	}
	return false
}

func (v *Verifikator) kunciUntuk(t *jwt.Token) (any, error) {
	kid, _ := t.Header["kid"].(string)
	if kid == "" {
		return nil, ErrTokenTidakSah
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if k, ok := v.kunci[kid]; ok && time.Now().Before(v.kedaluwarsa) {
		return k, nil
	}
	// Ambil ulang: cache habis, atau kid baru (Google memutar kunci). Dibatasi
	// sekali per 30 detik supaya token palsu ber-kid acak tidak membuat kita
	// membanjiri Google.
	if v.kunci == nil || time.Now().After(v.kedaluwarsa) || time.Since(v.terakhirAmbil) > 30*time.Second {
		if err := v.ambilKunci(); err != nil {
			if k, ok := v.kunci[kid]; ok { // pakai yang lama kalau Google sedang tak terjangkau
				return k, nil
			}
			return nil, err
		}
	}
	if k, ok := v.kunci[kid]; ok {
		return k, nil
	}
	return nil, ErrTokenTidakSah
}

var maxAge = regexp.MustCompile(`max-age=(\d+)`)

func (v *Verifikator) ambilKunci() error {
	v.terakhirAmbil = time.Now()
	res, err := v.HTTP.Get(urlKunci)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrKunciTakTersedia, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: HTTP %d", ErrKunciTakTersedia, res.StatusCode)
	}
	var isi struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(res.Body).Decode(&isi); err != nil {
		return fmt.Errorf("%w: %v", ErrKunciTakTersedia, err)
	}
	kunci := map[string]*rsa.PublicKey{}
	for _, k := range isi.Keys {
		if k.Kty != "RSA" {
			continue
		}
		pub, err := kunciRSA(k.N, k.E)
		if err == nil {
			kunci[k.Kid] = pub
		}
	}
	if len(kunci) == 0 {
		return fmt.Errorf("%w: daftar kunci kosong", ErrKunciTakTersedia)
	}
	umur := time.Hour
	if m := maxAge.FindStringSubmatch(res.Header.Get("Cache-Control")); m != nil {
		if s, err := strconv.Atoi(m[1]); err == nil && s > 0 {
			umur = time.Duration(s) * time.Second
		}
	}
	v.kunci = kunci
	v.kedaluwarsa = time.Now().Add(umur)
	return nil
}

func kunciRSA(nB64, eB64 string) (*rsa.PublicKey, error) {
	nb, err := base64.RawURLEncoding.DecodeString(nB64)
	if err != nil {
		return nil, err
	}
	eb, err := base64.RawURLEncoding.DecodeString(eB64)
	if err != nil {
		return nil, err
	}
	e := 0
	for _, b := range eb {
		e = e<<8 | int(b)
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}, nil
}

// SetelKunci dipakai tes untuk memasang kunci tanpa jaringan.
func (v *Verifikator) SetelKunci(kunci map[string]*rsa.PublicKey) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.kunci = kunci
	v.kedaluwarsa = time.Now().Add(time.Hour)
	v.terakhirAmbil = time.Now()
}
