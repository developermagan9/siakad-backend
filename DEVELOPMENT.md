# siakad-backend — panduan pengembangan

Backend API SIAKAD Universitas Sanata Dharma: **Go**, **go-chi**, **sqlx**, **MySQL 8.4**,
modular monolith mengikuti arsitektur `his-backend` (`cmd/`, `internal/application`,
`internal/router/restapi`, `internal/service`, `internal/storage`, `pkg/`). Aplikasi untuk
**satu kampus** dengan satu database (`siakad`).

Cakupan saat ini: **autentikasi lengkap** (login, refresh token berotasi, logout, sesi aktif,
penguncian akun, ganti/lupa/reset kata sandi), **RBAC** per endpoint, **manajemen pengguna**, dan
**manajemen peran & izin**. Modul akademik belum ada.

Skema database **tidak** ada di repo ini. Semua migrasi SQL dan runner Go-nya ada di repo
**siakad-migrations**. Aplikasi tidak pernah menjalankan DDL dan memakai akun database yang
hanya punya hak DML (`siakad_app`).

## Menjalankan lokal

Prasyarat: Docker, Go 1.22+.

```bash
# 1. Infrastruktur lokal: MySQL 8.4, Redis, Mailpit
cp .env.example .env               # opsional, untuk mengubah port
docker compose --env-file .env -f docker/compose.yaml up -d mysql redis mailpit

# 2. Database, skema, dan akun Super Admin pertama
(cd ../siakad-migrations && ./dev/local-setup.sh)

# 3. Backend (profil local: Redis untuk rate limit, Mailpit untuk email)
SIAKAD_PROFILE=local go run ./cmd/restapi
```

Akun awal dari `local-setup.sh` (**hanya lokal**): username `superadmin`, kata sandi `Siakad2026`.
Saat login pertama kata sandi wajib diganti.

| Layanan | Alamat |
|---|---|
| API | http://localhost:8080/api/v1 |
| Swagger UI | http://localhost:8080/swagger-ui.html |
| OpenAPI 3 | http://localhost:8080/v3/api-docs |
| Health (termasuk koneksi DB) | http://localhost:8080/actuator/health |
| MySQL | 127.0.0.1:3316 (root / `root_dev`) |
| Redis | 127.0.0.1:6389 |
| Mailpit (email reset kata sandi) | http://127.0.0.1:8035 |

Port sengaja tidak standar agar tidak bentrok dengan layanan lain di mesin dev.

### Membuat Super Admin di server

Kredensial tidak pernah ditaruh di migrasi. Setelah migrasi dijalankan:

```bash
SIAKAD_ADMIN_PASSWORD='kata-sandi-awal' ./siakad-admin create-superadmin \
  --username superadmin --full-name "Super Admin" --email admin@kampus.ac.id
# lokal: go run ./cmd/admin create-superadmin ...  (opsi --if-not-exists untuk idempoten)
```

Kata sandi dibaca dari `SIAKAD_ADMIN_PASSWORD` (atau stdin) agar tidak muncul di daftar proses.

## Autentikasi & sesi

