package libraries

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

// ImageLib = image_lib CI3 (setara GD). WebP bisa dibaca, hasil disimpan JPEG/PNG/GIF.
type ImageLib struct {
	Quality   int // JPEG, bawaan 90
	MaxPixels int // bawaan 40 juta
}

func (l ImageLib) Open(path string) (img image.Image, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	limit := l.MaxPixels
	if limit <= 0 {
		limit = 40_000_000
	}
	if cfg.Width*cfg.Height > limit {
		return nil, fmt.Errorf("image: resolusi %dx%d terlalu besar", cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err = image.Decode(f)
	return img, err
}

// Save memilih format dari ekstensi tujuan.
func (l ImageLib) Save(path string, img image.Image) (err error) {
	var encode func(io.Writer) error
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		q := l.Quality
		if q <= 0 {
			q = 90
		}
		encode = func(w io.Writer) error { return jpeg.Encode(w, img, &jpeg.Options{Quality: q}) }
	case ".png":
		encode = func(w io.Writer) error { return png.Encode(w, img) }
	case ".gif":
		encode = func(w io.Writer) error { return gif.Encode(w, img, nil) }
	default:
		return fmt.Errorf("image: format %q tidak didukung", filepath.Ext(path))
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return encode(f)
}

// Scale mengubah ukuran. keepRatio: muat di dalam width x height; 0 = ikut sisi lain.
func Scale(src image.Image, width, height int, keepRatio bool) image.Image {
	b := src.Bounds()
	switch {
	case width <= 0 && height <= 0:
		width, height = b.Dx(), b.Dy()
	case width <= 0:
		width = max(b.Dx()*height/b.Dy(), 1)
	case height <= 0:
		height = max(b.Dy()*width/b.Dx(), 1)
	case keepRatio:
		if b.Dx()*height > b.Dy()*width {
			height = max(b.Dy()*width/b.Dx(), 1)
		} else {
			width = max(b.Dx()*height/b.Dy(), 1)
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

func Crop(src image.Image, x, y, width, height int) (image.Image, error) {
	r := image.Rect(x, y, x+width, y+height).Add(src.Bounds().Min).Intersect(src.Bounds())
	if r.Empty() {
		return nil, errors.New("image: area crop di luar gambar")
	}
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), src, r.Min, draw.Src)
	return dst, nil
}

// Rotate: "90", "180", "270" (searah jarum jam), "hor" atau "vrt" (cermin).
func Rotate(src image.Image, angle string) (image.Image, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if angle == "90" || angle == "270" {
		dw, dh = h, w
	}
	move := map[string]func(x, y int) (int, int){
		"90":  func(x, y int) (int, int) { return h - 1 - y, x },
		"180": func(x, y int) (int, int) { return w - 1 - x, h - 1 - y },
		"270": func(x, y int) (int, int) { return y, w - 1 - x },
		"hor": func(x, y int) (int, int) { return w - 1 - x, y },
		"vrt": func(x, y int) (int, int) { return x, h - 1 - y },
	}[angle]
	if move == nil {
		return nil, fmt.Errorf("image: sudut %q tidak didukung", angle)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			nx, ny := move(x, y)
			dst.Set(nx, ny, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst, nil
}

// Overlay menempel mark pada posisi (x, y) dengan opacity 0..1.
func Overlay(src, mark image.Image, x, y int, opacity float64) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	mask := image.NewUniform(color.Alpha{uint8(min(max(opacity, 0), 1) * 255)})
	r := image.Rect(x, y, x+mark.Bounds().Dx(), y+mark.Bounds().Dy())
	draw.DrawMask(dst, r, mark, mark.Bounds().Min, mask, image.Point{}, draw.Over)
	return dst
}

// TextMark membuat gambar teks (font bitmap) untuk watermark teks.
func TextMark(text string, c color.Color, scale int) image.Image {
	face := basicfont.Face7x13
	width := max(font.MeasureString(face, text).Ceil(), 1)
	small := image.NewRGBA(image.Rect(0, 0, width, 15))
	d := font.Drawer{Dst: small, Src: image.NewUniform(c), Face: face, Dot: fixed.P(0, 12)}
	d.DrawString(text)
	scale = max(scale, 1)
	dst := image.NewRGBA(image.Rect(0, 0, width*scale, 15*scale))
	draw.NearestNeighbor.Scale(dst, dst.Bounds(), small, small.Bounds(), draw.Src, nil)
	return dst
}

// Resize = $this->image_lib->resize() dari file ke file.
func (l ImageLib) Resize(from, to string, width, height int, keepRatio bool) error {
	img, err := l.Open(from)
	if err != nil {
		return err
	}
	return l.Save(to, Scale(img, width, height, keepRatio))
}
