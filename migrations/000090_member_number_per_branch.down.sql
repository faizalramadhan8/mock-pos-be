-- Gagal kalau dua cabang sudah memakai nomor/email yang sama; disengaja,
-- karena kembali ke indeks global akan melanggar datanya.
ALTER TABLE members ADD UNIQUE KEY uk_members_email (email);
ALTER TABLE members DROP INDEX uk_members_branch_email;
ALTER TABLE members ADD UNIQUE KEY uk_members_member_number (member_number);
ALTER TABLE members DROP INDEX uk_members_branch_number;
