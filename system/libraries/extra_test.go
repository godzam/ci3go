package libraries

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type memStore map[string]string

func (m memStore) Userdata(k string) string { return m[k] }
func (m memStore) SetUserdata(k, v string)  { m[k] = v }
func (m memStore) UnsetUserdata(k string)   { delete(m, k) }

func TestCartCalendarParser(t *testing.T) {
	c := Cart{Store: memStore{}}
	item := CartItem{ID: "a", Name: "Kopi", Qty: 2, Price: 5000, Options: map[string]string{"ukuran": "besar"}}
	id, err := c.Insert(item)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Insert(item); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Insert(CartItem{ID: "b", Name: "Teh", Qty: 1, Price: 3000}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Insert(CartItem{ID: "c", Name: "x", Qty: -1}); err == nil {
		t.Fatal("qty negatif lolos")
	}
	if c.Total() != 23000 || c.TotalItems() != 5 {
		t.Fatal(c.Total(), c.TotalItems())
	}
	if err := c.Remove(id); err != nil || c.Total() != 3000 {
		t.Fatal(err, c.Total())
	}
	c.Destroy()
	if len(c.Contents()) != 0 {
		t.Fatal("destroy")
	}

	cal := string(Calendar{ShowNextPrev: true, BaseURL: "/kal", StartDay: time.Monday}.Generate(2026, 12, map[int]string{6: "/a"}))
	for _, s := range []string{"Desember 2026", `href="/kal/2027/1"`, `href="/kal/2026/11"`, "<th>Sen</th>", `<a href="/a">6</a>`, "<td>31</td>"} {
		if !strings.Contains(cal, s) {
			t.Fatal(s, cal)
		}
	}
	if strings.Count(cal, "<td")%7 != 0 {
		t.Fatal("kolom kalender tidak genap")
	}

	got := Parser{}.ParseString("{judul}: {list}<{nama}>{/list} {x}", map[string]any{"judul": "<b>", "x": "{judul}",
		"list": []map[string]any{{"nama": "a"}, {"nama": "{x}"}}})
	if got != "&lt;b&gt;: <a><{x}> {judul}" {
		t.Fatal(got)
	}

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "indonesian"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "indonesian", "umum.json"), []byte(`{"halo":"Halo"}`), 0o640); err != nil {
		t.Fatal(err)
	}
	l := Lang{Dir: dir}
	if err := l.Load("umum"); err != nil || l.Line("halo") != "Halo" || l.Line("tidak") != "tidak" {
		t.Fatal(err)
	}
	if l.Load("../umum") == nil {
		t.Fatal("path traversal")
	}
	var u UnitTest
	if !u.Run(1, 1, "a") || u.Run(1, "1", "b") || !strings.Contains(u.Report(), "GAGAL b") {
		t.Fatal(u.Report())
	}
}

func TestImageLib(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 40, 20))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	l := ImageLib{}
	dir := t.TempDir()
	for _, name := range []string{"a.png", "a.jpg", "a.gif"} {
		p := filepath.Join(dir, name)
		if err := l.Save(p, src); err != nil {
			t.Fatal(err)
		}
		if err := l.Resize(p, p, 10, 10, true); err != nil {
			t.Fatal(err)
		}
		img, err := l.Open(p)
		if err != nil || img.Bounds().Dx() != 10 || img.Bounds().Dy() != 5 {
			t.Fatal(name, err)
		}
	}
	r, err := Rotate(src, "90")
	if err != nil || r.Bounds().Dx() != 20 {
		t.Fatal(err)
	}
	if red, _, _, _ := r.At(19, 0).RGBA(); red != 0xffff {
		t.Fatal("rotasi 90 salah arah")
	}
	if c, err := Crop(src, 35, 0, 10, 10); err != nil || c.Bounds().Dx() != 5 {
		t.Fatal(err)
	}
	if _, err := Crop(src, 100, 0, 5, 5); err == nil {
		t.Fatal("crop luar")
	}
	o := Overlay(src, TextMark("ab", color.White, 1), 0, 0, 0.5)
	if o.Bounds() != src.Bounds() {
		t.Fatal(o.Bounds())
	}
	if (ImageLib{MaxPixels: 10}).Resize(filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png"), 1, 1, true) == nil {
		t.Fatal("batas piksel")
	}
}

