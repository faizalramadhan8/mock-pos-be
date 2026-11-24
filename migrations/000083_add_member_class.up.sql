-- Kelas member: Platinum, Gold, Silver.
--
-- Bu Santi 4 Nov 2026: "member ada klasifikasinya, ada 3 model customer:
-- Platinum, Gold, Silver", dan dia sendiri yang menandai siapa masuk mana
-- lewat daftar member ("nanti saya yang tinggal klik").
--
-- Ditandai MANUAL, bukan dihitung dari belanja. Itu keputusannya sendiri:
-- yang dia nilai bukan cuma nominal, tapi juga siapa yang berpotensi jadi
-- reseller. Jangan menambahkan penghitungan otomatis tanpa memintanya dulu.
--
-- NULL = belum dikelompokkan, dan itu keadaan wajar untuk sebagian besar
-- dari 289 member yang sudah ada. Jangan diisi nilai bawaan: "semua orang
-- Silver" membuat tier Silver tidak ada bedanya dengan tier Semua Member.
ALTER TABLE members
  ADD COLUMN member_class VARCHAR(20) NULL AFTER points;

CREATE INDEX idx_members_class ON members(member_class);
