-- Nomor member dan email member unik PER CABANG (5 Des 2026). Member ikut
-- cabang dan cabang baru mulai kosong; dengan indeks global, nomor/email
-- yang sudah dipakai di Bekasi membuat pendaftaran di cabang lain gagal 500.
-- Indeks baru dibuat dulu supaya tidak ada jeda tanpa penjaga.
ALTER TABLE members ADD UNIQUE KEY uk_members_branch_number (branch_id, member_number);
ALTER TABLE members DROP INDEX uk_members_member_number;
ALTER TABLE members ADD UNIQUE KEY uk_members_branch_email (branch_id, email);
ALTER TABLE members DROP INDEX uk_members_email;
