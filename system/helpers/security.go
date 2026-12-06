package helpers

import (
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// XSSClean = security->xss_clean() versi daftar-putih: hanya tag teks yang
// dipertahankan dan tautan yang aman.
func XSSClean(input string) string {
	return SanitizeHTML(input, func(u string) string {
		if safeURL(u) {
			return u
		}
		return ""
	})
}

// SanitizeHTML hanya mempertahankan tag teks; satu-satunya atribut adalah href
// pada <a> yang diizinkan oleh link.
func SanitizeHTML(input string, link func(string) string) string {
	if strings.TrimSpace(input) == "" {
		return ""
	}
	root := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(input), root)
	if err != nil {
		return template.HTMLEscapeString(input)
	}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	cleanNode(root, link, 0)
	var out bytes.Buffer
	for n := root.FirstChild; n != nil; n = n.NextSibling {
		if err := html.Render(&out, n); err != nil {
			return template.HTMLEscapeString(input)
		}
	}
	return strings.TrimSpace(out.String())
}

var (
	keepTags = strings.Fields("p br strong em b i u ul ol li h2 h3 h4 blockquote code pre span hr a")
	dropTags = strings.Fields("script style iframe frame frameset object embed applet svg math form template noscript textarea select option button input link meta base title head audio video canvas dialog portal xmp plaintext noembed noframes")
)

func cleanNode(parent *html.Node, link func(string) string, depth int) {
	for n := parent.FirstChild; n != nil; {
		next := n.NextSibling
		switch {
		case n.Type == html.TextNode:
		case n.Type != html.ElementNode || slices.Contains(dropTags, strings.ToLower(n.Data)) || n.Namespace != "" || depth > 100:
			parent.RemoveChild(n)
		default:
			cleanNode(n, link, depth+1)
			if !slices.Contains(keepTags, n.Data) {
				for child := n.FirstChild; child != nil; child = n.FirstChild {
					n.RemoveChild(child)
					parent.InsertBefore(child, n)
				}
				parent.RemoveChild(n)
				break
			}
			var attrs []html.Attribute
			if n.Data == "a" {
				for _, a := range n.Attr {
					if a.Namespace == "" && a.Key == "href" {
						if u := link(a.Val); u != "" {
							attrs = []html.Attribute{{Key: "href", Val: u}, {Key: "rel", Val: "noopener noreferrer"}}
						}
						break
					}
				}
			}
			n.Attr = attrs
		}
		n = next
	}
}

// security helper

// DoHash = do_hash(); algo: sha1 (bawaan CI3), md5, sha256. Bukan untuk password.
func DoHash(s, algo string) string {
	switch algo {
	case "md5":
		h := md5.Sum([]byte(s))
		return hex.EncodeToString(h[:])
	case "sha256":
		h := sha256.Sum256([]byte(s))
		return hex.EncodeToString(h[:])
	}
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

var imageTag = regexp.MustCompile(`(?i)<img\s[^>]*?src\s*=\s*["']?([^"'\s>]+)[^>]*>`)

func StripImageTags(s string) string { return imageTag.ReplaceAllString(s, "$1") }

func EncodePHPTags(s string) string {
	return strings.NewReplacer("<?", "&lt;?", "?>", "?&gt;").Replace(s)
}

// PHPRegex menerjemahkan pola berpembatas gaya PHP ("/^a+$/i") ke RE2.
func PHPRegex(p string) (*regexp.Regexp, bool) {
	if len(p) < 3 || len(p) > 300 {
		return nil, false
	}
	open := p[0]
	closer, ok := map[byte]byte{'/': '/', '#': '#', '~': '~', '!': '!', '%': '%', '@': '@', '(': ')', '{': '}', '[': ']'}[open]
	end := strings.LastIndexByte(p, closer)
	if !ok || end < 1 {
		return nil, false
	}
	flags := ""
	for _, f := range p[end+1:] {
		switch f {
		case 'i', 'm', 's':
			flags += string(f)
		case 'u', 'D':
		default:
			return nil, false
		}
	}
	body := strings.ReplaceAll(p[1:end], `\`+string(open), string(open))
	if flags != "" {
		body = "(?" + flags + ")" + body
	}
	re, err := regexp.Compile(body)
	return re, err == nil
}
