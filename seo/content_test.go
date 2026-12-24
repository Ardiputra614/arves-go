package seo

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestJSONLDCannotEndTheTag(t *testing.T) {
	h, err := JSONLD(map[string]any{"@type": "Product", "name": "</script><script>alert(1)</script>"})
	if err != nil || strings.Count(string(h), "</script>") != 1 || strings.Count(string(h), "<script") != 1 {
		t.Fatal(h, err)
	}
	h, _ = JSONLD(Breadcrumbs(Crumb{"Beranda", "https://t.test/"}, Crumb{Name: "Kopi"}))
	s := strings.TrimSuffix(strings.TrimPrefix(string(h), `<script type="application/ld+json">`), `</script>`)
	var v map[string]any
	if err := json.Unmarshal([]byte(s), &v); err != nil || v["@context"] != "https://schema.org" || len(v["itemListElement"].([]any)) != 2 {
		t.Fatal(s, err)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Kopi Susu & Teh": "kopi-susu-teh", "  Café Olé!! ": "cafe-ole", "日本": "", "a--b": "a-b", "": "",
		strings.Repeat("ab ", 60): strings.TrimSuffix(strings.Repeat("ab-", 34)[:100], "-"),
	} {
		if got := Slug(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestRSS(t *testing.T) {
	h := RSS(func(*http.Request) (Feed, error) {
		return Feed{Title: "Blog", Link: "https://t.test", Description: "d", Self: "https://t.test/rss.xml", Language: "id",
			Items: []FeedItem{{Title: "A & <B>", Link: "https://t.test/a", Published: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}}}, nil
	})
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest("GET", "/rss.xml", nil))
	var v struct {
		Items []struct {
			Title string `xml:"title"`
			Date  string `xml:"pubDate"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(w.Body.Bytes(), &v); err != nil || len(v.Items) != 1 || v.Items[0].Title != "A & <B>" || v.Items[0].Date != "Fri, 02 Jan 2026 03:04:05 +0000" {
		t.Fatal(err, w.Body)
	}
	if !strings.Contains(w.Body.String(), `xmlns:atom="http://www.w3.org/2005/Atom"`) || !strings.Contains(w.Body.String(), `<atom:link href="https://t.test/rss.xml" rel="self"`) {
		t.Fatal(w.Body)
	}
}
