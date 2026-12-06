package helpers

import (
	"html"
	"html/template"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Attr = atribut tambahan elemen HTML.
type Attr map[string]string

var attrName = regexp.MustCompile(`^[A-Za-z_:][A-Za-z0-9_.:-]*$`)

// atribut yang berisi alamat dan karena itu skemanya diperiksa
var urlAttrs = []string{"href", "src", "action", "formaction", "poster", "data", "xlink:href", "background"}

func attrs(a ...Attr) string {
	merged := Attr{}
	for _, m := range a {
		for k, v := range m {
			merged[k] = v
		}
	}
	names := make([]string, 0, len(merged))
	for k := range merged {
		if l := strings.ToLower(k); attrName.MatchString(k) && !strings.HasPrefix(l, "on") && l != "srcdoc" {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	var b strings.Builder
	for _, k := range names {
		v := merged[k]
		if slices.Contains(urlAttrs, strings.ToLower(k)) && !safeURL(v) {
			v = "#"
		}
		b.WriteString(" " + k + `="` + html.EscapeString(v) + `"`)
	}
	return b.String()
}

var scheme = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:`)

func safeURL(u string) bool {
	u = strings.Map(func(r rune) rune {
		if r <= ' ' {
			return -1
		}
		return r
	}, u)
	s := strings.ToLower(scheme.FindString(u))
	return s == "" || s == "http:" || s == "https:" || s == "mailto:" || s == "tel:"
}

func el(tag, content string, a ...Attr) template.HTML {
	return template.HTML("<" + tag + attrs(a...) + ">" + content + "</" + tag + ">")
}

func void(tag string, a ...Attr) template.HTML { return template.HTML("<" + tag + attrs(a...) + ">") }

// html helper

func Heading(text string, level int, a ...Attr) template.HTML {
	return el("h"+strconv.Itoa(min(max(level, 1), 6)), html.EscapeString(text), a...)
}

func list(tag string, items []string, a ...Attr) template.HTML {
	var b strings.Builder
	for _, i := range items {
		b.WriteString("<li>" + html.EscapeString(i) + "</li>")
	}
	return el(tag, b.String(), a...)
}

func Ul(items []string, a ...Attr) template.HTML { return list("ul", items, a...) }
func Ol(items []string, a ...Attr) template.HTML { return list("ol", items, a...) }
func Img(src, alt string, a ...Attr) template.HTML {
	return void("img", append(a, Attr{"src": src, "alt": alt})...)
}
func LinkTag(href string) template.HTML { return void("link", Attr{"href": href, "rel": "stylesheet"}) }
func Meta(name, content string) template.HTML {
	return void("meta", Attr{"name": name, "content": content})
}
func Doctype() template.HTML { return "<!DOCTYPE html>" }

// url helper

func Anchor(url, title string, a ...Attr) template.HTML {
	if title == "" {
		title = url
	}
	return el("a", html.EscapeString(title), append(a, Attr{"href": url})...)
}

func Mailto(email, title string) template.HTML {
	if title == "" {
		title = email
	}
	return Anchor("mailto:"+email, title)
}

// SafeMailto menulis alamat sebagai entitas agar tidak mudah dipanen bot.
func SafeMailto(email, title string) template.HTML {
	encode := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			b.WriteString("&#" + strconv.Itoa(int(r)) + ";")
		}
		return b.String()
	}
	if title == "" {
		title = email
	}
	return template.HTML(`<a href="` + encode("mailto:"+email) + `">` + encode(title) + `</a>`)
}

func PrepURL(u string) string {
	if u == "" || u == "http://" {
		return ""
	}
	if !scheme.MatchString(u) {
		return "http://" + u
	}
	return u
}

var linkable = regexp.MustCompile(`(?i)\b(https?://[^\s<>"']+[^\s<>"'.,;:!?)]|www\.[^\s<>"']+[^\s<>"'.,;:!?)]|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,})`)

// AutoLink mengubah URL dan email dalam teks biasa menjadi tautan; teks lain di-escape.
func AutoLink(s string) template.HTML {
	var b strings.Builder
	last := 0
	for _, m := range linkable.FindAllStringIndex(s, -1) {
		b.WriteString(html.EscapeString(s[last:m[0]]))
		x := s[m[0]:m[1]]
		href := x
		switch {
		case strings.HasPrefix(strings.ToLower(x), "www."):
			href = "http://" + x
		case !strings.Contains(x, "://"):
			href = "mailto:" + x
		}
		b.WriteString(string(Anchor(href, x)))
		last = m[1]
	}
	b.WriteString(html.EscapeString(s[last:]))
	return template.HTML(b.String())
}

// form helper. Token CSRF wajib disertakan pada FormOpen untuk method post.

func FormOpen(action, csrf string, a ...Attr) template.HTML {
	merged := Attr{"method": "post"}
	for _, m := range a {
		for k, v := range m {
			merged[strings.ToLower(k)] = v
		}
	}
	merged["action"] = action
	out := "<form" + attrs(merged) + ">"
	if csrf != "" && !strings.EqualFold(merged["method"], "get") { // token jangan masuk URL
		out += string(FormHidden("csrf_token", csrf))
	}
	return template.HTML(out)
}

func FormOpenMultipart(action, csrf string, a ...Attr) template.HTML {
	return FormOpen(action, csrf, append(a, Attr{"enctype": "multipart/form-data"})...)
}

func FormClose() template.HTML { return "</form>" }

func input(kind, name, value string, a ...Attr) template.HTML {
	return void("input", append([]Attr{{"type": kind, "name": name, "value": value}}, a...)...)
}

func FormHidden(name, value string) template.HTML           { return input("hidden", name, value) }
func FormInput(name, value string, a ...Attr) template.HTML { return input("text", name, value, a...) }
func FormPassword(name string, a ...Attr) template.HTML     { return input("password", name, "", a...) }
func FormUpload(name string, a ...Attr) template.HTML {
	return void("input", append([]Attr{{"type": "file", "name": name}}, a...)...)
}
func FormSubmit(name, value string, a ...Attr) template.HTML {
	return input("submit", name, value, a...)
}

func FormTextarea(name, value string, a ...Attr) template.HTML {
	return el("textarea", html.EscapeString(value), append(a, Attr{"name": name})...)
}

func checkable(kind, name, value string, checked bool, a ...Attr) template.HTML {
	if checked {
		a = append(a, Attr{"checked": "checked"})
	}
	return input(kind, name, value, a...)
}

func FormCheckbox(name, value string, checked bool, a ...Attr) template.HTML {
	return checkable("checkbox", name, value, checked, a...)
}
func FormRadio(name, value string, checked bool, a ...Attr) template.HTML {
	return checkable("radio", name, value, checked, a...)
}

// Choice = satu <option>.
type Choice struct{ Value, Label string }

func FormDropdown(name string, options []Choice, selected []string, a ...Attr) template.HTML {
	var b strings.Builder
	for _, o := range options {
		sel := ""
		if slices.Contains(selected, o.Value) {
			sel = " selected"
		}
		b.WriteString(`<option value="` + html.EscapeString(o.Value) + `"` + sel + ">" + html.EscapeString(o.Label) + "</option>")
	}
	return el("select", b.String(), append(a, Attr{"name": name})...)
}

func FormLabel(text, forID string) template.HTML {
	return el("label", html.EscapeString(text), Attr{"for": forID})
}

func FormButton(name, content string, a ...Attr) template.HTML {
	return el("button", html.EscapeString(content), append([]Attr{{"type": "button", "name": name}}, a...)...)
}
