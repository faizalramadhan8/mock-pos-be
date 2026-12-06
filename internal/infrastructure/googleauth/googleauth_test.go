package googleauth

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const clientUji = "123-abc.apps.googleusercontent.com"

func siapkan(t *testing.T) (*Verifikator, *rsa.PrivateKey) {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	v := Baru(clientUji)
	v.SetelKunci(map[string]*rsa.PublicKey{"k1": &priv.PublicKey})
	return v, priv
}

func tandatangani(t *testing.T, priv *rsa.PrivateKey, kid string, klaim jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, klaim)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func klaimSah() jwt.MapClaims {
	return jwt.MapClaims{
		"iss": "https://accounts.google.com", "aud": clientUji, "sub": "1001",
		"email": "Pelanggan@Gmail.com", "email_verified": true, "name": "Pelanggan Uji",
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	}
}

func TestTokenSah(t *testing.T) {
	v, priv := siapkan(t)
	p, err := v.Periksa(tandatangani(t, priv, "k1", klaimSah()))
	if err != nil {
		t.Fatalf("harusnya sah: %v", err)
	}
	if p.Email != "pelanggan@gmail.com" || p.Nama != "Pelanggan Uji" || p.Sub != "1001" || !p.Berwenang {
		t.Fatalf("profil salah: %+v", p)
	}
}

func TestTokenDitolak(t *testing.T) {
	v, priv := siapkan(t)
	lain, _ := rsa.GenerateKey(rand.Reader, 2048)

	kasus := map[string]func() string{
		"aplikasi lain (aud)": func() string {
			k := klaimSah()
			k["aud"] = "lain.apps.googleusercontent.com"
			return tandatangani(t, priv, "k1", k)
		},
		"penerbit palsu": func() string {
			k := klaimSah()
			k["iss"] = "https://evil.example"
			return tandatangani(t, priv, "k1", k)
		},
		"kedaluwarsa": func() string {
			k := klaimSah()
			k["exp"] = time.Now().Add(-time.Hour).Unix()
			return tandatangani(t, priv, "k1", k)
		},
		"tanpa exp":         func() string { k := klaimSah(); delete(k, "exp"); return tandatangani(t, priv, "k1", k) },
		"kunci lain":        func() string { return tandatangani(t, lain, "k1", klaimSah()) },
		"kid tak dikenal":   func() string { return tandatangani(t, priv, "k9", klaimSah()) },
		"email belum dicek": func() string { k := klaimSah(); k["email_verified"] = false; return tandatangani(t, priv, "k1", k) },
		"alg none": func() string {
			s, _ := jwt.NewWithClaims(jwt.SigningMethodNone, klaimSah()).SignedString(jwt.UnsafeAllowNoneSignatureType)
			return s
		},
		"HS256 pakai kunci publik": func() string {
			tok := jwt.NewWithClaims(jwt.SigningMethodHS256, klaimSah())
			tok.Header["kid"] = "k1"
			s, _ := tok.SignedString([]byte("rahasia"))
			return s
		},
	}
	for nama, buat := range kasus {
		if _, err := v.Periksa(buat()); err == nil {
			t.Errorf("%s: harusnya ditolak", nama)
		}
	}
}

func TestEmailVerifiedString(t *testing.T) {
	v, priv := siapkan(t)
	k := klaimSah()
	k["email_verified"] = "true"
	if _, err := v.Periksa(tandatangani(t, priv, "k1", k)); err != nil {
		t.Fatalf("string \"true\" harusnya diterima: %v", err)
	}
}

func TestBerwenang(t *testing.T) {
	v, priv := siapkan(t)
	k := klaimSah()
	k["email"] = "orang@yahoo.com"
	p, err := v.Periksa(tandatangani(t, priv, "k1", k))
	if err != nil || p.Berwenang {
		t.Fatalf("yahoo tanpa hd tidak berwenang: %+v %v", p, err)
	}
	k["email"] = "staf@perusahaan.co.id"
	k["hd"] = "perusahaan.co.id"
	p, err = v.Periksa(tandatangani(t, priv, "k1", k))
	if err != nil || !p.Berwenang {
		t.Fatalf("workspace (hd) berwenang: %+v %v", p, err)
	}
}

func TestBelumDiatur(t *testing.T) {
	if _, err := Baru("").Periksa("x"); !errors.Is(err, ErrBelumDiatur) {
		t.Fatalf("tanpa client id harus ErrBelumDiatur, dapat %v", err)
	}
}
