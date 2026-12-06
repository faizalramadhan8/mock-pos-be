package middleware

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/faizalramadhan/pos-be/internal/application/dto"
	"github.com/faizalramadhan/pos-be/internal/domain/entity"
	"github.com/faizalramadhan/pos-be/pkg/util"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// Cabang aktif per permintaan (Tahap 2b multi-cabang, 5 Des 2026).
//
// SATU-SATUNYA tempat yang memutuskan data cabang mana yang boleh disentuh
// sebuah permintaan POS. Handler membacanya lewat CabangID(c); repository
// menyaring dengan id itu. Jangan menentukan cabang dari body/query di
// handler mana pun: kasir yang bisa memilih cabang lewat request bisa
// membaca data cabang lain.
//
//   karyawan (admin/staff/cashier) → users.branch_id, TIDAK bisa diganti.
//                                    Alamat cabang lain → 403.
//   superadmin                     → cabang dari alamat (<slug>.tbksanti.id),
//                                    lalu header X-Cabang (slug), lalu cabang
//                                    bawaan (legacy_location 'store' = Bekasi).
//   role lain (customer, admin toko online) → 403 di rute POS.
//
// Wajib dipasang SETELAH middleware auth (butuh c.Locals("session")).

const localCabang = "cabang"

// slugDariHost — lihat util.SlugDariHost (satu aturan dengan toko online).
func slugDariHost(host string) string { return util.SlugDariHost(host) }

type cacheCabang struct {
	mu      sync.RWMutex
	bySlug  map[string]entity.Branch
	byID    map[string]entity.Branch
	bawaan  string
	isiPada time.Time
	user    map[string]userCabang
}

type userCabang struct {
	branchID string
	role     string
	aktif    bool
	dicabut  *time.Time
	pada     time.Time
}

var cc = &cacheCabang{user: map[string]userCabang{}}

// gagalDB — pembacaan akun terakhir gagal karena database, bukan karena
// akunnya tidak ada. Dipakai periksaAkun untuk menjawab 503, bukan 401:
// 401 membuat FE menghapus token (cookie bersama, semua alamat).
var gagalDB atomic.Bool

// muatCabang — daftar cabang di-cache 60 detik. Cabang jarang berubah, dan
// ini dibaca di setiap permintaan POS.
func muatCabang(db *gorm.DB) {
	cc.mu.RLock()
	segar := time.Since(cc.isiPada) < time.Minute && cc.byID != nil
	cc.mu.RUnlock()
	if segar {
		return
	}
	var rows []entity.Branch
	if err := db.Session(&gorm.Session{NewDB: true}).Find(&rows).Error; err != nil {
		return
	}
	bySlug := map[string]entity.Branch{}
	byID := map[string]entity.Branch{}
	bawaan := ""
	for _, b := range rows {
		bySlug[b.Slug] = b
		byID[b.ID] = b
		if b.LegacyLocation != nil && *b.LegacyLocation == "store" {
			bawaan = b.ID
		}
	}
	cc.mu.Lock()
	cc.bySlug, cc.byID, cc.bawaan, cc.isiPada = bySlug, byID, bawaan, time.Now()
	cc.mu.Unlock()
}

// LupakanCabangUser — dipanggil saat cabang/role user berubah, supaya
// pemindahan karyawan langsung berlaku, bukan setelah cache kedaluwarsa.
func LupakanCabangUser(userID string) {
	cc.mu.Lock()
	delete(cc.user, userID)
	cc.mu.Unlock()
}

// LupakanDaftarCabang — dipanggil setelah cabang dibuat/diubah.
func LupakanDaftarCabang() {
	cc.mu.Lock()
	cc.isiPada = time.Time{}
	cc.mu.Unlock()
}

func cabangUser(db *gorm.DB, userID string) (userCabang, bool) {
	cc.mu.RLock()
	u, ada := cc.user[userID]
	cc.mu.RUnlock()
	// 30 detik: cukup meredam beban (dibaca di SETIAP permintaan), cukup
	// singkat supaya akun yang dinonaktifkan berhenti hampir seketika.
	if ada && time.Since(u.pada) < 30*time.Second {
		return u, true
	}
	var row struct {
		BranchID      *string
		Role          string
		IsActive      bool
		SesiDicabutAt *time.Time
	}
	if err := db.Session(&gorm.Session{NewDB: true}).Table("users").
		Select("branch_id, role, is_active, sesi_dicabut_at").Where("id = ? AND deleted_at IS NULL", userID).Scan(&row).Error; err != nil {
		// Database bermasalah (restart, pool penuh) BUKAN berarti akunnya
		// tidak ada. Pakai catatan lama kalau masih ada (maks. 10 menit),
		// supaya gangguan sebentar tidak membuat semua orang keluar.
		if ada && time.Since(u.pada) < 10*time.Minute {
			return u, true
		}
		gagalDB.Store(true)
		return userCabang{}, false
	} else if row.Role == "" {
		return userCabang{}, false
	}
	gagalDB.Store(false)
	u = userCabang{role: row.Role, aktif: row.IsActive, dicabut: row.SesiDicabutAt, pada: time.Now()}
	if row.BranchID != nil {
		u.branchID = *row.BranchID
	}
	cc.mu.Lock()
	cc.user[userID] = u
	cc.mu.Unlock()
	return u, true
}