| Aspek | Implementasi |
|---|---|
| Access token | JWT HS256, 15 menit, berisi `userId`, `username`, `sid` (ID sesi). Dikirim `Authorization: Bearer`. Di frontend hanya disimpan di memori |
| Refresh token | Acak 256-bit, cookie `siakad_refresh_token` (HttpOnly, SameSite=Strict, Path `/api/v1/auth`, Secure di prod). DB hanya menyimpan hash SHA-256 |
| Rotasi | Setiap `POST /auth/refresh` token lama ditandai `rotated_at` dan diganti. Token lama dipakai lagi **setelah** 10 detik → dianggap dicuri, seluruh sesi dicabut (`AUTH_REFRESH_REUSED`). Dipakai lagi **dalam** 10 detik (dua tab bersamaan) → `409 AUTH_REFRESH_STALE`, tidak ada yang dicabut, klien cukup mengulang |
| Sesi | Satu login = satu baris `user_session`. Umur maksimum 30 hari walau terus di-refresh. Pengguna bisa melihat dan mengakhiri sesinya (`/me/sessions`) |
| Principal per request | Setiap request terautentikasi memuat ulang user, status sesi, peran, dan izin dari DB. Menonaktifkan akun, mencabut sesi, atau mengubah izin peran **langsung** berlaku, tidak menunggu token kedaluwarsa |
| Penguncian | 5 kali gagal berturut-turut → akun terkunci 15 menit (`AUTH_ACCOUNT_LOCKED`); admin bisa membuka kunci. Ditambah rate limit per IP+username dan per IP (Redis bila aktif) |
| IP klien | `X-Forwarded-For` hanya dipercaya dari `http.trustedProxies`, sehingga rate limit dan audit log tidak bisa diakali dengan header palsu |
| Kata sandi | Argon2id. Kebijakan: 8–128 karakter, ada huruf dan angka, tidak memuat username, bukan kata sandi umum (`pkg/password/policy.go`, dicerminkan di frontend) |
| Kata sandi sementara | Akun baru dan reset oleh admin wajib ganti kata sandi; sampai diganti hanya `GET /me` dan `POST /me/password` yang bisa dipakai (`PASSWORD_CHANGE_REQUIRED`) |
| Lupa kata sandi | `POST /auth/password/forgot` selalu menjawab sama (tidak membocorkan akun mana yang ada). Tautan sekali pakai, 30 menit, dikirim lewat email di background. Reset mengakhiri semua sesi |
| Aktivasi akun mahasiswa | Akun dibuat bersama data mahasiswa (username = NIM, peran `MAHASISWA`, hash acak). Bila ada email dan mail aktif: tautan sekali pakai (`auth.activationTtl`, default 7 hari) dikirim **setelah** transaksi commit. Bila tidak: kata sandi sementara acak dikembalikan sekali di respons dan wajib diganti saat login. Tidak memakai tanggal lahir |
| Audit | Login (berhasil/gagal/terkunci), logout, ganti/reset kata sandi, dan semua perubahan pengguna/peran/data akademik dicatat di `audit_log` (append-only). Perubahan data dan audit-nya ditulis dalam **transaksi yang sama** |

## RBAC

- Izin didefinisikan di `pkg/permission` dan didaftarkan lewat migrasi (`permission`). Saat ini:
  `user:read`, `user:write`, `role:read`, `role:write`, `faculty:read`, `faculty:write`,
  `lecturer:read`, `lecturer:write`, `student:read`, `student:write`, `student:read_own`.
- Peran = kumpulan izin. `SUPER_ADMIN` (bawaan, tidak bisa diubah/dihapus) otomatis memiliki
  **semua** izin, termasuk izin yang ditambahkan nanti. `MAHASISWA` (bawaan) tidak bisa dihapus
  dan kodenya tetap, tetapi nama/deskripsi/izinnya boleh diubah Super Admin lewat UI
  (`ROLE_BUILTIN` untuk aksi yang ditolak).
- **Izin swalayan** (`permission.self_service = 1`, akhiran `_own`) hanya membuka data milik
  pemegangnya, mis. `student:read_own` → `GET /me/student`. Izin ini dikecualikan dari aturan
  anti-eskalasi di bawah, sehingga admin dengan `user:write` bisa memberi peran `MAHASISWA` walau
  tidak memiliki `student:read_own`. Jangan pernah menandai swalayan izin yang membuka data orang lain.
- Principal membawa `studentId` (LEFT JOIN `student`) agar frontend tahu akun terhubung ke mahasiswa.
- Setiap rute memeriksa izinnya sendiri: `middleware.RequirePermission(permission.UserWrite)`.
  Lihat ringkasan aturan akses di `internal/router/restapi/v1.go`.
