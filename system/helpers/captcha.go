package helpers

import (
	"bytes"
	"encoding/base64"
	"html/template"
	"image"
	"image/color"
	"image/png"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// Captcha = create_captcha(). Simpan Word di session lalu bandingkan sekali pakai.
type Captcha struct {
	Word  string
	PNG   []byte
	Image template.HTML
}

// Huruf yang mudah tertukar (0/O, 1/l/I) tidak dipakai.
const captchaPool = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

func NewCaptcha(length, width, height int) (Captcha, error) {
	if length <= 0 {
		length = 6
	}
	width, height = max(width, 20*length), max(height, 40)
	word := make([]byte, length)
	for i := range word {
		word[i] = captchaPool[randomIndex(len(captchaPool))]
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{245, 246, 248, 255}), image.Point{}, draw.Src)
	step := width / length
	for i, ch := range word {
		small := image.NewRGBA(image.Rect(0, 0, 9, 15))
		d := font.Drawer{Dst: small, Src: image.NewUniform(color.RGBA{uint8(randomIndex(110)), uint8(randomIndex(110)), uint8(randomIndex(140)), 255}),
			Face: basicfont.Face7x13, Dot: fixed.P(1, 12)}
		d.DrawString(string(ch))
		w, h := step*3/4+randomIndex(step/5+1), height*3/5+randomIndex(height/5+1)
		x, y := i*step+randomIndex(max(step-w, 1)), randomIndex(max(height-h, 1))
		draw.ApproxBiLinear.Scale(img, image.Rect(x, y, x+w, y+h), small, small.Bounds(), draw.Over, nil)
	}
	for range 5 { // garis gangguan
		x0, y0, x1, y1 := 0, randomIndex(height), width-1, randomIndex(height)
		c := color.RGBA{uint8(randomIndex(180)), uint8(randomIndex(180)), uint8(randomIndex(180)), 255}
		for x := x0; x <= x1; x++ {
			img.Set(x, y0+(y1-y0)*x/max(x1, 1), c)
		}
	}
	for range width * height / 40 {
		img.Set(randomIndex(width), randomIndex(height), color.RGBA{120, 120, 140, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return Captcha{}, err
	}
	src := "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	return Captcha{Word: string(word), PNG: b.Bytes(), Image: template.HTML(`<img src="` + src + `" alt="captcha">`)}, nil
}

// CaptchaMatches membandingkan tanpa membedakan huruf besar/kecil.
func CaptchaMatches(word, answer string) bool {
	return word != "" && strings.EqualFold(word, strings.TrimSpace(answer))
}