func tolak(c *fiber.Ctx, status int, pesan string) error {
	return c.Status(status).JSON(dto.ApiResponse{Code: status, Message: pesan, Error: pesan})
}

// CabangAktif — middleware penentu cabang untuk rute POS.
func CabangAktif(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		claims, _ := c.Locals("session").(*dto.JWTClaims)
		if claims == nil || claims.ID == "" {
			return tolak(c, fiber.StatusUnauthorized, "Sesi tidak valid")
		}
		muatCabang(db)
		u, ok := cabangUser(db, claims.ID)
		if !ok {
			return tolak(c, fiber.StatusUnauthorized, "Sesi tidak valid")
		}
		slugAlamat := slugDariHost(c.Hostname())

		// Kunci baca HANYA selama memilih cabang, dilepas sebelum c.Next().
		// Dulu `defer RUnlock()` menahannya sepanjang handler; RBAC per rute
		// di dalam c.Next() mengambil kunci yang sama lagi (periksaAkun →
		// cabangUser), dan begitu ada penulis yang menunggu, semua permintaan
		// berhenti selamanya (temuan peninjau 5 Des 2026).
		cabang, status, pesan := pilihCabang(u, slugAlamat, c.Get("X-Cabang"))
		if status != 0 {
			return tolak(c, status, pesan)
		}
		c.Locals(localCabang, cabang)
		return c.Next()
	}
}

func pilihCabang(u userCabang, slugAlamat, header string) (entity.Branch, int, string) {
	cc.mu.RLock()
	defer cc.mu.RUnlock()
	{
		var cabang entity.Branch
		switch u.role {
		case "admin", "staff", "cashier":
			b, ada := cc.byID[u.branchID]
			if u.branchID == "" || !ada {
				return entity.Branch{}, fiber.StatusForbidden, "Akun ini belum punya cabang. Minta superadmin mengaturnya di Pengaturan → Tim."
			}
			if slugAlamat != "" && slugAlamat != b.Slug {
				return entity.Branch{}, fiber.StatusForbidden, "Akun ini untuk cabang " + b.Area
			}
			if !b.IsActive {
				return entity.Branch{}, fiber.StatusForbidden, "Cabang " + b.Area + " sedang dinonaktifkan"
			}
			cabang = b
		case "superadmin":
			slug := slugAlamat
			if slug == "" {
				slug = strings.ToLower(strings.TrimSpace(header))
			}
			if slug != "" {
				b, ada := cc.bySlug[slug]
				if !ada {
					return entity.Branch{}, fiber.StatusNotFound, "Cabang " + slug + " tidak ditemukan"
				}
				cabang = b
			} else {
				b, ada := cc.byID[cc.bawaan]
				if !ada {
					return entity.Branch{}, fiber.StatusInternalServerError, "Cabang bawaan belum ada"
				}
				cabang = b
			}
		default:
			return entity.Branch{}, fiber.StatusForbidden, "Halaman ini khusus karyawan toko"
		}
		return cabang, 0, ""
	}
}

// CabangID — id cabang aktif. Kosong hanya kalau rute lupa memasang
// CabangAktif; repository yang menerima id kosong menolak (lihat
// repository.DiCabang), jadi lupa memasangnya gagal keras, bukan bocor.
func CabangID(c *fiber.Ctx) string {
	if b, ok := c.Locals(localCabang).(entity.Branch); ok {
		return b.ID
	}
	return ""
}

// Cabang — cabang aktif lengkap (nama, legacy_location, dst).
func Cabang(c *fiber.Ctx) (entity.Branch, bool) {
	b, ok := c.Locals(localCabang).(entity.Branch)
	return b, ok
}

// ─── Pemeriksaan akun di setiap permintaan (temuan keamanan 5 Des 2026) ──

var dbSesi *gorm.DB

// PasangDBSesi — dipanggil sekali saat router dipasang. Tanpa ini
// allowRole hanya memeriksa tanda tangan token (perilaku lama).
func PasangDBSesi(db *gorm.DB) { dbSesi = db }

// TolakanSementara — penolakan karena database sedang bermasalah. allowRole
// menjawabnya dengan 503 (coba lagi), bukan 401 (sesi tidak sah).
const TolakanSementara = "Server sedang sibuk, coba lagi sebentar"

// periksaAkun — token sah secara kriptografi belum tentu milik akun yang
// masih boleh masuk. Token berlaku setahun; tanpa pemeriksaan ini kasir
// yang dinonaktifkan, admin yang diturunkan, atau akun yang password-nya
// di-reset karena token dicuri tetap bisa bekerja dengan token lamanya.
// Mengembalikan role dari DATABASE (bukan dari token) atau pesan tolak.
func periksaAkun(claims *dto.JWTClaims) (string, string) {
	if dbSesi == nil {
		return claims.Role, ""
	}
	u, ok := cabangUser(dbSesi, claims.ID)
	if !ok {
		if gagalDB.Load() {
			return "", TolakanSementara
		}
		return "", "Akun tidak ditemukan"
	}
	if !u.aktif {
		return "", "Akun dinonaktifkan"
	}
	if u.dicabut != nil && (claims.IssuedAt == nil || claims.IssuedAt.Time.Before(*u.dicabut)) {
		return "", "Sesi berakhir, silakan masuk lagi"
	}
	return u.role, ""
}
