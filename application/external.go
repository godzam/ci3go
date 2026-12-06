package application

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/session"
)

// Alamat layanan luar; diganti hanya oleh tes.
var (
	TurnstileURL   = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	GoogleAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	GoogleTokenURL = "https://oauth2.googleapis.com/token"
	GoogleIssuers  = []string{"https://accounts.google.com", "accounts.google.com"}
)

const turnstileOrigin = "https://challenges.cloudflare.com"

var outbound = &http.Client{Timeout: 8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func postForm(ctx context.Context, address string, form url.Values, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", address, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := outbound.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	return res.StatusCode, json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

func turnstileEnabled(c *core.Context, form string) bool {
	return on(c, "turnstile_enabled") && on(c, "turnstile_on_"+form) &&
		setting(c, "turnstile_site_key") != "" && setting(c, "turnstile_secret_key") != ""
}

type widget struct{ SiteKey, Theme, Size string }

func turnstileData(c *core.Context, form string, data map[string]any) {
	if !turnstileEnabled(c, form) {
		return
	}
	c.CSPExtra = turnstileOrigin
	data["Turnstile"] = widget{setting(c, "turnstile_site_key"), setting(c, "turnstile_theme"), setting(c, "turnstile_size")}
}

// turnstileProblem gagal tertutup: bila tidak bisa diverifikasi, form ditolak.
func turnstileProblem(c *core.Context, form string) string {
	if !turnstileEnabled(c, form) {
		return ""
	}
	token := c.Post("cf-turnstile-response")
	if token == "" || len(token) > 2048 {
		return "Selesaikan pemeriksaan keamanan lalu coba lagi."
	}
	var out struct {
		Success bool     `json:"success"`
		Errors  []string `json:"error-codes"`
	}
	_, err := postForm(c.R.Context(), TurnstileURL, url.Values{"secret": {setting(c, "turnstile_secret_key")}, "response": {token}, "remoteip": {c.IPAddress()}}, &out)
	if err != nil || !out.Success {
		log.Printf("turnstile ditolak: %v %v", err, out.Errors)
		return "Pemeriksaan keamanan gagal. Coba lagi."
	}
	return ""
}

type oauthStart struct {
	State, Nonce, Verifier string
	At                     int64
}

func googleReady(c *core.Context) bool {
	if !on(c, "google_enabled") || setting(c, "google_client_id") == "" || setting(c, "google_client_secret") == "" {
		c.Abort(404, "Halaman tidak ditemukan.")
		return false
	}
	return true
}

func googleBase() (string, string, []string) {
	if base := strings.TrimRight(os.Getenv("GOOGLE_TEST_BASE"), "/"); base != "" && os.Getenv("CI_ENV") != "production" {
		return base + "/auth", base + "/token", []string{base}
	}
	return GoogleAuthURL, GoogleTokenURL, GoogleIssuers
}

func googleLogin(c *core.Context) {
	if currentUser(c) != nil {
		c.Redirect("dashboard")
		return
	}
	if !googleReady(c) {
		return
	}
	s := oauthStart{session.Token(), session.Token(), session.Token(), time.Now().Unix()}
	b, err := json.Marshal(s)
	c.Check(err)
	c.Session.SetUserdata("google_oauth", string(b))
	challenge := sha256.Sum256([]byte(s.Verifier))
	auth, _, _ := googleBase()
	c.Header("Cache-Control", "no-store")
	c.RedirectURL(auth + "?" + url.Values{"client_id": {setting(c, "google_client_id")}, "redirect_uri": {c.SiteURL("google/callback")},
		"response_type": {"code"}, "scope": {"openid email profile"}, "state": {s.State}, "nonce": {s.Nonce},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}, "prompt": {"select_account"}}.Encode())
}

type claims struct {
	Iss      string `json:"iss"`
	Aud      any    `json:"aud"`
	Azp      string `json:"azp"`
	Exp      int64  `json:"exp"`
	Nonce    string `json:"nonce"`
	Sub      string `json:"sub"`
	Email    string `json:"email"`
	Verified any    `json:"email_verified"`
	Name     string `json:"name"`
}

// exchange menukar kode di endpoint token. id_token diterima langsung dari Google lewat TLS.
func exchange(c *core.Context, code, verifier string) (*claims, error) {
	_, tokenURL, _ := googleBase()
	var out struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	status, err := postForm(c.R.Context(), tokenURL, url.Values{"client_id": {setting(c, "google_client_id")},
		"client_secret": {setting(c, "google_client_secret")}, "code": {code}, "code_verifier": {verifier},
		"grant_type": {"authorization_code"}, "redirect_uri": {c.SiteURL("google/callback")}}, &out)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(out.IDToken, ".")
	if status != 200 || len(parts) != 3 {
		return nil, errors.New("token endpoint: " + strconv.Itoa(status) + " " + out.Error)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, err
	}
	cl := &claims{}
	return cl, json.Unmarshal(raw, cl)
}

func (cl claims) problem(clientID, nonce string, now time.Time) string {
	_, _, issuers := googleBase()
	if !slices.Contains(issuers, cl.Iss) {
		return "wrong issuer"
	}
	switch aud := cl.Aud.(type) {
	case string:
		if aud != clientID {
			return "other client"
		}
	case []any:
		if !slices.Contains(aud, any(clientID)) || cl.Azp != clientID {
			return "other client"
		}
	default:
		return "no audience"
	}
	switch {
	case cl.Exp <= now.Unix():
		return "expired"
	case subtle.ConstantTimeCompare([]byte(cl.Nonce), []byte(nonce)) != 1:
		return "nonce mismatch"
	case cl.Sub == "" || len(cl.Sub) > 64:
		return "no subject"
	case len(cl.Email) > 190 || !helpers.ValidEmail(cl.Email):
		return "no usable e-mail"
	case cl.Verified != true && cl.Verified != "true":
		return "e-mail not verified"
	}
	return ""
}

func googleCallback(c *core.Context) {
	if currentUser(c) != nil {
		c.Redirect("dashboard")
		return
	}
	if !googleReady(c) {
		return
	}
	var s oauthStart
	err := json.Unmarshal([]byte(c.Session.Userdata("google_oauth")), &s)
	c.Session.UnsetUserdata("google_oauth")
	c.Header("Cache-Control", "no-store")
	fail := func(message, reason string) {
		log.Printf("google sign-in ditolak: %s", reason)
		c.Session.SetFlashdata("error", message)
		c.Redirect("login")
	}
	state := c.Get("state")
	if err != nil || s.State == "" || time.Now().Unix()-s.At > 600 || subtle.ConstantTimeCompare([]byte(s.State), []byte(state)) != 1 {
		fail("Sesi login Google kedaluwarsa. Coba lagi.", "state")
		return
	}
	code := c.Get("code")
	if c.Get("error") != "" || code == "" || len(code) > 2048 {
		fail("Login Google dibatalkan.", "no code")
		return
	}
	cl, err := exchange(c, code, s.Verifier)
	if err != nil {
		fail("Google tidak bisa dihubungi atau menolak login.", err.Error())
		return
	}
	if p := cl.problem(setting(c, "google_client_id"), s.Nonce, time.Now()); p != "" {
		fail("Login Google gagal.", p)
		return
	}
	u, why := googleUser(c, cl)
	if u == nil {
		fail(why, why)
		return
	}
	if blockedFor(c, []subject{{"user", u.String("id")}}) > 0 {
		fail("Akun sedang diblokir sementara. Coba lagi nanti.", "blocked")
		return
	}
	logInAs(c, u)
	logEvent(c, "login", "auth", u.String("id"), who(u), map[string]any{"via": "google"})
}

func googleUser(c *core.Context, cl *claims) (db.Row, string) {
	email := strings.ToLower(cl.Email)
	u, err := c.DB.Where("google_sub", cl.Sub).Row("users")
	c.Check(err)
	if u != nil {
		return u, ""
	}
	random := func() string {
		h, err := helpers.PasswordHash(randomHex(32))
		c.Check(err)
		return h
	}
	if u = userByEmail(c, email); u != nil {
		if u.String("google_sub") != "" {
			return nil, "Email itu sudah terhubung ke akun Google lain."
		}
		row := db.Row{"google_sub": cl.Sub, "updated_at": helpers.Now()}
		replaced := "no"
		if u["email_verified_at"] == nil { // password dibuat orang yang belum membuktikan pemilik email
			row["email_verified_at"], row["password"], replaced = helpers.Now(), random(), "yes"
		}
		_, err := c.DB.Where("id", u["id"]).Update("users", row)
		c.Check(err)
		logEvent(c, "google.linked", "users", u.String("id"), who(u), map[string]any{"password_replaced": replaced})
		return userByID(c, u["id"]), ""
	}
	name := strings.Join(strings.Fields(helpers.StripTags(cl.Name)), " ")
	if name == "" {
		name, _, _ = strings.Cut(email, "@")
	}
	if utf8.RuneCountInString(name) > 100 {
		name = string([]rune(name)[:100])
	}
	role := defaultRole(c)
	id, err := c.DB.New().InsertReturning("users", db.Row{"name": name, "email": email, "password": random(), "role": role,
		"email_verified_at": helpers.Now(), "google_sub": cl.Sub, "created_at": helpers.Now(), "updated_at": helpers.Now()}, "id")
	c.Check(err)
	u = userByID(c, id)
	logCreate(c, "users", u.String("id"), who(u), map[string]any{"name": name, "email": email, "role": role, "via": "google"})
	return u, ""
}
