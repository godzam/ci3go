package helpers

import (
	"bytes"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func eq(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("dapat %q, harapan %q", got, want)
	}
}

func TestStringsAndText(t *testing.T) {
	eq(t, IncrementString("file", "_", 1), "file_1")
	eq(t, IncrementString("file_9", "", 1), "file_10")
	eq(t, ReduceDoubleSlashes("http://a.id//x///y"), "http://a.id/x/y")
	eq(t, ReduceDoubleSlashes("//x"), "/x")
	eq(t, Alternator(3, "a", "b"), "b")
	if s := RandomString("numeric", 12); len(s) != 12 || strings.Trim(s, "0123456789") != "" {
		t.Error(s)
	}
	eq(t, WordCensor("Dasar BODOH sekali", []string{"bodoh"}, ""), "Dasar ##### sekali")
	eq(t, string(HighlightPhrase("<b>Halo</b> dunia", "halo")), "&lt;b&gt;<mark>Halo</mark>&lt;/b&gt; dunia")
	eq(t, Ellipsize("abcdefghij", 4, 0.5), "ab…ij")
	eq(t, WordWrap("satu dua tiga", 8), "satu dua\ntiga")
	eq(t, string(AutoTypography("a<script>\nb\n\nc")), "<p>a&lt;script&gt;<br>\nb</p>\n<p>c</p>\n")
	eq(t, NL2BrExceptPre("a\n<pre>b\n</pre>"), "a<br>\n<pre>b\n</pre>")
	for single, plural := range map[string]string{"category": "categories", "box": "boxes", "person": "people", "day": "days", "user": "users", "status": "statuses"} {
		eq(t, Plural(single), plural)
		eq(t, Singular(plural), single)
	}
	eq(t, Ordinal(11)+Ordinal(22)+Ordinal(3), "11th22nd3rd")
	eq(t, ParseSmileys("hai :)"), "hai 🙂")
	eq(t, Timespan(time.Unix(0, 0), time.Unix(90061, 0), 2), "1 hari, 1 jam")
	if DaysInMonth(2, 2028) != 29 {
		t.Error("kabisat")
	}
	date, err := NiceDate("31/12/2026", "2006-01-02")
	if err != nil {
		t.Error(err)
	}
	eq(t, date, "2026-12-31")
}

func TestHTMLHelpers(t *testing.T) {
	eq(t, string(Anchor("javascript:alert(1)", `<x>`)), `<a href="#">&lt;x&gt;</a>`)
	eq(t, string(Anchor("java\tscript:alert(1)", "x")), `<a href="#">x</a>`)
	eq(t, string(Ul([]string{"<a>"}, Attr{"class": `"x`, "onclick": "evil()", "bad name": "1"})), `<ul class="&#34;x"><li>&lt;a&gt;</li></ul>`)
	eq(t, string(AutoLink("buka www.contoh.id. <b>")), `buka <a href="http://www.contoh.id">www.contoh.id</a>. &lt;b&gt;`)
	eq(t, string(AutoLink("a@b.id")), `<a href="mailto:a@b.id">a@b.id</a>`)
	form := string(FormOpen("/x", "tok") + FormDropdown("k", []Choice{{"1", "Satu"}, {"2", "Dua"}}, []string{"2"}) + FormCheckbox("c", "y", true) + FormClose())
	for _, part := range []string{`action="/x" method="post"`, `name="csrf_token" type="hidden" value="tok"`, `<option value="2" selected>Dua</option>`, `checked="checked"`, "</form>"} {
		if !strings.Contains(form, part) {
			t.Errorf("tidak ada %q di %s", part, form)
		}
	}
	eq(t, string(FormOpen("/c", "tok", Attr{"method": "get"})), `<form action="/c" method="get">`)
	eq(t, string(FormButton("b", "x", Attr{"formaction": "javascript:1", "srcdoc": "<x>"})), `<button formaction="#" name="b" type="button">x</button>`)
	eq(t, PrepURL("contoh.id"), "http://contoh.id")
	eq(t, XSSClean(`<p onclick=x>a<script>b</script><a href="javascript:1">c</a></p>`), "<p>a<a>c</a></p>")
	eq(t, StripImageTags(`<img class=a src="/x.png" alt="y">`), "/x.png")
	eq(t, DoHash("abc", "md5"), "900150983cd24fb0d6963f7d28e17f72")
	if re, ok := PHPRegex("/^a+$/i"); !ok || !re.MatchString("AAA") {
		t.Error("regex")
	}
}

func TestFilesCookieCaptcha(t *testing.T) {
	dir := t.TempDir()
	for _, err := range []error{os.Mkdir(filepath.Join(dir, "sub"), 0o750), WriteFile(filepath.Join(dir, "sub", "a.txt"), []byte("a"), false),
		WriteFile(filepath.Join(dir, "sub", "a.txt"), []byte("b"), true)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	list, err := GetFilenames(dir)
	tree, err2 := DirectoryMap(dir, 0, false)
	if err != nil || err2 != nil || len(list) != 1 || list[0] != "sub/a.txt" || len(tree) != 1 || len(tree[0].Children) != 1 {
		t.Fatal(list, tree, err, err2)
	}
	info, err := GetFileInfo(filepath.Join(dir, "sub", "a.txt"))
	if err != nil || info.Size != 2 {
		t.Fatal(info, err)
	}
	if err := DeleteFiles(dir); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	SetCookie(w, "k", "a b;c", time.Hour, false)
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(w.Result().Cookies()[0])
	eq(t, GetCookie(r, "k"), "a b;c")
	w = httptest.NewRecorder()
	if err := ForceDownload(w, "../x\r\n.txt", []byte("isi")); err != nil || strings.ContainsAny(w.Header().Get("Content-Disposition"), "\r\n/") {
		t.Fatal(w.Header(), err)
	}

	c, err := NewCaptcha(5, 150, 50)
	if err != nil || len(c.Word) != 5 || !CaptchaMatches(c.Word, " "+strings.ToLower(c.Word)) || CaptchaMatches("", "") {
		t.Fatal(c.Word, err)
	}
	img, err := png.Decode(bytes.NewReader(c.PNG))
	if err != nil || img.Bounds().Dx() != 150 {
		t.Fatal(err)
	}
	if out := os.Getenv("EXPORT_SAMPLE_DIR"); out != "" {
		if err := os.WriteFile(filepath.Join(out, "captcha.png"), c.PNG, 0o640); err != nil {
			t.Fatal(err)
		}
	}
}