- Aturan anti-eskalasi (di service, diuji di `internal/integration`):
  - hanya bisa memberi/mencabut peran yang seluruh izinnya Anda miliki; peran Super Admin hanya
    oleh Super Admin;
  - hanya bisa menambah/menghapus izin pada peran bila Anda sendiri memiliki izin itu;
  - akun Super Admin hanya bisa diubah oleh Super Admin;
  - tidak bisa mengubah peran/status, me-reset kata sandi, atau mencabut sesi akun sendiri lewat
    menu admin;
  - minimal satu Super Admin aktif harus tersisa.

## Endpoint

| Method | Path | Akses |
|---|---|---|
| POST | `/auth/login`, `/auth/refresh`, `/auth/logout` | publik |
| POST | `/auth/password/forgot`, `/auth/password/reset` | publik |
| GET | `/me` · POST `/me/password` | login (termasuk saat wajib ganti kata sandi) |
| GET | `/me/sessions` · POST `/me/sessions/revoke-others` · DELETE `/me/sessions/{id}` | login |
| GET | `/users` (page, size, sort, q, status, roleId) · `/users/{id}` · `/users/{id}/sessions` | `user:read` |
| POST/PATCH/PUT | `/users`, `/users/{id}`, `/users/{id}/roles`, `/users/{id}/status`, `/users/{id}/unlock`, `/users/{id}/reset-password`, `/users/{id}/revoke-sessions` | `user:read` + `user:write` |
| GET | `/permissions`, `/roles`, `/roles/{id}` | `role:read` |
| POST/PATCH/DELETE | `/roles`, `/roles/{id}` | `role:read` + `role:write` |
| GET | `/me/student` | `student:read_own` (404 `STUDENT_PROFILE_NOT_FOUND` bila akun tidak terhubung) |
| GET | `/faculties` (beserta prodinya) | `faculty:read` |
| POST/PATCH/DELETE | `/faculties`, `/faculties/{id}`, `/study-programs`, `/study-programs/{id}` | `faculty:read` + `faculty:write` |
| GET | `/study-programs` | salah satu: `faculty:read`, `student:read`, `lecturer:read` (pilihan di form) |
| GET | `/lecturers` (page, size, sort, q, studyProgramId, status) | salah satu: `lecturer:read`, `student:read` (pilihan dosen wali) |
| GET | `/lecturers/{id}` | `lecturer:read` |
| POST/PATCH | `/lecturers`, `/lecturers/{id}` | `lecturer:read` + `lecturer:write` |
| GET | `/students` (page, size, sort, q, studyProgramId, entryYear, status, advisorId) · `/students/{id}` | `student:read` |
| POST/PATCH | `/students`, `/students/{id}`, `/students/{id}/activation` | `student:read` + `student:write` |

Detail skema ada di `docs/openapi.json` (sumber tipe TypeScript frontend lewat `pnpm gen:api`).
`TestOpenAPIMatchesRoutes` gagal bila ada rute yang belum didokumentasikan atau sebaliknya.

Error selalu RFC 7807 (`application/problem+json`) dengan `code` stabil dan `traceId`; error
validasi membawa `errors[{field, message}]` yang dipetakan frontend ke kolom form.

## Konfigurasi (`config.yaml` & environment)

Konfigurasi dimuat dari `config.yaml` (+ `config-local.yaml` saat `SIAKAD_PROFILE=local`), dan
dapat di-override lewat environment variable. Template produksi: `config-template.yaml`.

