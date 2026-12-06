package application

import (
	"context"
	"encoding/json"
	"github.com/godzam/ci3go/system/core"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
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

func PostForm(ctx context.Context, address string, form url.Values, out any) (int, error) {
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
	return On(c, "turnstile_enabled") && On(c, "turnstile_on_"+form) &&
		SettingValue(c, "turnstile_site_key") != "" && SettingValue(c, "turnstile_secret_key") != ""
}

type widget struct{ SiteKey, Theme, Size string }

func TurnstileData(c *core.Context, form string, data map[string]any) {
	if !turnstileEnabled(c, form) {
		return
	}
	c.CSPExtra = turnstileOrigin
	data["Turnstile"] = widget{SettingValue(c, "turnstile_site_key"), SettingValue(c, "turnstile_theme"), SettingValue(c, "turnstile_size")}
}

// turnstileProblem gagal tertutup: bila tidak bisa diverifikasi, form ditolak.
func TurnstileProblem(c *core.Context, form string) string {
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
	_, err := PostForm(c.R.Context(), TurnstileURL, url.Values{"secret": {SettingValue(c, "turnstile_secret_key")}, "response": {token}, "remoteip": {c.IPAddress()}}, &out)
	if err != nil || !out.Success {
		log.Printf("turnstile ditolak: %v %v", err, out.Errors)
		return "Pemeriksaan keamanan gagal. Coba lagi."
	}
	return ""
}
