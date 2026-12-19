package main

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The docs site is plain HTML built from the same Markdown as README.md,
// AGENTS.md, docs/ and packages/. go run ./internal/docsgen -site _site
// writes it; the docs workflow publishes it on GitHub Pages.

type page struct {
	slug, title, body string
}

// sections splits Markdown at its "## " headings, ignoring code blocks.
func sections(md string) (intro string, out []page) {
	lines := strings.Split(md, "\n")
	inCode := false
	var cur *page
	var buf []string
	done := func() {
		text := strings.Join(buf, "\n")
		if cur == nil {
			intro = text
		} else {
			cur.body = text
			out = append(out, *cur)
		}
		buf = nil
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "```") {
			inCode = !inCode
		}
		if !inCode && strings.HasPrefix(l, "## ") {
			done()
			h := strings.TrimPrefix(l, "## ")
			cur = &page{slug: anchor(h), title: strings.ReplaceAll(h, "`", "")}
			continue
		}
		buf = append(buf, l)
	}
	done()
	return intro, out
}

func titleOf(md, fallback string) (string, string) {
	if strings.HasPrefix(md, "# ") {
		first, rest, _ := strings.Cut(md, "\n")
		return strings.TrimPrefix(first, "# "), rest
	}
	return fallback, md
}

// buildSite writes the site into dir and returns the file names it wrote.
func buildSite(root, dir string) ([]string, error) {
	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		return nil, err
	}
	_, readmeBody := titleOf(string(readme), "ARVES GO")
	intro, secs := sections(readmeBody)

	// README anchors and repo files map to site pages.
	pageOf := map[string]string{}
	for _, s := range secs {
		pageOf["#"+s.slug] = s.slug + ".html"
	}
	extra := []struct{ file, slug string }{{"AGENTS.md", "agents"}, {"packages/README.md", "paket-resmi"}}
	docs, _ := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	sort.Strings(docs)
	for _, d := range docs {
		rel, _ := filepath.Rel(root, d)
		extra = append(extra, struct{ file, slug string }{filepath.ToSlash(rel), strings.TrimSuffix(filepath.Base(d), ".md")})
	}
	for _, e := range extra {
		pageOf[e.file] = e.slug + ".html"
	}
	link := func(t string) string {
		if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") {
			return t
		}
		if p, ok := pageOf[t]; ok {
			return p
		}
		if strings.HasPrefix(t, "#") {
			return t
		}
		t = strings.TrimPrefix(t, "./")
		if t == "llms.txt" || t == "llms-full.txt" {
			return t
		}
		if p, ok := pageOf[t]; ok {
			return p
		}
		return repo + "/blob/main/" + t // folders and files open on GitHub
	}

	pages := []page{{slug: "index", title: "ARVES GO", body: intro}}
	pages = append(pages, secs...)
	for _, e := range extra {
		b, err := os.ReadFile(filepath.Join(root, e.file))
		if err != nil {
			continue
		}
		t, body := titleOf(string(b), e.slug)
		pages = append(pages, page{slug: e.slug, title: t, body: body})
	}

	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	var nav strings.Builder
	for _, p := range pages {
		nav.WriteString(`<a href="` + p.slug + `.html" data-slug="` + p.slug + `">` + html.EscapeString(p.title) + "</a>\n")
	}
	var written []string
	for i, p := range pages {
		body := render(p.body, link)
		if p.slug == "index" {
			body += "<h2>Isi</h2>\n<ul class=\"toc\">\n"
			for _, s := range pages[1:] {
				body += `<li><a href="` + s.slug + `.html">` + html.EscapeString(s.title) + "</a></li>\n"
			}
			body += "</ul>\n"
		}
		var pager string
		if i > 0 {
			pager += `<a href="` + pages[i-1].slug + `.html">&larr; ` + html.EscapeString(pages[i-1].title) + "</a>"
		}
		if i < len(pages)-1 {
			pager += `<a class="next" href="` + pages[i+1].slug + `.html">` + html.EscapeString(pages[i+1].title) + " &rarr;</a>"
		}
		title := p.title
		if p.slug != "index" {
			title += " · ARVES GO"
		}
		out := strings.NewReplacer(
			"{{title}}", html.EscapeString(title),
			"{{h1}}", html.EscapeString(p.title),
			"{{nav}}", strings.Replace(nav.String(), `data-slug="`+p.slug+`"`, `data-slug="`+p.slug+`" class="on"`, 1),
			"{{body}}", body,
			"{{pager}}", pager,
			"{{edit}}", repo,
		).Replace(layout)
		name := p.slug + ".html"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(out), 0o600); err != nil {
			return nil, err
		}
		written = append(written, name)
	}
	if err := os.WriteFile(filepath.Join(dir, "style.css"), []byte(style), 0o600); err != nil {
		return nil, err
	}
	short, full, err := build(root)
	if err != nil {
		return nil, err
	}
	for name, b := range map[string]string{"llms.txt": short, "llms-full.txt": full, ".nojekyll": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b), 0o600); err != nil {
			return nil, err
		}
	}
	written = append(written, "style.css", "llms.txt", "llms-full.txt")
	fmt.Fprintf(os.Stderr, "docsgen: %d pages in %s\n", len(pages), dir)
	return written, nil
}

