package application

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

// MigrateLocked menjalankan migrasi; aman bila beberapa server deploy bersamaan.
func MigrateLocked(d *db.DB) error {
	return d.WithLock("ci_migrate", 2*time.Minute, func() error { return Migrate(d) })
}

// Seeders = folder application/seeds di CI3.
var Seeders = map[string]func(d *db.DB, out io.Writer) error{
	"users": seedUsers,
}

// seedUsers membuat satu super admin untuk pengembangan lokal. Jangan dipakai di server sungguhan.
func seedUsers(d *db.DB, out io.Writer) error {
	n, err := d.New().CountAllResults("users")
	if err != nil {
		return err
	}
	if n > 0 {
		fmt.Fprintln(out, "Tabel users sudah berisi, dilewati.")
		return nil
	}
	if os.Getenv("CI_ENV") == "production" {
		return errors.New("seeder users tidak dijalankan di production (password bawaannya diketahui umum)")
	}
	if err := CreateUser(d, "Admin", "admin@example.com", "password", "super_admin"); err != nil {
		return err
	}
	fmt.Fprintln(out, "Admin dibuat: admin@example.com / password — ganti sebelum dipakai sungguhan.")
	return nil
}

func storedSetting(d *db.DB, name string) string {
	r, err := d.Where("name", name).Row("settings")
	if err != nil || r == nil {
		return ""
	}
	return r.String("value")
}

func deleteWhere(d *db.DB, out io.Writer, table string, apply func(q *db.Query)) error {
	if !d.TableExists(table) {
		return nil
	}
	q := d.New()
	apply(q)
	n, err := q.Delete(table)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%-12s %d baris dihapus\n", table, n)
	return nil
}

func prune(d *db.DB, out io.Writer) error {
	days, err := strconv.Atoi(storedSetting(d, "audit_retention_days"))
	if err != nil {
		days = 0
	}
	if days > 0 && d.TableExists("audit_logs") {
		n, err := PruneAudit(d, days)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%-12s %d baris dihapus\n", "audit_logs", n)
	} else {
		fmt.Fprintln(out, "Audit log disimpan selamanya (Pengaturan -> Keamanan).")
	}
	now := time.Now()
	if err := deleteWhere(d, out, "login_locks", func(q *db.Query) {
		q.GroupStart().Where("locked_until", nil).OrWhere("locked_until <", now.Format(helpers.MySQL)).GroupEnd().
			Where("updated_at <", now.AddDate(0, 0, -30).Format(helpers.MySQL))
	}); err != nil {
		return err
	}
	// Tautan yang kedaluwarsa atau terpakai lebih dari seminggu lalu tidak berguna lagi.
	return deleteWhere(d, out, "user_tokens", func(q *db.Query) {
		q.Where("expires_at <", now.AddDate(0, 0, -7).Format(helpers.MySQL))
	})
}

func unblockCLI(d *db.DB, out io.Writer, who string) error {
	q := d.New()
	switch {
	case who == "all":
		q.Where("id >", 0)
	case net.ParseIP(who) != nil:
		q.Where("type", "ip").Where("subject", who)
	case helpers.ValidEmail(who):
		u, err := d.Where("email", who).Row("users")
		if err != nil {
			return err
		}
		if u == nil {
			return errors.New("tidak ada pengguna dengan email itu")
		}
		q.Where("type", "user").Where("subject", u.String("id"))
	default:
		return errors.New("pakai: unblock <alamat ip | email | all>")
	}
	n, err := q.Delete("login_locks")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%d blokir dibuka.\n", n)
	return nil
}

func mailTest(d *db.DB, out io.Writer, baseURL, to string) error {
	if !helpers.ValidEmail(to) {
		return errors.New("pakai: mailtest email@contoh.id")
	}
	pick := func(values ...string) string {
		for _, v := range values {
			if v != "" {
				return v
			}
		}
		return ""
	}
	host := "localhost"
	if u, err := url.Parse(baseURL); err == nil && strings.Contains(u.Hostname(), ".") {
		host = u.Hostname()
	}
	from := pick(storedSetting(d, "email_from_address"), os.Getenv("MAIL_FROM_ADDRESS"), "no-reply@"+host)
	name := pick(storedSetting(d, "email_from_name"), os.Getenv("MAIL_FROM_NAME"), storedSetting(d, "app_name"), "ci3go")
	transport := pick(strings.ToLower(os.Getenv("MAIL_PROTOCOL")), "sendmail")
	fmt.Fprintf(out, "Transport: %s, dari %s <%s>\n", transport, name, from)
	if err := MailSender(from, name, to, "Pesan tes", "Bila pesan ini terbaca, pengaturan email sudah benar.\n"); err != nil {
		return fmt.Errorf("gagal mengirim: %w (periksa MAIL_PROTOCOL / SMTP_* di .env)", err)
	}
	if transport == "log" {
		fmt.Fprintln(out, "Ditulis ke storage/logs/mail-*.log (tidak benar-benar dikirim).")
	} else {
		fmt.Fprintln(out, "Terkirim ke "+to+".")
	}
	return nil
}

const ConsoleHelp = `Perintah:
  serve                        jalankan server (bawaan)
  migrate                      buat/perbarui tabel
  seed [users]                 isi data awal
  admin "Nama" email           buat super admin (password dari env ADMIN_PASSWORD, min. 8)
  prune                        bersihkan audit log lama, blokir kedaluwarsa, dan token
  unblock <ip | email | all>   buka blokir login
  mailtest email               kirim email percobaan
  health                       periksa server yang sedang jalan (untuk Docker)`

// Console = controller Console CI3 (php index.php console ...).
func Console(d *db.DB, baseURL string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(ConsoleHelp)
	}
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch args[0] {
	case "migrate":
		if err := MigrateLocked(d); err != nil {
			return err
		}
		fmt.Fprintln(out, "Migrasi sudah versi terbaru.")
	case "seed":
		names := []string{arg(1)}
		if arg(1) == "" {
			names = nil
			for n := range Seeders {
				names = append(names, n)
			}
			slices.Sort(names)
		}
		for _, n := range names {
			seeder := Seeders[n]
			if seeder == nil {
				return fmt.Errorf("seeder %q tidak ada", n)
			}
			if err := seeder(d, out); err != nil {
				return err
			}
		}
	case "admin":
		pw := os.Getenv("ADMIN_PASSWORD")
		if len(args) != 3 || !helpers.ValidEmail(arg(2)) || len(pw) < 8 || len(pw) > 72 {
			return errors.New(`pakai: ADMIN_PASSWORD=... server admin "Nama" email (password 8-72)`)
		}
		if err := CreateUser(d, arg(1), arg(2), pw, "super_admin"); err != nil {
			return err
		}
		fmt.Fprintln(out, "Super admin dibuat.")
	case "prune":
		return prune(d, out)
	case "unblock":
		return unblockCLI(d, out, arg(1))
	case "mailtest":
		return mailTest(d, out, baseURL, arg(1))
	default:
		return fmt.Errorf("perintah %q tidak dikenal\n%s", args[0], ConsoleHelp)
	}
	return nil
}
