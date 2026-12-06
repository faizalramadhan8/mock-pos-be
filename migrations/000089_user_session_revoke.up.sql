-- Pencabutan sesi (5 Des 2026, temuan tinjauan keamanan).
--
-- Token login berlaku SETAHUN dan dulu tidak pernah dicek ulang: password
-- yang di-reset (mis. karena token dicuri) tidak membatalkan token lama.
-- Token yang diterbitkan SEBELUM `sesi_dicabut_at` ditolak middleware.
ALTER TABLE users ADD COLUMN sesi_dicabut_at DATETIME NULL;
