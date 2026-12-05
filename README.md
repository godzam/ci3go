# ci3go — gaya CodeIgniter 3 dalam Go (versi awal, 0.1)

Port bertahap dari godzam/codeigniter3-new. **Belum setara penuh**; lihat tabel di bawah.

## Mulai
    cp .env.example .env        # sesuaikan database
    go run ./cmd/server migrate
    ADMIN_PASSWORD='ganti-ini-8+' go run ./cmd/server admin "Admin" admin@contoh.id
    go run ./cmd/server

Butuh Go versi sesuai go.mod. Jalankan dari folder proyek (view dibaca dari application/views).

## Padanan
| CI3 | ci3go |
|---|---|
| $route['a/(:num)'] | a.Route("a/(:num)", "m/c/method/$1") |
| $this->db->where()->get('t') | c.DB.Where("id", 1).Get("t") |
| $this->input->post('x') | c.Post("x") |
| $this->load->view() | c.View("m/x", data) |
| $this->session->userdata() | c.Session.Userdata() |
| form_validation | libraries.NewValidation(c.DB, c.Post) |
| redirect() | c.Redirect() |
| dbforge | c.DB.CreateTable() |

## Cakupan
| Bagian | Sudah | Belum |
|---|---|---|
| Database | MySQL/MariaDB, PostgreSQL, SQLite; query builder, forge dasar, migrasi, transaksi | subquery, or_group_start, update_batch, replace, db utility, query cache, driver lain |
| Session | files, database, redis*, memory | memcached |
| Cache | file, redis*, memory, dummy | memcached |
| Library | form validation, pagination, table, upload, email*, encryption, zip* | image_lib, calendar, parser, profiler, typography, user_agent, ftp, trackback, xmlrpc, unit_test (pakai go test) |
| Helper | sebagian url, text, security, array, number, date, inflector | captcha, cookie, directory, download, file, form, html, language, path, string, typography, xml |
| Modul | login, register, logout, dashboard, pengguna (ubah role), role (ubah izin), keamanan login, audit log, health | CRUD generator, installer, settings/tema, menu & page builder, lupa password, verifikasi email, Google login, Turnstile, DataTables, export, buat/hapus role, DevelBar |

\* ada kodenya tetapi belum diuji.

Perbedaan lain: aturan blokir login memakai nilai default (5x = 1 jam, ke-3 = 1 hari), belum membaca tabel settings;
audit log belum menyimpan isi perubahan; izin yang dikelola hanya izin modul di atas.

## Jalan berdampingan dengan PHP
Set LEGACY_PHP_URL dan GO_PATHS (mis. `health,laporan`). Hanya awalan itu yang ditangani Go; sisanya diteruskan ke PHP.

- **Session tidak dibagi.** Login di Go tidak membuat login di PHP dan sebaliknya. Pindahkan dulu halaman publik/API;
  halaman yang butuh login dipindah bersamaan dengan auth.
- Di PHP, isi `$config['proxy_ips']` dengan IP server Go, agar blokir login tidak menganggap semua pengunjung satu IP.
- Backup database sebelum menjalankan `migrate` pada data asli.

## Alat konversi
    go run ./cmd/ci2go -src /path/web-ci3 -out draf

Hasilnya DRAF: method menjadi stub (501) dengan kode PHP sebagai komentar, route disalin, view diubah untuk pola
sederhana saja. Route dan view perlu diperiksa manual. Baca draf/LAPORAN.md.

## Tes
    go test ./...
    TEST_DB_DRIVER=mysqli TEST_DB_DSN='...database kosong...' go test ./application   # tes MENGHAPUS tabel
