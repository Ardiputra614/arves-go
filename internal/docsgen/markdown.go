package main

import (
	"html"
	"regexp"
	"strings"
)

// A small Markdown renderer for the docs site: headings, paragraphs, lists,
// tables, quotes, fenced code, inline code, bold and links. All text is
// escaped first, so nothing in the docs can inject HTML into the site.

var (
	reCode = regexp.MustCompile("`([^`]+)`")
	reBold = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reLink = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
)

// inline renders one line. link rewrites link targets.
func inline(s string, link func(string) string) string {
	var codes []string
	s = reCode.ReplaceAllStringFunc(s, func(m string) string {
		codes = append(codes, "<code>"+html.EscapeString(m[1:len(m)-1])+"</code>")
		return "\x00" + string(rune('a'+len(codes)-1)) + "\x00"
	})
	s = html.EscapeString(s)
	s = reBold.ReplaceAllString(s, "<strong>$1</strong>")
	s = reLink.ReplaceAllStringFunc(s, func(m string) string {
		p := reLink.FindStringSubmatch(m)
		target := link(html.UnescapeString(p[2]))
		if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") &&
			!strings.HasPrefix(target, "#") && !strings.HasSuffix(target, ".html") && !strings.Contains(target, ".html#") &&
			!strings.HasSuffix(target, ".txt") {
			return p[1] // anything else (javascript:, data:) stays plain text
		}
		return `<a href="` + html.EscapeString(target) + `">` + p[1] + `</a>`
	})
	for i, c := range codes {
		s = strings.Replace(s, "\x00"+string(rune('a'+i))+"\x00", c, 1)
	}
	return s
}

func cells(row string) []string {
	row = strings.TrimSpace(row)
	row = strings.TrimPrefix(row, "|")
	row = strings.TrimSuffix(row, "|")
	// a | inside `code` is part of the cell
	var out []string
	var b strings.Builder
	inCode := false
	for _, r := range row {
		switch {
		case r == '`':
			inCode = !inCode
			b.WriteRune(r)
		case r == '|' && !inCode && !strings.HasSuffix(b.String(), `\`):
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteRune(r)
		}
	}
	out = append(out, strings.TrimSpace(b.String()))
	for i := range out {
		out[i] = strings.ReplaceAll(out[i], `\|`, "|") // GitHub's escaped pipe
	}
	return out
}

var reOrdered = regexp.MustCompile(`^\d+\.\s+`)

// render turns Markdown into HTML. Headings get ids like GitHub's anchors.
func render(md string, link func(string) string) string {
	var out strings.Builder
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var para []string
	flush := func() {
		if len(para) > 0 {
			out.WriteString("<p>" + inline(strings.Join(para, " "), link) + "</p>\n")
			para = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "```"):
			flush()
			lang := strings.TrimPrefix(t, "```")
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			out.WriteString(`<pre><code class="lang-` + html.EscapeString(lang) + `">` + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
		case strings.HasPrefix(t, "#"):
			flush()
			n := len(t) - len(strings.TrimLeft(t, "#"))
			if n > 6 {
				n = 6
			}
			text := strings.TrimSpace(t[n:])
			tag := string(rune('0' + n))
			out.WriteString("<h" + tag + ` id="` + anchor(text) + `">` + inline(text, link) + "</h" + tag + ">\n")
		case strings.HasPrefix(t, "|"):
			flush()
			var rows [][]string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				rows = append(rows, cells(lines[i]))
			}
			i--
			out.WriteString("<div class=\"table\"><table>\n")
			for r, row := range rows {
				if r == 1 && len(row) > 0 && strings.Trim(row[0], "-: ") == "" {
					continue // the --- line under the header
				}
				tagc := "td"
				if r == 0 {
					tagc = "th"
				}
				out.WriteString("<tr>")
				for _, c := range row {
					out.WriteString("<" + tagc + ">" + inline(c, link) + "</" + tagc + ">")
				}
				out.WriteString("</tr>\n")
			}
			out.WriteString("</table></div>\n")
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") || reOrdered.MatchString(t):
			flush()
			ordered := reOrdered.MatchString(t)
			tag := "ul"
			if ordered {
				tag = "ol"
			}
			out.WriteString("<" + tag + ">\n")
			for ; i < len(lines); i++ {
				lt := strings.TrimSpace(lines[i])
				var item string
				switch {
				case ordered && reOrdered.MatchString(lt):
					item = reOrdered.ReplaceAllString(lt, "")
				case !ordered && (strings.HasPrefix(lt, "- ") || strings.HasPrefix(lt, "* ")):
					item = lt[2:]
				case lt != "" && strings.HasPrefix(lines[i], "  "):
					// a wrapped line belongs to the item before it
					out.WriteString(" " + inline(lt, link))
					continue
				default:
					item = ""
				}
				if item == "" {
					break
				}
				if !strings.HasSuffix(out.String(), "\n") {
					out.WriteString("</li>\n")
				}
				out.WriteString("<li>" + inline(item, link))
			}
			i--
			out.WriteString("</li>\n</" + tag + ">\n")
		case strings.HasPrefix(t, ">"):
			flush()
			var q []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				q = append(q, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")))
			}
			i--
			out.WriteString("<blockquote><p>" + inline(strings.Join(q, " "), link) + "</p></blockquote>\n")
		case t == "":
			flush()
		default:
			para = append(para, t)
		}
	}
	flush()
	return out.String()
}
