package util

import "strings"

// Alamat cabang (Tahap 2b/3). Satu aturan untuk POS (middleware CabangAktif)
// dan toko online (TokoDariHost): <slug>.tbksanti.id = cabang <slug>.
// Sama dengan lib/alamat.ts di FE. `.localhost` untuk uji lokal.
var domainUtama = []string{"tbksanti.id", "tbksanti.localhost"}

// SlugTerlarang — nama yang tidak pernah berarti cabang: tidak bisa dipakai
// saat membuka cabang, dan subdomain dengan nama ini dibaca sebagai bukan-
// cabang (mis. kasir.tbksanti.id, alamat POS lama, dulu dicari sebagai
// cabang "kasir" dan dijawab 404/403).
var SlugTerlarang = map[string]bool{
	"www": true, "kasir": true, "api": true, "admin": true, "shop": true,
	"masuk": true, "mail": true, "app": true, "static": true, "cdn": true,
}

// SlugDariHost — "bekasi" untuk bekasi.tbksanti.id, "" untuk domain utama,
// www, localhost, atau alamat lain.
func SlugDariHost(host string) string {
	host = strings.ToLower(host)
	if i := strings.IndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	for _, d := range domainUtama {
		if strings.HasSuffix(host, "."+d) {
			sub := strings.TrimSuffix(host, "."+d)
			if sub != "" && !strings.Contains(sub, ".") && !SlugTerlarang[sub] {
				return sub
			}
		}
	}
	return ""
}