| Variabel | Default lokal | Keterangan |
|---|---|---|
| `DB_URL` / `DB_HOST` / `DB_PORT` / `DB_NAME` | `localhost:3316/siakad` | Mendukung `jdbc:mysql://...` atau variabel terpisah |
| `DB_USER` / `DB_PASSWORD` | `siakad_app` / `siakad_app_dev` | Akun DML saja |
| `DB_POOL_SIZE` | `10` | `maxOpenConns` sqlx pool |
| `JWT_SECRET` | `dev-change-me-in-production` | **Wajib** ≥ 32 karakter acak di prod/staging (aplikasi menolak start) |
| `REDIS_ENABLED` / `REDIS_HOST` / `REDIS_PORT` / `REDIS_PASSWORD` | off / `localhost` / `6389` | Rate limit bersama antar-instance |
| `MAIL_ENABLED` / `MAIL_HOST` / `MAIL_PORT` / `MAIL_USERNAME` / `MAIL_PASSWORD` / `MAIL_FROM` | off / Mailpit `1035` | SMTP untuk email reset kata sandi |
| `FRONTEND_BASE_URL` | `http://localhost:5173` | Dasar tautan di email |
| `TRUSTED_PROXIES` | `127.0.0.1/32,::1/128` | CIDR reverse proxy yang `X-Forwarded-For`-nya dipercaya |
| `SERVER_PORT` | `8080` | |

Pengaturan auth lain (`auth.maxFailedLogins`, `lockoutDuration`, `sessionMaxAge`,
`refreshReuseGrace`, `passwordResetTtl`, `activationTtl`) ada di `config.yaml`.

## Akun database

| Akun | Hak | Dipakai oleh |
|---|---|---|
| `siakad_app` | DML pada `siakad` (dan `siakad_test` lokal) | backend |
| `siakad_migrator` | DDL pada `siakad` | siakad-migrations saja |

## Struktur (pola `his-backend`)

```
cmd/restapi/           entrypoint HTTP server + graceful shutdown
cmd/admin/             perintah sekali jalan (create-superadmin)
docs/                  spesifikasi OpenAPI 3 (/v3/api-docs) & Swagger UI
internal/
├── application/       composition root (Dependencies, AppServiceList)
├── httpx/             JSON, RFC 7807, decode + validasi request
├── middleware/        RequestID, ClientInfo, RequestLogger, Recoverer, SecurityHeaders,
│                      Authenticate, RequirePasswordChanged, RequirePermission
├── router/restapi/    chi router; auth, me, users, roles, faculties, lecturers, students
├── service/           logika bisnis per modul: auth, user, role, audit, faculty, lecturer, student
├── storage/           akses DB sqlx per modul: auth, user, role, audit, faculty, lecturer, student
└── integration/       tes integrasi HTTP + MySQL sungguhan
pkg/                   apperror, config, jwtauth, mysqldb (transaksi), password, permission,
                       principal, ratelimit, mailer, pagination, validator, clientip, dto, ...
```

Batas modul ditegakkan otomatis oleh `internal/architecture_test.go`: layer `router` tidak boleh
mengakses `storage`, `service/<modul>` hanya boleh mengakses `storage/<modul>` miliknya sendiri,
dan `pkg/` tidak boleh mengimpor `internal/`. Antar-modul berkomunikasi lewat interface yang
dideklarasikan di sisi pemakai (contoh: `service/user` memakai `credentialManager` yang
diimplementasikan `service/auth`; `service/student` membuat akun lewat `accountManager`
(`service/user.CreateLinkedAccount`) dan aktivasi lewat `activator` (`service/auth`), semuanya dalam
satu transaksi).

**Transaksi** dibawa lewat context (`mysqldb.Storage.WithTx`): semua method storage dari modul
mana pun yang dipanggil dengan context itu ikut transaksi yang sama.

### Menambah modul baru (pola)

1. Migrasi tabel + izin baru di siakad-migrations (`INSERT INTO permission ...`).
2. Konstanta izin di `pkg/permission`.
3. `pkg/dto/<modul>`, `internal/storage/<modul>`, `internal/service/<modul>` (+ `storageinterface.go`),
   `internal/router/restapi/<modul>` dengan `RequirePermission` per rute.
4. Daftarkan service di `internal/application/service.go` dan rute di `internal/router/restapi/v1.go`.
5. Tambahkan path ke `docs/openapi.json`, lalu `pnpm gen:api` di frontend.

## Deploy ke VPS (CI/CD)

