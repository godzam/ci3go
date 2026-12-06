package application

import (
	"bytes"
	"html/template"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// SanitizeHTML = App\Page\Html::sanitize: hanya tag teks yang dipertahankan,
// satu-satunya atribut adalah href yang aman pada <a>.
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