const layout = `<!doctype html>
<html lang="id">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{title}}</title>
<meta name="description" content="ARVES GO: framework web Go bergaya Laravel, HTML dari server dengan htmx.">
<link rel="stylesheet" href="style.css">
<link rel="alternate" type="text/plain" href="llms.txt" title="llms.txt">
</head>
<body>
<header><a class="brand" href="index.html"><span>A</span>ARVES GO</a><nav class="top"><a href="llms.txt">llms.txt</a><a href="{{edit}}">GitHub</a></nav></header>
<div class="wrap">
<aside>{{nav}}</aside>
<main>
<h1>{{h1}}</h1>
{{body}}
<footer class="pager">{{pager}}</footer>
</main>
</div>
</body>
</html>
`

const style = `:root{--bg:#fff;--fg:#1c1d21;--muted:#5d6170;--line:#e6e7eb;--code:#f4f5f7;--accent:#4f46e5}
@media (prefers-color-scheme:dark){:root{--bg:#121318;--fg:#e8e9ee;--muted:#9a9eab;--line:#2a2c35;--code:#1c1e25;--accent:#8b85ff}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.65 system-ui,-apple-system,"Segoe UI",sans-serif}
header{position:sticky;top:0;z-index:2;display:flex;align-items:center;justify-content:space-between;padding:.7rem 1.2rem;border-bottom:1px solid var(--line);background:var(--bg)}
.brand{font-weight:700;color:var(--fg);text-decoration:none;display:flex;gap:.5rem;align-items:center}
.brand span{display:inline-grid;place-items:center;width:1.8rem;height:1.8rem;border-radius:.5rem;background:var(--accent);color:#fff}
nav.top a{margin-left:1rem;color:var(--muted);text-decoration:none}
.wrap{display:grid;grid-template-columns:260px minmax(0,1fr);max-width:1200px;margin:0 auto}
aside{position:sticky;top:3.3rem;align-self:start;height:calc(100vh - 3.3rem);overflow:auto;padding:1rem;border-right:1px solid var(--line)}
aside a{display:block;padding:.3rem .6rem;border-radius:.4rem;color:var(--muted);text-decoration:none;font-size:.92rem}
aside a:hover{color:var(--fg)}aside a.on{background:var(--code);color:var(--fg);font-weight:600}
main{padding:1.5rem 2rem 3rem;min-width:0}h1{margin-top:0;line-height:1.2}
a{color:var(--accent)}code{background:var(--code);padding:.1rem .35rem;border-radius:.3rem;font-size:.9em}
pre{background:var(--code);padding:1rem;border-radius:.6rem;overflow:auto;border:1px solid var(--line)}pre code{background:none;padding:0}
.table{overflow:auto}table{border-collapse:collapse;width:100%;font-size:.94rem}th,td{border:1px solid var(--line);padding:.45rem .6rem;text-align:left;vertical-align:top}
blockquote{margin:1rem 0;padding:.6rem 1rem;border-left:4px solid var(--accent);background:var(--code);border-radius:.3rem}
.pager{display:flex;justify-content:space-between;gap:1rem;margin-top:3rem;padding-top:1rem;border-top:1px solid var(--line)}.pager .next{margin-left:auto}
@media (max-width:800px){.wrap{display:block}aside{position:static;height:auto;border-right:0;border-bottom:1px solid var(--line);display:flex;overflow-x:auto;gap:.2rem}aside a{white-space:nowrap}main{padding:1rem}}
`