Push ke `main` → GitHub Actions (`.github/workflows/ci.yml`): test → build image Docker → kirim ke
VPS lewat SSH → ganti container backend → cek `/actuator/health`. Bila tidak sehat, otomatis
**rollback** ke versi sebelumnya. Pull request hanya menjalankan test.

| | |
|---|---|
| URL API | `https://siakad-api.43-156-248-133.sslip.io` (Caddy di host, HTTPS otomatis) |
| Server | `/opt/siakad`: `compose.yaml` (MySQL 8.4 + backend), `config.yaml`, `.env` (rahasia, hanya di server), `bin/deploy.sh`, `state/` (tag aktif + `deploy.log`) |
| Sumber file server | `deploy/vps/` di repo ini (tanpa rahasia). Ubah di sini, lalu salin manual ke server |
| User CI | `siakad-deploy` (grup docker, tanpa kata sandi). Kunci SSH-nya dibatasi *forced command* `bin/ci-entry.sh`: hanya `load`, `migrate`, `backend`, `rollback`, `status` |
| Secret GitHub | `VPS_HOST`, `VPS_SSH_KEY` (kunci privat CI), `VPS_KNOWN_HOSTS` (host key server) — di repo backend dan migrations |
| Mail / Redis | Mati: aktivasi akun memakai kata sandi sementara; rate limit di memori (satu instance) |
| Frontend (Vercel) | Vercel mem-proxy `/api/*` ke API ini dengan header `x-siakad-proxy-secret`. Hanya request dengan secret itu yang `X-Real-IP`-nya dipercaya Caddy (`deploy/vps/caddy/`), sehingga rate limit & audit memakai IP asli pengunjung |

Urutan rilis bila ada perubahan skema: merge **siakad-migrations** dulu (workflow-nya menjalankan
`deploy.sh migrate`), baru backend. Migrasi harus kompatibel dengan backend versi lama (expand → contract).

Perintah di server (sebagai admin):

```bash
sudo -u siakad-deploy /opt/siakad/bin/deploy.sh status      # tag aktif + health
sudo -u siakad-deploy /opt/siakad/bin/deploy.sh rollback    # kembali ke versi sebelumnya
sudo tail -50 /opt/siakad/state/deploy.log
sudo docker logs --tail 100 siakad-backend
```

Super Admin pertama dibuat sekali dengan `siakad-admin create-superadmin` di dalam image backend
(kata sandi acak, wajib diganti saat login pertama). Cadangan database belum dijadwalkan.

## Perintah

```bash
go test ./...                 # unit test, cek batas modul, dan kecocokan OpenAPI vs rute
make test-integration         # tes integrasi ke MySQL lokal (database siakad_test)
go vet ./...                  # analisis statis Go
gofmt -w .                    # format kode Go
go build ./cmd/restapi        # build binary
docker build -t siakad-backend .
```

### Tes integrasi

`internal/integration` menjalankan router sungguhan terhadap database `siakad_test` (dibuat oleh
`siakad-migrations/dev/setup-local-db.sql`), dengan jam dan mailer palsu agar penguncian,
kedaluwarsa token, dan email reset bisa diuji. Isi database dikosongkan setiap test.

```bash
(cd ../siakad-migrations && DB_NAME=siakad_test ./bin/siakad-migrations migrate)
make test-integration
```

## Belum dikerjakan

- Modul akademik lanjutan: kurikulum & mata kuliah, periode akademik, kelas & jadwal, KRS, nilai, dst.
- Akun login dosen (kolom `lecturer.user_id` sudah ada, belum dipakai) dan impor massal mahasiswa
- Pembersihan berkala baris `refresh_token`/`user_session`/`password_reset_token` yang sudah kedaluwarsa
- Cache principal (Redis) bila beban per request perlu diturunkan
- MFA untuk admin dan SSO kampus (fase lanjut, lihat dokumen 06)
- Job CI untuk tes integrasi (perlu MySQL + checkout siakad-migrations)
