package auth

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/libraries"
	"strings"
	"time"
)

// Token sekali pakai, format tabel user_tokens sama dengan versi PHP:
// 64 heksadesimal, yang disimpan hanya sha256-nya.
const (
	tokenVerify = "verify_email"
	tokenReset  = "reset_password"
)

func sendLink(c *core.Context, u db.Row, subject, intro, path, validity string) bool {
	return application.Mail(c, u.String("email"), subject, "Halo "+u.String("name")+",\n\n"+intro+"\n\n"+c.SiteURL(path)+
		"\n\nTautan berlaku "+validity+". Abaikan email ini bila Anda tidak memintanya.\n\n-- "+application.SettingValue(c, "app_name")+"\n")
}

func sendVerification(c *core.Context, u db.Row) bool {
	t := application.IssueToken(c, u["id"], tokenVerify, 72*time.Hour)
	return sendLink(c, u, "Konfirmasi alamat email Anda", "Buka tautan berikut untuk mengonfirmasi email Anda:", "verify-email/"+t, "3 hari")
}

func limiter(c *core.Context) libraries.RateLimiter { return libraries.RateLimiter{Store: c.App.Cache} }

// allow membatasi frekuensi; false berarti request sudah dijawab 429.
func allow(c *core.Context, key string, max int, window time.Duration) bool {
	if limiter(c).Attempt(key, max, window) {
		return true
	}
	c.Status(429)
	notice(c, "Terlalu banyak percobaan", "Coba lagi "+application.Human(limiter(c).RetryAfter(key))+" lagi.", "")
	return false
}

const sentMessage = "Bila alamat itu terdaftar, kami sudah mengirim tautannya. Periksa kotak masuk dan folder spam."

func forgot(c *core.Context) {
	if !application.On(c, "password_reset_enabled") {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	show := func(status int, errs ...string) {
		c.Status(status)
		data := map[string]any{"Errors": errs}
		application.TurnstileData(c, "forgot", data)
		authView(c, "auth/forgot", "Lupa password", data)
	}
	if !c.IsPost() {
		show(200)
		return
	}
	if !allow(c, "forgot-ip:"+c.IPAddress(), 5, time.Hour) {
		return
	}
	if why := application.TurnstileProblem(c, "forgot"); why != "" {
		show(422, why)
		return
	}
	email := strings.ToLower(strings.TrimSpace(c.Post("email")))
	if !helpers.ValidEmail(email) {
		show(422, "Email tidak valid.")
		return
	}
	if limiter(c).Attempt("forgot-email:"+application.TokenHash(email), 3, time.Hour) {
		if u := application.UserByEmail(c, email); u != nil {
			t := application.IssueToken(c, u["id"], tokenReset, time.Hour)
			sendLink(c, u, "Reset password Anda", "Buka tautan berikut untuk membuat password baru:", "reset-password/"+t, "1 jam")
			application.LogEvent(c, "password.reset_requested", "users", u.String("id"), application.Who(u), nil)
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
	if !application.On(c, "password_reset_enabled") {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	private(c)
	if application.FindToken(c, c.Arg(0), tokenReset) == nil {
		invalidLink(c)
		return
	}
	if !c.IsPost() {
		authView(c, "auth/reset", "Password baru", nil)
		return
	}
	if errs := application.ValidPassword(c); len(errs) > 0 {
		c.Status(422)
		authView(c, "auth/reset", "Password baru", map[string]any{"Errors": errs})
		return
	}
	if !allow(c, "reset-ip:"+c.IPAddress(), 10, time.Hour) {
		return
	}
	t := application.ConsumeToken(c, c.Arg(0), tokenReset)
	if t == nil {
		invalidLink(c)
		return
	}
	u := application.UserByID(c, t["user_id"])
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
	application.ClearLocks(c, []application.Subject{{Kind: "user", Key: u.String("id")}})
	c.Session.Destroy()
	application.LogEvent(c, "password.reset", "users", u.String("id"), application.Who(u), nil)
	c.Session.SetFlashdata("success", "Password diperbarui. Silakan masuk.")
	c.Redirect("login")
}

func verifyEmail(c *core.Context) {
	private(c)
	if application.FindToken(c, c.Arg(0), tokenVerify) == nil {
		invalidLink(c)
		return
	}
	if !c.IsPost() { // GET tidak mengubah apa pun: pemindai email sering membuka tautan
		authView(c, "auth/verify", "Konfirmasi email", nil)
		return
	}
	t := application.ConsumeToken(c, c.Arg(0), tokenVerify)
	if t == nil {
		invalidLink(c)
		return
	}
	u := application.UserByID(c, t["user_id"])
	if u == nil {
		invalidLink(c)
		return
	}
	_, err := c.DB.Where("id", u["id"]).Update("users", db.Row{"email_verified_at": helpers.Now(), "updated_at": helpers.Now()})
	c.Check(err)
	application.LogEvent(c, "email.verified", "users", u.String("id"), application.Who(u), nil)
	c.Session.SetFlashdata("success", "Email terkonfirmasi. Silakan masuk.")
	c.Redirect("login")
}

func resend(c *core.Context) {
	if !application.On(c, "email_verification_enabled") {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	if !application.MustPost(c) || !allow(c, "resend-ip:"+c.IPAddress(), 5, time.Hour) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(c.Post("email")))
	if helpers.ValidEmail(email) && limiter(c).Attempt("resend-email:"+application.TokenHash(email), 3, time.Hour) {
		if u := application.UserByEmail(c, email); u != nil && u["email_verified_at"] == nil {
			sendVerification(c, u)
		}
	}
	notice(c, "Cek email Anda", sentMessage, "")
}
