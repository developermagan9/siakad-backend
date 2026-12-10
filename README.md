# siakad-backend

Backend API SIAKAD Universitas Sanata Dharma: Go, go-chi, sqlx, MySQL 8.4.

Fitur: autentikasi (login, refresh token berotasi, sesi aktif, penguncian akun, ganti/lupa/reset
kata sandi), RBAC per endpoint, manajemen pengguna dan peran.

## Menjalankan lokal

```bash
docker compose -f docker/compose.yaml up -d mysql redis mailpit
(cd ../siakad-migrations && ./dev/local-setup.sh)   # skema + akun superadmin / Siakad2026
SIAKAD_PROFILE=local go run ./cmd/restapi           # http://localhost:8080
```

Swagger UI: http://localhost:8080/swagger-ui.html · Email (Mailpit): http://127.0.0.1:8035

## Perintah

```bash
go test ./...           # unit test, cek batas modul, OpenAPI vs rute
make test-integration   # tes integrasi ke MySQL (database siakad_test)
```

Detail arsitektur, konfigurasi, dan pola modul baru: [DEVELOPMENT.md](DEVELOPMENT.md).
