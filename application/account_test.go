package application_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/godzam/ci3go/application"
	db "github.com/godzam/ci3go/system/database"
)

var linkRe = regexp.MustCompile(`(reset-password|verify-email)/[a-f0-9]{64}`)

func captureMail(t *testing.T) *[]string {
	sent := &[]string{}
	old := application.MailSender
	application.MailSender = func(_, _, to, subject, body string) error {
		*sent = append(*sent, to+"\n"+subject+"\n"+body)
		return nil
	}
	t.Cleanup(func() { application.MailSender = old })
	return sent
}

func lastLink(t *testing.T, sent *[]string) string {
	t.Helper()
	if len(*sent) == 0 {
		t.Fatal("tidak ada email terkirim")
	}
	l := linkRe.FindString((*sent)[len(*sent)-1])
	if l == "" {
		t.Fatal((*sent)[len(*sent)-1])
	}
	return "/" + l
}

func set(t *testing.T, d *db.DB, kv ...string) {
	t.Helper()
	for i := 0; i < len(kv); i += 2 {
		_, err := d.Insert("settings", db.Row{"name": kv[i], "value": kv[i+1]})
		must(t, err)
	}
}

func TestAccounts(t *testing.T) {
	_, d, base := serve(t)
	sent := captureMail(t)
	guest := newBrowser(t, base)
	guest.want("GET", "/forgot-password", nil, 404, "tidak ditemukan")
	set(t, d, "password_reset_enabled", "1", "email_verification_enabled", "1")

	// daftar dengan verifikasi email
	guest.post("/register", "/register", url.Values{"name": {"Sari"}, "email": {"sari@x.id"}, "password": {"password99"}, "password_confirm": {"password99"}}, 200, "Cek email")
	link := lastLink(t, sent)
	guest.post("/login", "/login", url.Values{"email": {"sari@x.id"}, "password": {"password99"}}, 403, "Konfirmasi dulu")
	guest.want("GET", link, nil, 200, "Konfirmasi email saya")
	guest.post("/login", "/login", url.Values{"email": {"sari@x.id"}, "password": {"password99"}}, 403, "Konfirmasi dulu") // GET saja tidak mengonfirmasi
	guest.post(link, link, nil, 200, "Email terkonfirmasi")
	guest.want("GET", link, nil, 404, "tidak berlaku")
	guest.login("sari@x.id", "password99")

	// reset password mengakhiri session lama
	other := newBrowser(t, base)
	other.post("/forgot-password", "/forgot-password", url.Values{"email": {"sari@x.id"}}, 200, "Bila alamat itu terdaftar")
	link = lastLink(t, sent)
	n := len(*sent)
	other.post("/forgot-password", "/forgot-password", url.Values{"email": {"tidak@x.id"}}, 200, "Bila alamat itu terdaftar")
	if len(*sent) != n {
		t.Fatal("email terkirim ke alamat tak terdaftar")
	}
	other.post(link, link, url.Values{"password": {"pendek"}, "password_confirm": {"pendek"}}, 422, "8 sampai 72")
	if other.last.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("halaman reset boleh di-cache")
	}
	other.post(link, link, url.Values{"password": {"barubaru99"}, "password_confirm": {"barubaru99"}}, 200, "Password diperbarui")
	other.want("GET", link, nil, 404, "tidak berlaku")
	guest.want("GET", "/dashboard", nil, 200, "auth-title") // session lama gugur
	other.login("sari@x.id", "barubaru99")

	// batas frekuensi
	limited := newBrowser(t, base)
	for range 3 {
		limited.post("/forgot-password", "/forgot-password", url.Values{"email": {"sari@x.id"}}, 200, "Bila")
	}
	limited.post("/forgot-password", "/forgot-password", url.Values{"email": {"sari@x.id"}}, 429, "Terlalu banyak")
}

func TestTurnstileAndGoogle(t *testing.T) {
	_, d, base := serve(t)
	var nonce string
	claims := map[string]any{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		must(t, r.ParseForm())
		if r.URL.Path == "/verify" {
			json.NewEncoder(w).Encode(map[string]any{"success": r.PostForm.Get("response") == "baik" && r.PostForm.Get("secret") == "rahasia"})
			return
		}
		if r.PostForm.Get("code_verifier") == "" || r.PostForm.Get("client_secret") != "sec" {
			w.WriteHeader(400)
			return
		}
		c := map[string]any{"iss": "https://accounts.google.com", "aud": "cid", "exp": 9999999999, "nonce": nonce, "email_verified": true}
		for k, v := range claims {
			c[k] = v
		}
		b, _ := json.Marshal(c)
		io.WriteString(w, `{"id_token":"x.`+base64.RawURLEncoding.EncodeToString(b)+`.y"}`)
	}))
	defer fake.Close()
	oldT, oldG := application.TurnstileURL, application.GoogleTokenURL
	application.TurnstileURL, application.GoogleTokenURL = fake.URL+"/verify", fake.URL+"/token"
	defer func() { application.TurnstileURL, application.GoogleTokenURL = oldT, oldG }()

	b := newBrowser(t, base)
	b.want("GET", "/google/login", nil, 404, "tidak ditemukan")
	set(t, d, "turnstile_enabled", "1", "turnstile_site_key", "site", "turnstile_secret_key", "rahasia",
		"google_enabled", "1", "google_client_id", "cid", "google_client_secret", "sec")
	page := b.want("GET", "/login", nil, 200, `data-sitekey="site"`)
	if strings.Contains(page, "rahasia") || !strings.Contains(b.last.Header.Get("Content-Security-Policy"), "challenges.cloudflare.com") {
		t.Fatal("turnstile: rahasia bocor atau CSP kurang")
	}
	form := url.Values{"email": {"admin@x.id"}, "password": {"rahasia123"}}
	b.post("/login", "/login", form, 422, "pemeriksaan keamanan")
	form.Set("cf-turnstile-response", "buruk")
	b.post("/login", "/login", form, 422, "gagal")
	form.Set("cf-turnstile-response", "baik")
	b.post("/login", "/login", form, 200, "Halo, ")

	start := func(g *browser) (string, url.Values) {
		g.cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		g.do("GET", "/google/login", nil)
		u, err := url.Parse(g.last.Header.Get("Location"))
		must(t, err)
		g.cl.CheckRedirect = nil
		return u.Query().Get("state"), u.Query()
	}
	g := newBrowser(t, base)
	state, q := start(g)
	if q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != base+"/google/callback" {
		t.Fatal(q)
	}
	nonce = q.Get("nonce")
	claims = map[string]any{"sub": "123", "email": "Baru@x.id", "name": "<b>Orang</b> Baru"}
	g.want("GET", "/google/callback?code=abc&state=salah", nil, 200, "kedaluwarsa")
	state, q = start(g)
	nonce = q.Get("nonce")
	g.want("GET", "/google/callback?code=abc&state="+state, nil, 200, "Halo, Orang Baru")
	u, err := d.Where("google_sub", "123").Row("users")
	must(t, err)
	if u == nil || u.String("email") != "baru@x.id" || u["email_verified_at"] == nil {
		t.Fatal(u)
	}
	g = newBrowser(t, base)
	state, q = start(g)
	nonce = "lain"
	g.want("GET", "/google/callback?code=abc&state="+state, nil, 200, "Login Google gagal")
}

