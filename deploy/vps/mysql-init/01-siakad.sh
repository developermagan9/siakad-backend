#!/bin/sh
# Dijalankan SEKALI saat volume MySQL masih kosong: database + akun aplikasi (DML) dan migrator (DDL).
set -eu
mysql -uroot -p"$MYSQL_ROOT_PASSWORD" <<SQL
CREATE DATABASE IF NOT EXISTS siakad CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE USER IF NOT EXISTS 'siakad_app'@'%' IDENTIFIED BY '${SIAKAD_APP_DB_PASSWORD}';
GRANT SELECT, INSERT, UPDATE, DELETE ON siakad.* TO 'siakad_app'@'%';
CREATE USER IF NOT EXISTS 'siakad_migrator'@'%' IDENTIFIED BY '${SIAKAD_MIGRATOR_DB_PASSWORD}';
GRANT ALL PRIVILEGES ON siakad.* TO 'siakad_migrator'@'%';
FLUSH PRIVILEGES;
SQL
