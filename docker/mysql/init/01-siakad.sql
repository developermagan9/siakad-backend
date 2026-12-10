-- Dijalankan sekali oleh image MySQL saat volume masih kosong (HANYA lokal).
-- Skema dibuat oleh siakad-migrations, bukan di sini.
-- Sama dengan siakad-migrations/dev/setup-local-db.sql.

CREATE DATABASE IF NOT EXISTS siakad CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS siakad_test CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;

-- Akun aplikasi (backend): DML saja, tidak bisa mengubah skema.
CREATE USER IF NOT EXISTS 'siakad_app'@'%' IDENTIFIED BY 'siakad_app_dev';
GRANT SELECT, INSERT, UPDATE, DELETE ON siakad.* TO 'siakad_app'@'%';
GRANT SELECT, INSERT, UPDATE, DELETE ON siakad_test.* TO 'siakad_app'@'%';

-- Akun migrasi (siakad-migrations): DDL.
CREATE USER IF NOT EXISTS 'siakad_migrator'@'%' IDENTIFIED BY 'migrator_dev';
GRANT ALL PRIVILEGES ON siakad.* TO 'siakad_migrator'@'%';
GRANT ALL PRIVILEGES ON siakad_test.* TO 'siakad_migrator'@'%';

FLUSH PRIVILEGES;
