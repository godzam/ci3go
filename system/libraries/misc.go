package libraries

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/smtp"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Pagination = pagination CI3 (page_query_string).
func Pagination(base string, total, perPage, current int) string {
	if perPage <= 0 || total <= perPage {
		return ""
	}
	last := (total + perPage - 1) / perPage
	current = min(max(current, 1), last)
	var b strings.Builder
	b.WriteString(`<nav class="pagination">`)
	for p := max(1, current-2); p <= min(last, current+2); p++ {
		if p == current {
			fmt.Fprintf(&b, "<strong>%d</strong> ", p)
		} else {
			fmt.Fprintf(&b, `<a href="%s?page=%d">%d</a> `, html.EscapeString(base), p, p)
		}
	}
	b.WriteString("</nav>")
	return b.String()
}

// Table = table library CI3; semua sel di-escape.
func Table(heading []string, rows [][]string) string {
	var b strings.Builder
	line := func(tag string, cells []string) {
		b.WriteString("<tr>")
		for _, c := range cells {
			b.WriteString("<" + tag + ">" + html.EscapeString(c) + "</" + tag + ">")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("<table><thead>")
	line("th", heading)
	b.WriteString("</thead><tbody>")
	for _, r := range rows {
		line("td", r)
	}
	b.WriteString("</tbody></table>")
	return b.String()
}

func Zip(files map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f, err := w.Create(strings.TrimLeft(filepath.ToSlash(filepath.Clean("/"+n)), "/"))
		if err != nil {
			return nil, err
		}
		if _, err := f.Write(files[n]); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Encryption memakai AES-256-GCM. Ciphertext CI3 lama tidak bisa dibaca.
type Encryption struct{ aead cipher.AEAD }

func NewEncryption(key string) (*Encryption, error) {
	if len(key) < 32 {
		return nil, errors.New("encryption_key minimal 32 karakter acak")
	}
	k := sha256.Sum256([]byte(key))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	a, err := cipher.NewGCM(block)
	return &Encryption{a}, err
}
func (e *Encryption) Encrypt(s string) (string, error) {
	n := make([]byte, e.aead.NonceSize())
	if _, err := rand.Read(n); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(e.aead.Seal(n, n, []byte(s), nil)), nil
}
func (e *Encryption) Decrypt(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) < e.aead.NonceSize() {
		return "", errors.New("ciphertext tidak valid")
	}
	p, err := e.aead.Open(nil, b[:e.aead.NonceSize()], b[e.aead.NonceSize():], nil)
	return string(p), err
}

// Upload = upload library: whitelist ekstensi, batas ukuran, nama acak.
type Upload struct {
	Path    string
	Allowed []string // contoh: jpg, png, pdf
	MaxSize int64
}

func (u Upload) Do(r *http.Request, field string) (string, error) {
	f, h, err := r.FormFile(field)
	if err != nil {
		return "", err
	}
	defer f.Close()
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(h.Filename), "."))
	ok := false
	for _, a := range u.Allowed {
		ok = ok || a == ext
	}
	if !ok {
		return "", errors.New("jenis file tidak diizinkan")
	}
	if u.MaxSize > 0 && h.Size > u.MaxSize {
		return "", errors.New("file terlalu besar")
	}
	head := make([]byte, 512)
	n, _ := f.Read(head)
	if want := mime.TypeByExtension("." + ext); strings.HasPrefix(want, "image/") && !strings.HasPrefix(http.DetectContentType(head[:n]), "image/") {
		return "", errors.New("isi file bukan gambar")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%x.%s", b, ext)
	out, err := os.OpenFile(filepath.Join(u.Path, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	_, cerr := io.Copy(out, f)
	if err := out.Close(); cerr == nil {
		cerr = err
	}
	return name, cerr
}

// Email = email library lewat SMTP (STARTTLS).
type Email struct{ Host, Port, User, Pass, From string }

func (e Email) Send(to, subject, htmlBody string) error {
	if strings.ContainsAny(to+subject+e.From, "\r\n") {
		return errors.New("header email tidak valid")
	}
	msg := "From: " + e.From + "\r\nTo: " + to + "\r\nSubject: " + mime.QEncoding.Encode("utf-8", subject) +
		"\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" + htmlBody
	var auth smtp.Auth
	if e.User != "" {
		auth = smtp.PlainAuth("", e.User, e.Pass, e.Host)
	}
	return smtp.SendMail(e.Host+":"+e.Port, auth, e.From, []string{to}, []byte(msg))
}
