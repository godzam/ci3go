package libraries

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
)

// DangerousExts tidak pernah boleh diunggah, apa pun pengaturannya.
var DangerousExts = strings.Fields("php php3 php4 php5 php7 php8 phtml phar pht phps pl py rb cgi sh bash exe dll bat cmd com msi scr js mjs html htm xhtml shtml svg swf jsp asp aspx htaccess htpasswd ini user")

var scriptRe = regexp.MustCompile(`(?i)<\?(php|=)|<%@|#!\s*/(usr/)?bin/`)

var mimeByExt = map[string]string{"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp"}

const maxPixels = 40_000_000

// storedRe = bentuk path hasil Store: folder/folder/{32 hex}.{ext}
var storedRe = regexp.MustCompile(`^[a-z0-9_]+(/[a-z0-9_]+)*/[a-f0-9]{32}\.[a-z0-9]{1,10}$`)

// SizeLabel menulis ukuran KB sebagai "512 KB" atau "2 MB".
func SizeLabel(kb int) string {
	if kb >= 1024 {
		return strconv.FormatFloat(float64(kb)/1024, 'f', -1, 64) + " MB"
	}
	return strconv.Itoa(kb) + " KB"
}

// Uploader = upload lanjutan (cocok untuk form CRUD): memeriksa ukuran, ekstensi, isi file (bukan
// sekadar nama), mengecilkan gambar, lalu menyimpan dengan nama acak.
type Uploader struct {
	Root     string   // folder dasar (App.UploadPath)
	Dir      string   // subfolder di bawah Root, mis. "buku"
	Label    string   // nama field untuk pesan kesalahan
	MaxKB    int      // batas ukuran
	Types    []string // ekstensi yang diizinkan, huruf kecil tanpa titik
	Image    bool     // true = harus gambar valid (JPEG/PNG dikecilkan)
	MaxWidth int      // lebar maksimal gambar (0 = tidak diubah)
	Quality  int      // kualitas JPEG
}

// Accept = nilai atribut accept untuk <input type=file>.
func (u Uploader) Accept() string { return "." + strings.Join(u.Types, ",.") }

// Hint = petunjuk singkat di bawah input.
func (u Uploader) Hint() string {
	return strings.Join(u.Types, ", ") + " · maks. " + SizeLabel(u.MaxKB)
}

// Valid memastikan rel adalah path yang dibuat Store untuk Dir ini.
func (u Uploader) Valid(rel string) bool {
	return storedRe.MatchString(rel) && strings.HasPrefix(rel, strings.Trim(u.Dir, "/")+"/") && !strings.Contains(rel, "..")
}

// Store menyimpan file dan mengembalikan path relatifnya terhadap Root.
func (u Uploader) Store(h *multipart.FileHeader) (string, error) {
	if h.Size <= 0 {
		return "", errors.New(u.Label + " kosong.")
	}
	if h.Size > int64(u.MaxKB)*1024 {
		return "", errors.New(u.Label + " lebih besar dari " + SizeLabel(u.MaxKB) + ".")
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(h.Filename), "."))
	if ext == "" || slices.Contains(DangerousExts, ext) || !slices.Contains(u.Types, ext) {
		return "", errors.New(u.Label + " harus salah satu dari: " + strings.Join(u.Types, ", ") + ".")
	}
	src, err := h.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, int64(u.MaxKB)*1024+1))
	if err != nil {
		return "", err
	}
	if u.Image {
		invalid := errors.New(u.Label + " bukan gambar " + strings.ToUpper(ext) + " yang valid.")
		if mimeByExt[ext] == "" || http.DetectContentType(data) != mimeByExt[ext] {
			return "", invalid
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 {
			return "", invalid
		}
		if cfg.Width*cfg.Height > maxPixels {
			return "", errors.New(u.Label + " terlalu besar resolusinya.")
		}
		if smaller, ok := compressImage(data, mimeByExt[ext], u.MaxWidth, u.Quality); ok {
			data = smaller
		}
	} else if scriptRe.Match(data) {
		return "", errors.New(u.Label + " berisi kode dan ditolak.")
	}
	name := make([]byte, 16)
	if _, err := rand.Read(name); err != nil {
		return "", err
	}
	rel := strings.Trim(u.Dir, "/") + "/" + hex.EncodeToString(name) + "." + ext
	full := filepath.Join(u.Root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	return rel, os.WriteFile(full, data, 0o644)
}

// Remove menghapus file hasil Store. Path lain diabaikan.
func (u Uploader) Remove(rel string) error {
	if !u.Valid(rel) {
		return nil
	}
	err := os.Remove(filepath.Join(u.Root, filepath.FromSlash(rel)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// compressImage mengecilkan JPEG/PNG. GIF (animasi) dan WebP disimpan apa adanya.
// EXIF orientasi diterapkan karena metadata hilang saat disimpan ulang.
func compressImage(data []byte, mime string, maxWidth, quality int) ([]byte, bool) {
	if mime != "image/jpeg" && mime != "image/png" {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	changed := false
	if o := exifOrientation(data); mime == "image/jpeg" && (o == 3 || o == 6 || o == 8) {
		img, changed = rotate(img, o), true
	}
	if b := img.Bounds(); maxWidth > 0 && b.Dx() > maxWidth {
		dst := image.NewRGBA(image.Rect(0, 0, maxWidth, max(b.Dy()*maxWidth/b.Dx(), 1)))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img, changed = dst, true
	}
	var out bytes.Buffer
	if mime == "image/jpeg" {
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: quality})
	} else {
		err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img)
	}
	if err != nil || (!changed && out.Len() >= len(data)) {
		return nil, false
	}
	return out.Bytes(), true
}

func rotate(src image.Image, orientation int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if orientation != 3 {
		w, h = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range b.Dy() {
		for x := range b.Dx() {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			switch orientation {
			case 3:
				dst.Set(w-1-x, h-1-y, c)
			case 6:
				dst.Set(w-1-y, x, c)
			case 8:
				dst.Set(y, h-1-x, c)
			}
		}
	}
	return dst
}

func exifOrientation(d []byte) int {
	for i := 2; i+4 <= len(d) && d[i] == 0xFF; {
		n := int(binary.BigEndian.Uint16(d[i+2:]))
		if n < 2 || i+2+n > len(d) {
			break
		}
		if seg := d[i+4 : i+2+n]; d[i+1] == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			t := seg[6:]
			var bo binary.ByteOrder = binary.BigEndian
			if string(t[:2]) == "II" {
				bo = binary.LittleEndian
			}
			off := int(bo.Uint32(t[4:]))
			if off < 0 || off+2 > len(t) {
				break
			}
			for e := range int(bo.Uint16(t[off:])) {
				p := off + 2 + e*12
				if p+12 > len(t) {
					break
				}
				if bo.Uint16(t[p:]) == 0x0112 {
					return int(bo.Uint16(t[p+8:]))
				}
			}
			break
		}
		if d[i+1] == 0xDA {
			break
		}
		i += 2 + n
	}
	return 1
}