func TestUserAgent(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0": "Edge|Windows 10/11|",
		"Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36":              "Chrome|Android|Android",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1 (KHTML, like Gecko) Version/18.0 Safari/604":  "Safari|iOS|iPhone",
		"Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0":                                                "Firefox|Linux|",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("User-Agent", ua)
		u := ParseUserAgent(r)
		if got := u.Browser + "|" + u.Platform + "|" + u.Mobile; got != want || u.Version == "" {
			t.Error(got, want, u.Version)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("User-Agent", "Googlebot/2.1")
	r.Header.Set("Accept-Language", "id-ID,id;q=0.9")
	if u := ParseUserAgent(r); u.Robot != "Googlebot" || u.IsBrowser() || len(u.Languages) != 2 || u.Languages[0] != "id-id" {
		t.Error(u)
	}
}

func TestXMLRPCAndTrackback(t *testing.T) {
	when := time.Date(2026, 12, 6, 1, 2, 3, 0, time.UTC)
	srv := httptest.NewServer(RPCServer{
		"echo":  func(a []any) (any, error) { return a, nil },
		"gagal": func([]any) (any, error) { return nil, &RPCFault{7, "tidak <boleh>"} },
	})
	defer srv.Close()
	ctx := context.Background()
	out, err := RPCCall(ctx, srv.URL, "echo", "a<b", 5, true, 1.5, when, []byte{0, 1}, []any{"x"}, map[string]any{"k": "v"}, "")
	if err != nil {
		t.Fatal(err)
	}
	a := out.([]any)
	if a[0] != "a<b" || a[1] != int64(5) || a[2] != true || a[3] != 1.5 || !a[4].(time.Time).Equal(when) ||
		!bytes.Equal(a[5].([]byte), []byte{0, 1}) || a[6].([]any)[0] != "x" || a[7].(map[string]any)["k"] != "v" || a[8] != "" {
		t.Fatalf("%#v", a)
	}
	if _, err := RPCCall(ctx, srv.URL, "gagal"); err == nil || err.Error() != "xmlrpc fault 7: tidak <boleh>" {
		t.Fatal(err)
	}
	if _, err := RPCCall(ctx, srv.URL, "tidakada"); err == nil {
		t.Fatal("method tidak ada")
	}

	tb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := ReceiveTrackback(r)
		w.Write([]byte(TrackbackResponse(err)))
	}))
	defer tb.Close()
	if err := SendTrackback(ctx, tb.URL, Trackback{URL: "https://x.id/p"}); err != nil {
		t.Fatal(err)
	}
	if err := SendTrackback(ctx, tb.URL, Trackback{URL: "javascript:1"}); err == nil {
		t.Fatal("trackback buruk diterima")
	}
}

// Butuh server FTP: FTP_TEST="host port user password".
func TestFTP(t *testing.T) {
	p := strings.Fields(os.Getenv("FTP_TEST"))
	if len(p) != 4 {
		t.Skip("FTP_TEST tidak diatur")
	}
	f := &FTP{Host: p[0], Port: p[1], User: p[2], Password: p[3]}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.Connect())
	defer f.Close()
	dir := t.TempDir()
	must(os.Mkdir(filepath.Join(dir, "src"), 0o750))
	must(os.WriteFile(filepath.Join(dir, "src", "a.txt"), []byte("isi"), 0o640))
	must(f.Mirror(filepath.Join(dir, "src"), "/situs"))
	must(f.Rename("/situs/a.txt", "/situs/b.txt"))
	list, err := f.ListFiles("/situs")
	must(err)
	if len(list) != 1 || !strings.HasSuffix(list[0], "b.txt") {
		t.Fatal(list)
	}
	must(f.Download("/situs/b.txt", filepath.Join(dir, "c.txt")))
	b, err := os.ReadFile(filepath.Join(dir, "c.txt"))
	must(err)
	if string(b) != "isi" {
		t.Fatal(string(b))
	}
	must(f.DeleteFile("/situs/b.txt"))
	must(f.DeleteDir("/situs"))
}
