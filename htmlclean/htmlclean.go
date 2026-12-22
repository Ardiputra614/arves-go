// Package htmlclean makes HTML from an editor safe to show. Keep what was
// typed in the database and clean it when you show it:
//
//	clean := htmlclean.Policy{Site: app.Config.URL}
//	c.View("blog/show", web.Map{"Body": clean.HTML(post.Body), "Summary": htmlclean.Text(post.Body, 160)})
//
// Only tags and attributes on a fixed list stay. Scripts, styles, frames,
// forms and SVG go, with all they hold; other tags go but their text stays.
// Links and pictures may only point to http(s), mailto, tel or this site.
package htmlclean

import (
	"html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Policy says what stays besides the fixed list. The zero value is the
// strictest and works for most sites.
type Policy struct {
	// Site is your own address (APP_URL). Links to other sites get
	// rel="nofollow". Empty: every full link counts as another site.
	Site string
	// Class says which CSS classes may stay. Nil: none.
	Class func(name string) bool
	// StyleClass turns the style attribute of a tag, which is always removed
	// because the CSP refuses it, into CSS classes of your own. An editor
	// writes style="text-align:center"; return "text-center" for it. The old
	// align attribute arrives as the same style. The classes it returns are
	// not checked by Class.
	StyleClass func(tag, style string) []string
}

// dropped goes with everything inside.
var dropped = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Iframe: true, atom.Object: true,
	atom.Embed: true, atom.Noscript: true, atom.Template: true, atom.Svg: true,
	atom.Math: true, atom.Form: true, atom.Input: true, atom.Button: true,
	atom.Textarea: true, atom.Select: true, atom.Option: true, atom.Link: true,
	atom.Meta: true, atom.Base: true, atom.Title: true, atom.Head: true,
	atom.Frame: true, atom.Frameset: true, atom.Applet: true, atom.Audio: true,
	atom.Video: true, atom.Source: true, atom.Canvas: true, atom.Dialog: true,
	atom.Noembed: true, atom.Noframes: true, atom.Xmp: true, atom.Plaintext: true,
}

// allowed lists the tags that stay, with their attributes.
var allowed = map[atom.Atom][]string{
	atom.P: nil, atom.Br: nil, atom.Hr: nil, atom.Div: nil, atom.Span: nil,
	atom.H1: nil, atom.H2: nil, atom.H3: nil, atom.H4: nil, atom.H5: nil, atom.H6: nil,
	atom.Strong: nil, atom.B: nil, atom.Em: nil, atom.I: nil, atom.U: nil,
	atom.S: nil, atom.Strike: nil, atom.Del: nil, atom.Ins: nil, atom.Mark: nil,
	atom.Sub: nil, atom.Sup: nil, atom.Small: nil,
	atom.Blockquote: nil, atom.Pre: nil, atom.Code: nil,
	atom.Ul: nil, atom.Ol: {"start"}, atom.Li: nil,
	atom.A:      {"href", "title", "target"},
	atom.Img:    {"src", "alt", "title", "width", "height"},
	atom.Figure: nil, atom.Figcaption: nil,
	atom.Table: nil, atom.Thead: nil, atom.Tbody: nil, atom.Tfoot: nil,
	atom.Tr: nil, atom.Th: {"colspan", "rowspan"}, atom.Td: {"colspan", "rowspan"},
	atom.Caption: nil,
}

// HTML returns the safe version of src. A <h1> becomes <h2>, because the
// page has its own title, and pictures load when they come into view.
func (p Policy) HTML(src string) template.HTML {
	if strings.TrimSpace(src) == "" {
		return ""
	}
	nodes, err := html.ParseFragment(strings.NewReader(src), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return template.HTML(html.EscapeString(src)) // #nosec G203 -- escaped
	}
	var b strings.Builder
	for _, n := range nodes {
		for _, c := range p.clean(n) {
			if err := html.Render(&b, c); err != nil {
				return template.HTML(html.EscapeString(src)) // #nosec G203 -- escaped
			}
		}
	}
	return template.HTML(b.String()) // #nosec G203 -- built from the allowed list only
}

// clean returns safe copies of n: none, one, or its children when only the
// tag itself goes.
func (p Policy) clean(n *html.Node) []*html.Node {
	if n.Type == html.TextNode {
		return []*html.Node{{Type: html.TextNode, Data: n.Data}}
	}
	if n.Type != html.ElementNode || dropped[n.DataAtom] || n.Namespace != "" {
		return nil
	}
	var kids []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		kids = append(kids, p.clean(c)...)
	}
	attrs, ok := allowed[n.DataAtom]
	if !ok {
		return kids
	}
	tag := n.DataAtom
	if tag == atom.H1 {
		tag = atom.H2
	}
	el := &html.Node{Type: html.ElementNode, Data: tag.String(), DataAtom: tag, Attr: p.attrs(n, attrs)}
	if tag == atom.Img && attr(el.Attr, "src") == "" {
		return nil
	}
	for _, c := range kids {
		el.AppendChild(c)
	}
	return []*html.Node{el}
}

