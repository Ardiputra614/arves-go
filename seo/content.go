package seo

import (
	"encoding/json"
	"encoding/xml"
	"html/template"
	"net/http"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// JSONLD writes structured data for search engines as a script tag. v is a
// map or struct in schema.org terms; "@context" is added when a map has none.
// The JSON is escaped, so text from users cannot end the tag:
//
//	seo.JSONLD(map[string]any{"@type": "Product", "name": p.Name})
//
// Browsers do not run it, so the strict default CSP allows it.
func JSONLD(v any) (template.HTML, error) {
	if m, ok := v.(map[string]any); ok && m["@context"] == nil {
		withContext := map[string]any{"@context": "https://schema.org"}
		for k, x := range m {
			withContext[k] = x
		}
		v = withContext
	}
	b, err := json.Marshal(v) // escapes <, > and &
	if err != nil {
		return "", err
	}
	return template.HTML(`<script type="application/ld+json">` + string(b) + `</script>`), nil
}

// Crumb is one step of a breadcrumb trail. URL is a full URL.
type Crumb struct{ Name, URL string }

// Breadcrumbs is the schema.org data for a trail, first page first. Pass it
// to JSONLD.
func Breadcrumbs(trail ...Crumb) map[string]any {
	items := make([]map[string]any, len(trail))
	for i, c := range trail {
		items[i] = map[string]any{"@type": "ListItem", "position": i + 1, "name": c.Name}
		if c.URL != "" {
			items[i]["item"] = c.URL
		}
	}
	return map[string]any{"@type": "BreadcrumbList", "itemListElement": items}
}

// Slug makes a URL part from a title: "Kopi Susu & Teh" becomes
// "kopi-susu-teh". It is at most 100 characters and passes the slug rule of
// validate, unless the title has no letter or digit: then it is "".
func Slug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(title)) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		case unicode.Is(unicode.Mn, r): // the accent of the letter before
		default:
			dash = true
		}
		if b.Len() >= 100 {
			break
		}
	}
	return strings.TrimRight(b.String()[:min(b.Len(), 100)], "-")
}

// Feed is an RSS 2.0 feed. Links are full URLs.
type Feed struct {
	Title, Link, Description string
	Self                     string // full URL of the feed itself
	Language                 string // such as "id"
	Items                    []FeedItem
}

// FeedItem is one article in a feed. Description is plain text.
type FeedItem struct {
	Title, Link, Description string
	Category                 string
	Published                time.Time
}

type rssLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description,omitempty"`
	Category    string `xml:"category,omitempty"`
	PubDate     string `xml:"pubDate,omitempty"`
}

// RSS serves the feed that load returns.
func RSS(load func(r *http.Request) (Feed, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, err := load(r)
		if err != nil {
			http.Error(w, "feed unavailable", http.StatusInternalServerError)
			return
		}
		type channel struct {
			Title       string    `xml:"title"`
			Link        string    `xml:"link"`
			Description string    `xml:"description"`
			Language    string    `xml:"language,omitempty"`
			Self        *rssLink  `xml:"atom:link"`
			Items       []rssItem `xml:"item"`
		}
		ch := channel{Title: f.Title, Link: f.Link, Description: f.Description, Language: f.Language}
		if f.Self != "" {
			ch.Self = &rssLink{Href: f.Self, Rel: "self", Type: "application/rss+xml"}
		}
		for _, it := range f.Items {
			x := rssItem{Title: it.Title, Link: it.Link, GUID: it.Link, Description: it.Description, Category: it.Category}
			if !it.Published.IsZero() {
				x.PubDate = it.Published.Format(time.RFC1123Z)
			}
			ch.Items = append(ch.Items, x)
		}
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		_, _ = w.Write([]byte(xml.Header))
		_ = xml.NewEncoder(w).Encode(struct {
			XMLName xml.Name `xml:"rss"`
			Version string   `xml:"version,attr"`
			Atom    string   `xml:"xmlns:atom,attr"`
			Channel channel  `xml:"channel"`
		}{Version: "2.0", Atom: "http://www.w3.org/2005/Atom", Channel: ch})
	}
}
