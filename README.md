# siakad-backend

Backend API untuk **SIAKAD (Sistem Informasi Akademik) Universitas Sanata Dharma**.

Project ini terdiri dari tiga repositori: **siakad-backend** (API), **siakad-frontend** (aplikasi
web), dan **siakad-migrations** (skema database).

## Cakupan

- **Autentikasi**: masuk dengan username, NIM/NIP, atau email; refresh token berotasi dengan deteksi
  pencurian token; sesi aktif per perangkat; penguncian akun setelah gagal berulang; ganti, lupa,
  dan reset kata sandi lewat email.
- **Otorisasi (RBAC)**: peran adalah kumpulan izin yang diperiksa di setiap endpoint, dengan aturan
  anti-eskalasi hak akses dan peran Super Admin bawaan.
- **Manajemen pengguna & peran**, dengan audit log yang tidak dapat diubah.

Modul akademik (kurikulum, kelas & jadwal, KRS, presensi, nilai) menyusul.

## Teknologi

Go · go-chi · sqlx · MySQL 8.4 · Redis · JWT · Argon2id · OpenAPI 3

## Arsitektur

Modular monolith dengan lapisan router → service → storage per modul; batas antarmodul diperiksa
otomatis oleh test. Spesifikasi OpenAPI menjadi kontrak sekaligus sumber tipe TypeScript untuk
frontend.

Panduan pengembangan: [DEVELOPMENT.md](DEVELOPMENT.md).
