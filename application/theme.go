package application

import (
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
)

type rgb [3]float64

func toRGB(hex string) rgb {
	hex = strings.TrimPrefix(strings.ToLower(hex), "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	n, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || len(hex) != 6 {
		return rgb{}
	}
	return rgb{float64(n >> 16), float64(n >> 8 & 255), float64(n & 255)}
}

func (c rgb) hex() string {
	f := func(v float64) int { return int(math.Round(min(max(v, 0), 255))) }
	return fmt.Sprintf("#%02x%02x%02x", f(c[0]), f(c[1]), f(c[2]))
}

func (c rgb) list() string { return fmt.Sprintf("%.0f, %.0f, %.0f", c[0], c[1], c[2]) }

func (c rgb) mix(o rgb, w float64) rgb {
	for i := range c {
		c[i] = math.Round(c[i] + (o[i]-c[i])*w)
	}
	return c
}

func (c rgb) shade(w float64) rgb { return c.mix(rgb{}, w) }

func (c rgb) tint(w float64) rgb { return c.mix(rgb{255, 255, 255}, w) }

func (c rgb) luminance() float64 {
	var v [3]float64
	for i, x := range c {
		x /= 255
		if x <= 0.03928 {
			v[i] = x / 12.92
		} else {
			v[i] = math.Pow((x+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*v[0] + 0.7152*v[1] + 0.0722*v[2]
}

func ratio(a, b rgb) float64 {
	x, y := a.luminance(), b.luminance()
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func (c rgb) contrast() string {
	white := ratio(c, rgb{255, 255, 255})
	if white >= 4.5 || ratio(c, rgb{}) <= white {
		return "#ffffff"
	}
	return "#000000"
}

func palette(name, hex string, dark bool) string {
	c := toRGB(hex)
	if dark {
		for i := 0; i < 40 && ratio(c, toRGB("#212529")) < 4.5; i++ {
			c = c.tint(0.15)
		}
	}
	emphasis, subtle, border, hover, active := c.shade(0.6), c.tint(0.8), c.tint(0.6), c.shade(0.15), c.shade(0.2)
	if dark {
		emphasis, subtle, border, hover, active = c.tint(0.4), c.shade(0.8), c.shade(0.6), c.tint(0.15), c.tint(0.2)
	}
	var b strings.Builder
	set := func(property, value string) { b.WriteString(property + ":" + value + ";") }
	set("--bs-"+name, c.hex())
	set("--bs-"+name+"-rgb", c.list())
	set("--bs-"+name+"-text-emphasis", emphasis.hex())
	set("--bs-"+name+"-bg-subtle", subtle.hex())
	set("--bs-"+name+"-border-subtle", border.hex())
	set("--app-"+name+"-hover", hover.hex())
	set("--app-"+name+"-active", active.hex())
	set("--app-"+name+"-contrast", c.contrast())
	set("--app-"+name+"-hover-contrast", hover.contrast())
	s := b.String()
	if name == "primary" {
		s += fmt.Sprintf("--bs-link-color:%s;--bs-link-color-rgb:%s;--bs-link-hover-color:%s;--bs-focus-ring-color:rgba(%s, .25);", c.hex(), c.list(), hover.hex(), c.list())
	}
	return s
}

// themeCSS: nilai berasal dari settings yang sudah divalidasi.
func themeCSS(v map[string]string) template.CSS {
	shared := ""
	radius := map[string][]string{"none": {"0", "0", "0", "0", "0"}, "sm": {".2rem", ".15rem", ".3rem", ".4rem", ".6rem"}, "lg": {".6rem", ".4rem", ".9rem", "1.3rem", "2rem"}}
	if r, ok := radius[v["theme_radius"]]; ok {
		shared = fmt.Sprintf("--bs-border-radius:%s;--bs-border-radius-sm:%s;--bs-border-radius-lg:%s;--bs-border-radius-xl:%s;--bs-border-radius-xxl:%s;", r[0], r[1], r[2], r[3], r[4])
	}
	switch v["theme_font"] {
	case "serif":
		shared += `--bs-body-font-family:Georgia, Cambria, "Times New Roman", Times, serif;`
	case "mono":
		shared += `--bs-body-font-family:SFMono-Regular, Menlo, Monaco, Consolas, monospace;`
	}
	p, s := v["theme_primary"], v["theme_secondary"]
	return template.CSS(":root,[data-bs-theme=light]{" + palette("primary", p, false) + palette("secondary", s, false) + shared +
		"}[data-bs-theme=dark]{" + palette("primary", p, true) + palette("secondary", s, true) + "}")
}
