# ci3go — starter bergaya CodeIgniter 3, ditulis dalam Go

Port dari [godzam/codeigniter3-new](https://github.com/godzam/codeigniter3-new). Starter ini berjalan
**sepenuhnya dengan Go, tanpa PHP**. Bila sebagian aplikasi Anda masih PHP, keduanya bisa jalan berdampingan
dengan database yang sama.

## Mulai cepat

**Docker** (server + MariaDB):

    docker compose up -d --build      # lalu buka http://localhost:8080/

**Tanpa Docker** (butuh Go sesuai `go.mod`; jalankan dari folder proyek):

    go run ./cmd/server               # lalu buka http://localhost:8080/

Pertama kali dibuka, halaman `/install` menanyakan database (MySQL/MariaDB, PostgreSQL, atau SQLite), membuat
tabel, dan akun administrator. Setelah ada akun, installer menutup sendiri.

Lewat terminal:

    cp .env.example .env              # isi DB_DRIVER dan DB_DSN
    go run ./cmd/server migrate
    ADMIN_PASSWORD='ganti-ini' go run ./cmd/server admin "Admin" admin@contoh.id
    go run ./cmd/server

Semua pengaturan lingkungan dijelaskan di [.env.example](.env.example).

## Server sungguhan

    go build -o server ./cmd/server

Salin `server` dan `assets/` ke server (view, termasuk milik tiap modul, sudah ikut di dalam binary; folder
`application/views/` hanya perlu bila ingin menimpa tampilan), lalu buat `.env` dengan `CI_ENV=production`,
`BASE_URL`, `DB_DRIVER`, `DB_DSN`. Di production installer mati kecuali `INSTALLER_ENABLED=true`.
Pasang di belakang reverse proxy ber-HTTPS dan isi `TRUST_PROXY=true`.

## Perintah console

    server migrate                    buat/perbarui tabel
    server seed users                 data awal (ditolak di production)
    server admin "Nama" email         super admin baru (password dari env ADMIN_PASSWORD)
    server prune                      bersihkan log audit lama, blokir kedaluwarsa, token (pasang di cron)
    server unblock <ip|email|all>     buka blokir login
    server mailtest email             uji email
    server health                     periksa server yang sedang jalan
    server make:crud <key> ...        tulis modul CRUD sebagai kode Go (lihat bagian "Modul")

## Fitur starter

Login, daftar, lupa password, verifikasi email, Google login, Cloudflare Turnstile, pembatas login ·
pengguna, role dan izin · pengaturan dan tema (terang/gelap) · menu builder · page builder ·
CRUD generator (modul dinamis atau kode Go lengkap dengan RBAC; upload gambar/file, aturan validasi, export CSV/Excel/PDF) · audit log ·
installer · `/health` dan `/health/ready`.

## Modul (satu package per fitur)

Seperti `application/modules` di HMVC CI3, tiap fitur adalah **satu folder = satu package Go** yang berdiri sendiri:

    application/modules/buku/
      module.go        pendaftaran: rute, izin RBAC, menu, migrasi, view   (func Module() application.Module)
      controller.go    index, form, remove, export
      model.go         struct bertipe + Find/Create/Update/Delete
      views/           index.html, form.html (ikut di binary lewat go:embed)
      buku_test.go     tes CRUD dan RBAC lewat HTTP sungguhan

Inti (`application/`) tidak mengimpor modul mana pun; modul hanya mengisi `application.Module`.
Menambah modul: salin foldernya ke `application/modules/` dan tambahkan `buku.Module()` di `modules/modules.go`
(modul hasil generator ditambahkan otomatis lewat `modules/generated.go`). Menghapus: hapus barisnya dan foldernya.
Memperbaiki satu fitur berarti membuka satu folder; menyalinnya ke aplikasi lain ikut membawa izin, menu, dan migrasinya.

Bawaan: `auth`, `users`, `roles`, `settings`, `menus`, `pages`, `security`, `audit`, `crud` (CRUD dinamis),
`generator`, `dashboard`, `install`, `health`, `welcome`, `example`.

Nama view diawali nama modul (`c.View("buku/index", ...)`). Untuk mengubah tampilan tanpa menyentuh modul,
taruh file di `application/views/<modul>/<nama>.html` (folder di disk menang atas view bawaan modul).

### CRUD generator: menulis kode Go lengkap

Generator web (`/admin/generator`) membuat modul **dinamis** (definisi JSON di database, rute `admin/c/<key>`),
cocok untuk data sederhana tanpa compile ulang. Bila butuh kode yang bisa diubah, jadikan **modul Go**:

    server make:crud buku --title=Buku --fields="judul:text*!,penulis:text,kategori:select*=fiksi:Fiksi|nonfiksi:Non Fiksi,harga:number*,terbit:date,sampul:image"
    server make:crud buku --spec=buku.json        # definisi JSON sama dengan generator web/PHP
    server make:crud buku --from-db --release     # ubah modul dinamis yang sudah ada jadi kode

atau klik **Tulis kode Go** di halaman generator (hanya super admin, hanya di mesin pengembang, tidak di production).
Hasilnya folder modul di atas, dengan:

- **RBAC**: izin `buku.view/create/edit/delete/export` muncul di halaman Role, dicek `application.Require(...)`
  di tiap rute, tombol dan menu disembunyikan bila tidak berizin, admin otomatis mendapat semua izin lewat migrasi.
- **Controller**: validasi aturan CI3 (`required|min_length[3]|is_unique`, `phone_id`, dst.), upload gambar/file
  (dikompres dan dicek isinya), pilihan dari tabel lain, export CSV/Excel/PDF, audit log tiap tambah/ubah/hapus.
- **Model**: struct bertipe per kolom, bukan `map`. **View**: Bootstrap 5, CSRF, pencarian, urut, halaman.
- **Tes**: `buku_test.go` menjalankan alur CRUD, validasi, unik, export, dan pembatasan izin.

Setelah ditulis: `go build ./... && go test ./application/modules/buku/`, lalu `server migrate`. Jika berasal dari
modul dinamis, tombol **Lepas definisi dinamis** (atau `--release`) menghapus definisinya agar tidak dobel; tabel dan
data tetap. Folder hasil generator bertanda `// ci3go:generated` di baris pertama `module.go`; boleh diedit tangan,
dan `make:crud ... --force` menimpanya lagi.

## Padanan CI3

| CI3 | ci3go |
|---|---|
| `$route['a/(:num)']` | `a.Route("a/(:num)", "m/c/method/$1")` |
| controller | `a.Controller("m/c", core.Methods{"index": fn})` |
| `$this->input->post('x')` | `c.Post("x")` |
| `$this->load->view()` | `c.View("m/x", data)` (html/template) |
| `$this->session->userdata()` | `c.Session.Userdata()` |
| `redirect()` | `c.Redirect()` |
| `$this->db->where()->get('t')` | `c.DB.Where("id", 1).Get("t")` |
| `or_group_start`, `not_like`, `update_batch`, `replace` | `OrGroupStart`, `NotLike`, `UpdateBatch`, `Replace` |
| subquery | `WhereInSub`, `WhereSub`, `FromSub`, `SelectSub` |
| `cache_on()` | `c.DB.Cached(c.App.Cache, ttl)`, `database.CacheDeleteAll` |
| `dbforge` | `CreateTable`, `AddColumn`, `ModifyColumn`, `DropColumn`, `RenameTable` |
| `dbutil` | `ListTables`, `OptimizeTable`, `CSVFromQuery`, `XMLFromQuery`, `Backup` (MySQL, SQLite) |
| `form_validation`, `callback_x` | `libraries.NewValidation(c.DB, c.Post)`, `SetCallback` |
| `$this->output->cache()` | `core.CacheOutput(ttl, handler)` |
| `csrf_exclude_uris` | `a.CSRFExclude` |
| webhook / `xmlrpcs` | `a.Mount("xmlrpc", libraries.RPCServer{...})` |

### Library (`system/libraries`)

`Email`, `FormValidation`, `Pagination`, `Table`, `Upload`, `Zip`, `Encryption`, `RateLimiter`, `Calendar`,
`ImageLib` (resize, crop, rotate, watermark), `Parser`, `UserAgent`, `Cart`, `FTP`/FTPS, `RPCCall`/`RPCServer`,
`SendTrackback`/`ReceiveTrackback`, `Lang`, `Benchmark`, `UnitTest`.
Profiler CI3 = toolbar di bawah halaman saat `CI_ENV=development`.

### Helper (`system/helpers`)

url, form, html, string, text, typography, file, directory, path, download, cookie, captcha, date, array,
number, security (`XSSClean`, `DoHash`), inflector, xml, smiley.

### Driver

- Database: MySQL/MariaDB, PostgreSQL, SQLite.
- Session: file, database, Redis, Memcached, memori. Cache: file, Redis, Memcached, memori, dummy.
  (apc/apcu/wincache milik PHP digantikan driver memori.)

## Berdampingan dengan PHP (opsional)

Isi `LEGACY_PHP_URL` dan `GO_PATHS` (mis. `health,login,logout,dashboard,admin/c`). Awalan itu ditangani Go,
sisanya diteruskan ke aplikasi PHP. `GO_PATHS=*` berarti semua rute Go, sedangkan rute yang tidak ada di Go
tetap ke PHP.

- Migrasi Go memakai tabel `migrations` dan nomor versi yang sama dengan PHP. **Backup database dulu.**
- **Session tidak dibagi.** Login di Go tidak membuat login di PHP, begitu juga sebaliknya. Pindahkan halaman
  yang butuh login bersamaan.
- `TIMEZONE` Go harus sama dengan zona waktu PHP (`date_default_timezone`), kalau tidak jam data bergeser.
- Di aplikasi PHP isi `TRUSTED_PROXIES` (atau `$config['proxy_ips']`) dengan IP server Go.

## Memindahkan web CI3 lain

    go run ./cmd/ci2go -src /path/web-ci3 -out draf

Hasilnya **draf, bukan aplikasi jadi**: setiap method menjadi stub (HTTP 501) dengan kode PHP asli sebagai
komentar, route disalin, dan view diubah untuk pola sederhana. Blok PHP lain ditandai `TODO PHP`; blok
`if`/`foreach` yang tidak dipahami disembunyikan agar isi yang dijaga hak akses tidak bocor.
Logika bisnis tetap harus ditulis ulang dalam Go. Baca `draf/LAPORAN.md`.

## Perbedaan dengan versi PHP

- Tabel memakai cari, urut, dan halaman dari server. DataTables dan endpoint JSON `.../data` tidak dibawa.
- CSP ketat: JavaScript inline tidak jalan, termasuk di blok HTML kustom page builder.
- Upload WebP dan GIF disimpan apa adanya (tidak dikompres ulang).
- Modul CRUD buatan PHP yang memakai aturan validasi kustom, atau regex yang tidak didukung Go, hanya bisa
  dibaca. Daftarkan padanannya dengan `application.RegisterRule`.
- PDF export hanya huruf Latin (huruf lain tampil `?`). Batas satu export per pengguna berlaku per proses.
- Data yang dienkripsi library `encryption` PHP tidak bisa dibuka oleh `libraries.Encryption` (formatnya beda).
  Password (bcrypt) tetap berlaku.
- Driver database CI3 lain (Oracle, SQL Server, ODBC, dll.) tidak tersedia.

## Tes

    go test ./...

Memakai SQLite sementara. Untuk server lain (**tabel di database ini akan dihapus**):

    TEST_DB_DRIVER=mysqli TEST_DB_DSN='user:pass@tcp(127.0.0.1:3306)/ci3test?parseTime=true&loc=Local' go test -p 1 ./...

Opsional: `TEST_DB_SERVER="host:port user password"` (tes installer), `MEMCACHED_TEST`, `REDIS_TEST`,
`FTP_TEST="host port user password"`.