// Database buatan versi lama (tanpa kolom verifikasi) dinaikkan tanpa kehilangan data.
func TestUpgradeOldDatabase(t *testing.T) {
	_, d, _ := serve(t)
	for _, n := range testTables {
		must(t, d.DropTable(n))
	}
	must(t, d.CreateTable("users", []db.Field{{Name: "id", Type: "INT", AutoInc: true}, {Name: "email", Type: "VARCHAR", Constraint: "255"},
		{Name: "created_at", Type: "DATETIME", Null: true}}, "id"))
	_, err := d.Insert("users", db.Row{"email": "lama@x.id", "created_at": "2025-01-02 03:04:05"})
	must(t, err)
	must(t, application.Migrate(d))
	r, err := d.Where("email", "lama@x.id").Row("users")
	must(t, err)
	if r["email_verified_at"] == nil {
		t.Fatal("pengguna lama harus dianggap terverifikasi", r)
	}
	v, err := d.New().Row("migrations")
	must(t, err)
	if v.Int("version") != 20261011000000 {
		t.Fatal(v)
	}
}

func TestRolesAndAssets(t *testing.T) {
	a, d, base := serve(t)
	admin := newBrowser(t, base)
	admin.login("admin@x.id", "rahasia123")
	admin.post("/admin/roles/create", "/admin/roles/create", url.Values{"name": {"Operator Data"}, "permission": {"users.view"}}, 200, "operator_data")
	admin.post("/admin/roles/create", "/admin/roles/create", url.Values{"name": {"Jahat"}, "slug": {"super_admin"}}, 422, "Key role")
	r, err := d.Where("slug", "operator_data").Row("roles")
	must(t, err)
	body := admin.want("GET", "/admin/audit?action=create&entity=roles", nil, 200, "Operator Data")
	m := regexp.MustCompile(`/admin/audit/(\d+)`).FindString(body)
	admin.want("GET", m, nil, 200, "users.view")
	admin.post("/admin/roles", "/admin/roles/delete/"+r.String("id"), nil, 200, "Role dihapus")
	admin.post("/admin/roles", "/admin/roles/delete/1", nil, 200, "tidak bisa dihapus")
	admin.post("/admin/settings", "/admin/settings", url.Values{"google_client_secret": {"sangat-rahasia"}, "app_name": {"X"}}, 200, "Pengaturan disimpan")
	if s := admin.want("GET", "/admin/settings", nil, 200, "tersimpan"); strings.Contains(s, "sangat-rahasia") {
		t.Fatal("rahasia tampil")
	}
	if s := admin.want("GET", "/admin/audit?entity=settings", nil, 200, "pengaturan"); strings.Contains(s, "sangat-rahasia") {
		t.Fatal("rahasia di audit")
	}
	row, err := d.Where("entity", "settings").Where("action", "update").Row("audit_logs")
	must(t, err)
	if strings.Contains(row.String("changes"), "sangat-rahasia") {
		t.Fatal(row.String("changes"))
	}
	admin.post("/admin/settings", "/admin/settings/reset", url.Values{"group": {"general"}}, 200, "bawaan")

	// admin biasa tidak bisa menaikkan hak sendiri
	must(t, application.CreateUser(d, "Biasa", "biasa@x.id", "rahasia123", "admin"))
	low := newBrowser(t, base)
	low.login("biasa@x.id", "rahasia123")
	low.post("/admin/roles/create", "/admin/roles/create", url.Values{"name": {"Naik"}, "permission": {"pages.html"}}, 422, "tidak boleh")
	u, err := d.Where("email", "biasa@x.id").Row("users")
	must(t, err)
	low.post("/admin/users", "/admin/users/role/"+u.String("id"), url.Values{"role": {"super_admin"}}, 403, "super admin")

	for path, want := range map[string]int{"/go-assets/css/app.css": 200, "/go-assets/vendor/bootstrap/css/bootstrap.min.css": 200,
		"/go-assets/css/": 404, "/go-assets/../go.mod": 404, "/go-assets/%2e%2e/go.mod": 404, "/uploads/tidak-ada.jpg": 404, "/health/ready": 200} {
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
}
