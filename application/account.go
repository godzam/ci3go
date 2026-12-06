package application

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/libraries"
)

// Token sekali pakai, format tabel user_tokens sama dengan versi PHP:
// 64 heksadesimal, yang disimpan hanya sha256-nya.
const (
	tokenVerify = "verify_email"
	tokenReset  = "reset_password"
)

func tokenHash(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func issueToken(c *core.Context, userID any, kind string, ttl time.Duration) string {
	plain := randomHex(32)
	c.Check(c.DB.Transaction(func(tx *db.DB) error {
		if _, err := tx.Where("user_id", userID).Where("type", kind).Where("used_at", nil).Delete("user_tokens"); err != nil {
			return err
		}
		_, err := tx.Insert("user_tokens", db.Row{"user_id": userID, "type": kind, "token_hash": tokenHash(plain),
			"expires_at": time.Now().Add(ttl).Format(helpers.MySQL), "created_at": helpers.Now()})
		return err
	}))
	return plain
}

func findToken(c *core.Context, plain, kind string) db.Row {
	r, err := c.DB.Where("token_hash", tokenHash(plain)).Where("type", kind).Where("used_at", nil).
		Where("expires_at >", helpers.Now()).Row("user_tokens")
	c.Check(err)
	return r
}

// consumeToken atomik: hanya satu request yang bisa memakai satu token.
func consumeToken(c *core.Context, plain, kind string) db.Row {
	r := findToken(c, plain, kind)
	if r == nil {
		return nil
	}
	n, err := c.DB.Where("id", r["id"]).Where("used_at", nil).Where("expires_at >", helpers.Now()).
		Update("user_tokens", db.Row{"used_at": helpers.Now()})
	c.Check(err)
	if n != 1 {
		return nil
	}
	return r
}

// MailSender mengirim email aplikasi. Ganti untuk memakai layanan lain (atau di tes).
var MailSender = sendMail

func sendMail(from, fromName, to, subject, body string) error {
	switch p := strings.ToLower(os.Getenv("MAIL_PROTOCOL")); p {
	case "log":
		if os.Getenv("CI_ENV") == "production" {
			return fmt.Errorf("MAIL_PROTOCOL=log tidak dipakai di production")
		}
		if err := os.MkdirAll("storage/logs", 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile("storage/logs/mail-"+time.Now().Format("2006-01-02")+".log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(f, "=== %s\nTo: %s\nFrom: %s <%s>\nSubject: %s\n\n%s\n\n", time.Now().Format(time.RFC3339), to, fromName, from, subject, body)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	default:
		e := libraries.Email{Host: os.Getenv("SMTP_HOST"), Port: os.Getenv("SMTP_PORT"), User: os.Getenv("SMTP_USER"), Pass: os.Getenv("SMTP_PASS"),
			Crypto: os.Getenv("SMTP_CRYPTO"), From: from, FromName: fromName, Text: true}
		if e.Port == "" {
			e.Port = "587"
		}
		if p != "smtp" {
			e.Protocol = "sendmail"
		} else if e.Host == "" {
			return fmt.Errorf("SMTP_HOST belum diisi")
		}
		return e.Send(to, subject, body)
	}
}

// Mail mengirim email teks memakai pengirim dari Pengaturan.
func Mail(c *core.Context, to, subject, body string) bool {
	from, name := setting(c, "email_from_address"), setting(c, "email_from_name")
	if from == "" {
		from = os.Getenv("MAIL_FROM_ADDRESS")
	}
	if from == "" {
		host := "localhost"
		if u, err := url.Parse(c.App.BaseURL); err == nil && strings.Contains(u.Hostname(), ".") {
			host = u.Hostname()
		}
		from = "no-reply@" + host
	}
	if name == "" {
		name = os.Getenv("MAIL_FROM_NAME")
	}
	if name == "" {
		name = setting(c, "app_name")
	}
	if err := MailSender(from, name, to, subject, body); err != nil {
		log.Printf("mailer: %v", err)
		return false
	}
	return true
}

func sendLink(c *core.Context, u db.Row, subject, intro, path, validity string) bool {
	return Mail(c, u.String("email"), subject, "Halo "+u.String("name")+",\n\n"+intro+"\n\n"+c.SiteURL(path)+
		"\n\nTautan berlaku "+validity+". Abaikan email ini bila Anda tidak memintanya.\n\n-- "+setting(c, "app_name")+"\n")
}

func sendVerification(c *core.Context, u db.Row) bool {
	t := issueToken(c, u["id"], tokenVerify, 72*time.Hour)
	return sendLink(c, u, "Konfirmasi alamat email Anda", "Buka tautan berikut untuk mengonfirmasi email Anda:", "verify-email/"+t, "3 hari")
}

func limiter(c *core.Context) libraries.RateLimiter { return libraries.RateLimiter{Store: c.App.Cache} }

// allow membatasi frekuensi; false berarti request sudah dijawab 429.
func allow(c *core.Context, key string, max int, window time.Duration) bool {
	if limiter(c).Attempt(key, max, window) {
		return true
	}
	c.Status(429)
	notice(c, "Terlalu banyak percobaan", "Coba lagi "+human(limiter(c).RetryAfter(key))+" lagi.", "")
	return false
}

const sentMessage = "Bila alamat itu terdaftar, kami sudah mengirim tautannya. Periksa kotak masuk dan folder spam."

func forgot(c *core.Context) {
	if !on(c, "password_reset_enabled") {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	show := func(status int, errs ...string) {
		c.Status(status)
		data := map[string]any{"Errors": errs}
		turnstileData(c, "forgot", data)
		authView(c, "auth/forgot", "Lupa password", data)
	}
	if !c.IsPost() {
		show(200)
		return
	}
	if !allow(c, "forgot-ip:"+c.IPAddress(), 5, time.Hour) {
		return
	}
	if why := turnstileProblem(c, "forgot"); why != "" {
		show(422, why)
		return
	}
	email := strings.ToLower(strings.TrimSpace(c.Post("email")))
	if !helpers.ValidEmail(email) {
		show(422, "Email tidak valid.")
		return
	}
	if limiter(c).Attempt("forgot-email:"+tokenHash(email), 3, time.Hour) {
		if u := userByEmail(c, email); u != nil {
			t := issueToken(c, u["id"], tokenReset, time.Hour)
			sendLink(c, u, "Reset password Anda", "Buka tautan berikut untuk membuat password baru:", "reset-password/"+t, "1 jam")
			logEvent(c, "password.reset_requested", "users", u.String("id"), who(u), nil)
		}
	}
	notice(c, "Cek email Anda", sentMessage, "")
}

func private(c *core.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
}

func invalidLink(c *core.Context) {
	c.Status(404)
	notice(c, "Tautan tidak berlaku", "Tautan sudah dipakai atau kedaluwarsa. Minta tautan baru.", "")
}

func reset(c *core.Context) {
	if !on(c, "password_reset_enabled") {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	private(c)
	if findToken(c, c.Arg(0), tokenReset) == nil {
		invalidLink(c)
		return
	}
	if !c.IsPost() {
		authView(c, "auth/reset", "Password baru", nil)
		return
	}
	if errs := validPassword(c); len(errs) > 0 {
		c.Status(422)
		authView(c, "auth/reset", "Password baru", map[string]any{"Errors": errs})
		return
	}
	if !allow(c, "reset-ip:"+c.IPAddress(), 10, time.Hour) {
		return
	}
	t := consumeToken(c, c.Arg(0), tokenReset)
	if t == nil {
		invalidLink(c)
		return
	}
	u := userByID(c, t["user_id"])
	if u == nil {
		invalidLink(c)
		return
	}
	hash, err := helpers.PasswordHash(c.Post("password"))
	c.Check(err)
	row := db.Row{"password": hash, "updated_at": helpers.Now()}
	if u["email_verified_at"] == nil {
		row["email_verified_at"] = helpers.Now()
	}
	_, err = c.DB.Where("id", u["id"]).Update("users", row)
	c.Check(err)
	clearLocks(c, []subject{{"user", u.String("id")}})
	c.Session.Destroy()
	logEvent(c, "password.reset", "users", u.String("id"), who(u), nil)
	c.Session.SetFlashdata("success", "Password diperbarui. Silakan masuk.")
	c.Redirect("login")
}

func verifyEmail(c *core.Context) {
	private(c)
	if findToken(c, c.Arg(0), tokenVerify) == nil {
		invalidLink(c)
		return
	}
	if !c.IsPost() { // GET tidak mengubah apa pun: pemindai email sering membuka tautan
		authView(c, "auth/verify", "Konfirmasi email", nil)
		return
	}
	t := consumeToken(c, c.Arg(0), tokenVerify)
	if t == nil {
		invalidLink(c)
		return
	}
	u := userByID(c, t["user_id"])
	if u == nil {
		invalidLink(c)
		return
	}
	_, err := c.DB.Where("id", u["id"]).Update("users", db.Row{"email_verified_at": helpers.Now(), "updated_at": helpers.Now()})
	c.Check(err)
	logEvent(c, "email.verified", "users", u.String("id"), who(u), nil)
	c.Session.SetFlashdata("success", "Email terkonfirmasi. Silakan masuk.")
	c.Redirect("login")
}

func resend(c *core.Context) {
	if !on(c, "email_verification_enabled") {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	if !post(c) || !allow(c, "resend-ip:"+c.IPAddress(), 5, time.Hour) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(c.Post("email")))
	if helpers.ValidEmail(email) && limiter(c).Attempt("resend-email:"+tokenHash(email), 3, time.Hour) {
		if u := userByEmail(c, email); u != nil && u["email_verified_at"] == nil {
			sendVerification(c, u)
		}
	}
	notice(c, "Cek email Anda", sentMessage, "")
}
