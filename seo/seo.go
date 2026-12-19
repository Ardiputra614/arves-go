// Package seo writes meta tags, sitemap.xml and robots.txt.
//
// In a controller:  c.View("products/show", web.Map{"SEO": seo.Meta{Title: p.Name, Description: p.Summary}})
// In the layout:    {{seo_tags .}}   (view helper, falls back to .Title)
package seo

import (
	"encoding/xml"
	"html/template"
	"net/http"
	"strings"
	"time"
)

// Meta is what search engines and link previews read.
type Meta struct {
	Title       string
	Description string
	Canonical   string // full URL of the page
	Image       string // full URL of a preview image
	Type        string // og:type, default "website"
	NoIndex     bool
	SiteName    string
}

// Tags renders the meta tags. All values are escaped.
func (m Meta) Tags() template.HTML {
	e := template.HTMLEscapeString
	var b strings.Builder
	if m.Title != "" {
		b.WriteString(`<title>` + e(m.Title) + "</title>\n")
		b.WriteString(`<meta property="og:title" content="` + e(m.Title) + "\">\n")
	}
	if m.Description != "" {
		d := m.Description
		if r := []rune(d); len(r) > 160 {
			d = string(r[:157]) + "..."
		}
		b.WriteString(`<meta name="description" content="` + e(d) + "\">\n")
		b.WriteString(`<meta property="og:description" content="` + e(d) + "\">\n")
	}
	if m.Canonical != "" {
		b.WriteString(`<link rel="canonical" href="` + e(m.Canonical) + "\">\n")
		b.WriteString(`<meta property="og:url" content="` + e(m.Canonical) + "\">\n")
	}
	if m.Image != "" {
		b.WriteString(`<meta property="og:image" content="` + e(m.Image) + "\">\n")
		b.WriteString(`<meta name="twitter:card" content="summary_large_image">` + "\n")
	}
	typ := m.Type
	if typ == "" {
		typ = "website"
	}
	b.WriteString(`<meta property="og:type" content="` + e(typ) + "\">\n")
	if m.SiteName != "" {
		b.WriteString(`<meta property="og:site_name" content="` + e(m.SiteName) + "\">\n")
	}
	if m.NoIndex {
		b.WriteString(`<meta name="robots" content="noindex, nofollow">` + "\n")
	}
	return template.HTML(b.String())
}

// URL is one entry in a sitemap.
type URL struct {
	Loc        string     `xml:"loc"`
	LastMod    *time.Time `xml:"-"`
	LastModStr string     `xml:"lastmod,omitempty"`
	ChangeFreq string     `xml:"changefreq,omitempty"`
	Priority   string     `xml:"priority,omitempty"`
}

// Sitemap serves sitemap.xml from the URLs that list returns.
func Sitemap(list func(r *http.Request) ([]URL, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		urls, err := list(r)
		if err != nil {
			http.Error(w, "sitemap unavailable", http.StatusInternalServerError)
			return
		}
		for i := range urls {
			if urls[i].LastMod != nil {
				urls[i].LastModStr = urls[i].LastMod.UTC().Format("2006-01-02")
			}
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Write([]byte(xml.Header))
		xml.NewEncoder(w).Encode(struct {
			XMLName xml.Name `xml:"urlset"`
			NS      string   `xml:"xmlns,attr"`
			URLs    []URL    `xml:"url"`
		}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: urls})
	}
}

// Robots serves robots.txt. In production it allows everything except
// disallow and points to the sitemap; elsewhere it blocks all crawlers so
// staging sites do not end up in search results.
func Robots(production bool, sitemapURL string, disallow ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if !production {
			w.Write([]byte("User-agent: *\nDisallow: /\n"))
			return
		}
		var b strings.Builder
		b.WriteString("User-agent: *\n")
		if len(disallow) == 0 {
			b.WriteString("Disallow:\n")
		}
		for _, d := range disallow {
			b.WriteString("Disallow: " + d + "\n")
		}
		if sitemapURL != "" {
			b.WriteString("Sitemap: " + sitemapURL + "\n")
		}
		w.Write([]byte(b.String()))
	}
}
