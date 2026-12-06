-- Tahap 1 multi-cabang (disepakati 24 Nov + 2 Des 2026): tabel cabang.
--
-- Belum ada yang bergantung pada tabel ini selain landing page tbksanti.id,
-- yang hanya MEMBACA alamat, jam buka, WA, dan titik peta. Produk, pesanan,
-- dan stok masih memakai `location` sampai Tahap 2.
--
-- `legacy_location` adalah jembatan ke kolom `location` lama (`store` =
-- Bekasi, `home` = Cilangkap). Tahap 2 memakainya untuk mengisi `branch_id`
-- di tabel-tabel lain; setelah itu kolom ini boleh dihapus.
--
-- Isi awal diambil dari pengaturan yang SUDAH diisi Bu Santi, bukan
-- dikarang. Yang diutamakan adalah data yang memang sudah publik: alamat +
-- telepon di struk (settings POS) untuk Bekasi, nomor WA storefront untuk
-- Cilangkap. Alamat jemput kurir hanya cadangan. Jam buka dan foto sengaja
-- NULL: belum pernah ada datanya, dan landing page tidak menampilkan apa pun
-- untuk isian kosong.
--
-- Cilangkap adalah toko RUMAH. Alamat dan titiknya tetap disalin supaya
-- lengkap untuk Tahap 3, tapi endpoint publik TIDAK mengirim alamat/peta
-- cabang bertipe `online` (lihat BranchService.Public).
CREATE TABLE branches (
  id              VARCHAR(36)   NOT NULL PRIMARY KEY,
  slug            VARCHAR(40)   NOT NULL,
  name            VARCHAR(120)  NOT NULL,
  area            VARCHAR(60)   NOT NULL,
  type            VARCHAR(10)   NOT NULL,
  legacy_location VARCHAR(10)   NULL,
  address         TEXT          NULL,
  phone           VARCHAR(20)   NULL,
  latitude        DECIMAL(10,7) NULL,
  longitude       DECIMAL(10,7) NULL,
  opening_hours   VARCHAR(300)  NULL,
  photo_url       VARCHAR(500)  NULL,
  pickup_enabled  TINYINT(1)    NOT NULL DEFAULT 0,
  is_active       TINYINT(1)    NOT NULL DEFAULT 1,
  sort_order      INT           NOT NULL DEFAULT 0,
  created_at      DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at      DATETIME      NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uq_branches_slug (slug),
  UNIQUE KEY uq_branches_legacy_location (legacy_location),
  CONSTRAINT chk_branches_type CHECK (type IN ('offline','online','hybrid'))
);

-- Bekasi: toko fisik + (nanti) online.
INSERT INTO branches (id, slug, name, area, type, legacy_location, address, phone, latitude, longitude, sort_order)
SELECT UUID(), 'bekasi',
       -- Nama dari Pengaturan POS dulu: itulah yang selama ini tercetak di
       -- struk, dan nama cabang kini dipakai sebagai kepala struk.
       COALESCE(NULLIF(TRIM(s.store_name), ''), NULLIF(TRIM(e.store_name), ''), 'Toko Bahan Kue Santi'),
       'Bekasi', 'hybrid', 'store',
       COALESCE(NULLIF(TRIM(s.store_address), ''), NULLIF(TRIM(e.store_pickup_address), '')),
       COALESCE(NULLIF(TRIM(s.store_phone), ''), NULLIF(TRIM(e.store_pickup_phone), '')),
       e.store_pickup_latitude, e.store_pickup_longitude, 1
FROM (SELECT 1 AS x) one
LEFT JOIN ecom_settings e ON e.location = 'store'
LEFT JOIN (SELECT store_name, store_address, store_phone FROM settings ORDER BY created_at LIMIT 1) s ON 1 = 1;

-- Cilangkap: online saja (toko rumah, Tobaku Kaya Bersama).
INSERT INTO branches (id, slug, name, area, type, legacy_location, address, phone, latitude, longitude, sort_order)
SELECT UUID(), 'cilangkap',
       COALESCE(NULLIF(TRIM(e.store_name), ''), 'Tobaku Kaya Bersama'),
       'Cilangkap', 'online', 'home',
       NULLIF(TRIM(e.store_pickup_address), ''),
       COALESCE(NULLIF(TRIM(e.wa_contact_number), ''), NULLIF(TRIM(e.store_pickup_phone), '')),
       e.store_pickup_latitude, e.store_pickup_longitude, 2
FROM (SELECT 1 AS x) one
LEFT JOIN ecom_settings e ON e.location = 'home';