func (p Policy) attrs(n *html.Node, allow []string) []html.Attribute {
	var out []html.Attribute
	var classes []string
	for _, a := range n.Attr {
		if a.Namespace != "" {
			continue
		}
		val := strings.TrimSpace(a.Val)
		switch a.Key {
		case "class":
			for _, c := range strings.Fields(val) {
				if p.Class != nil && p.Class(c) {
					classes = append(classes, c)
				}
			}
			continue
		case "style":
			if p.StyleClass != nil {
				classes = append(classes, p.StyleClass(n.Data, val)...)
			}
			continue
		case "align": // how older editors wrote text-align
			if p.StyleClass != nil {
				classes = append(classes, p.StyleClass(n.Data, "text-align:"+val)...)
			}
			continue
		}
		if !slices.Contains(allow, a.Key) || !valid(a.Key, val) {
			continue
		}
		out = append(out, html.Attribute{Key: a.Key, Val: val})
	}
	switch n.DataAtom {
	case atom.A:
		var rel []string
		if p.external(attr(out, "href")) {
			rel = append(rel, "nofollow")
		}
		if len(rel) > 0 || attr(out, "target") != "" {
			rel = append(rel, "noopener", "noreferrer")
			out = append(out, html.Attribute{Key: "rel", Val: strings.Join(rel, " ")})
		}
	case atom.Img:
		if !slices.ContainsFunc(out, func(a html.Attribute) bool { return a.Key == "alt" }) {
			out = append(out, html.Attribute{Key: "alt"})
		}
		out = append(out, html.Attribute{Key: "loading", Val: "lazy"}, html.Attribute{Key: "decoding", Val: "async"})
	}
	if len(classes) > 0 {
		var once []string
		for _, c := range classes {
			if !slices.Contains(once, c) {
				once = append(once, c)
			}
		}
		out = append(out, html.Attribute{Key: "class", Val: strings.Join(once, " ")})
	}
	return out
}

func valid(key, val string) bool {
	switch key {
	case "href":
		return safeURL(val, false)
	case "src":
		return safeURL(val, true)
	case "target":
		return val == "_blank"
	case "width", "height", "start", "colspan", "rowspan":
		n, err := strconv.Atoi(val)
		return err == nil && n >= 0 && n <= 5000
	}
	return true // title, alt: plain text, escaped when written
}

// safeURL accepts http(s) with a host, mailto and tel (links only), paths on
// this site and #anchors. Pictures may be data: too, but never SVG.
func safeURL(raw string, picture bool) bool {
	if raw == "" || strings.ContainsFunc(raw, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) {
		return false
	}
	if lower := strings.ToLower(raw); strings.HasPrefix(lower, "data:") {
		return picture && slices.ContainsFunc([]string{"png", "jpeg", "jpg", "gif", "webp"}, func(t string) bool {
			return strings.HasPrefix(lower, "data:image/"+t+";")
		})
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto", "tel":
		return !picture
	case "":
		return !strings.HasPrefix(raw, "//")
	}
	return false
}

func (p Policy) external(href string) bool {
	u, err := url.Parse(href)
	if err != nil || u.Host == "" {
		return false
	}
	bare := func(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }
	own, err := url.Parse(p.Site)
	return err != nil || own.Host == "" || bare(u.Hostname()) != bare(own.Hostname())
}

func attr(list []html.Attribute, key string) string {
	for _, a := range list {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// Text returns only the words of src, for summaries and meta descriptions.
// max > 0 cuts at a word and adds an ellipsis. The result is plain text:
// templates still escape it.
func Text(src string, max int) string {
	nodes, err := html.ParseFragment(strings.NewReader(src), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		if n.Type != html.ElementNode || dropped[n.DataAtom] {
			return
		}
		inline := slices.Contains([]atom.Atom{atom.A, atom.B, atom.Strong, atom.I, atom.Em, atom.U, atom.S, atom.Span, atom.Mark, atom.Code, atom.Sub, atom.Sup, atom.Small, atom.Del, atom.Ins}, n.DataAtom)
		if !inline {
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if !inline {
			b.WriteByte(' ')
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	text := strings.Join(strings.Fields(b.String()), " ")
	if r := []rune(text); max > 0 && len(r) > max {
		cut := string(r[:max])
		if i := strings.LastIndex(cut, " "); i > max/2 {
			cut = cut[:i]
		}
		text = strings.TrimRight(cut, " ,.;:") + "…"
	}
	return text
}
