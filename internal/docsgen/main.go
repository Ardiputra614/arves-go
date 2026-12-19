// Command docsgen writes llms.txt and llms-full.txt from README.md,
// AGENTS.md and docs/*.md, so AI tools can read the documentation in one go.
// Run it from the repository root after changing the docs:
//
//	go run ./internal/docsgen              # llms.txt and llms-full.txt
//	go run ./internal/docsgen -site _site  # the HTML docs site
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

const repo = "https://github.com/Ardiputra614/arves-go"
const raw = "https://raw.githubusercontent.com/Ardiputra614/arves-go/main/"

func main() {
	if len(os.Args) == 3 && os.Args[1] == "-site" {
		if _, err := buildSite(".", os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "docsgen:", err)
			os.Exit(1)
		}
		return
	}
	short, full, err := build(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, "docsgen:", err)
		os.Exit(1)
	}
	for name, body := range map[string]string{"llms.txt": short, "llms-full.txt": full} {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "docsgen:", err)
			os.Exit(1)
		}
	}
}

// anchor is the link GitHub gives a heading.
func anchor(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(h) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}

// firstSentence is the opening sentence under a heading, without markdown.
func firstSentence(lines []string) string {
	code := false
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "```") {
			code = !code
			continue
		}
		if code || l == "" || strings.HasPrefix(l, "|") || strings.HasPrefix(l, "#") || strings.HasPrefix(l, ">") {
			continue
		}
		l = strings.TrimLeft(l, "-*0123456789. ")
		l = strings.NewReplacer("**", "", "`", "").Replace(l)
		if i := strings.Index(l, ". "); i > 0 {
			l = l[:i+1]
		}
		if len(l) > 160 {
			l = l[:157] + "..."
		}
		return l
	}
	return ""
}

func build(root string) (short, full string, err error) {
	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		return "", "", err
	}
	agents, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		return "", "", err
	}
	extra, _ := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	sort.Strings(extra)

	var s strings.Builder
	s.WriteString("# ARVES GO\n\n")
	s.WriteString("> Framework web Go bergaya Laravel: HTML dari server dengan htmx, CLI `arves` untuk membuat kode, database, auth, API JSON dan panel admin. Lisensi MIT. Pesan error 3 baris dengan kode ARV-xxx.\n\n")
	s.WriteString("Semua isi dokumentasi dalam satu file: " + raw + "llms-full.txt\n\n")
	s.WriteString("## README\n\n")
	lines := strings.Split(string(readme), "\n")
	inCode := false
	for i, l := range lines {
		if strings.HasPrefix(l, "```") {
			inCode = !inCode
		}
		if inCode || !strings.HasPrefix(l, "## ") {
			continue
		}
		h := strings.TrimPrefix(l, "## ")
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(lines[j], "## ") {
				end = j
				break
			}
		}
		line := "- [" + strings.ReplaceAll(h, "`", "") + "](" + repo + "#" + anchor(h) + ")"
		if d := firstSentence(lines[i+1 : end]); d != "" {
			line += ": " + d
		}
		s.WriteString(line + "\n")
	}
	s.WriteString("\n## Untuk agen AI\n\n")
	s.WriteString("- [AGENTS.md](" + raw + "AGENTS.md): aturan, peta paket dan progres untuk agen AI yang mengubah framework ini.\n")
	if len(extra) > 0 {
		s.WriteString("\n## Panduan\n\n")
		for _, p := range extra {
			b, _ := os.ReadFile(p)
			title := filepath.Base(p)
			body := strings.Split(string(b), "\n")
			if len(body) > 0 && strings.HasPrefix(body[0], "# ") {
				title = strings.TrimPrefix(body[0], "# ")
			}
			line := "- [" + title + "](" + raw + "docs/" + filepath.Base(p) + ")"
			if d := firstSentence(body[1:]); d != "" {
				line += ": " + d
			}
			s.WriteString(line + "\n")
		}
	}

	var f strings.Builder
	f.WriteString("# ARVES GO: dokumentasi lengkap\n\n")
	f.WriteString("Dibuat oleh internal/docsgen dari README.md, AGENTS.md dan docs/. Jangan diubah langsung.\n\n")
	f.WriteString("<!-- README.md -->\n\n" + strings.TrimSpace(string(readme)) + "\n\n")
	f.WriteString("<!-- AGENTS.md -->\n\n" + strings.TrimSpace(string(agents)) + "\n")
	for _, p := range extra {
		b, _ := os.ReadFile(p)
		f.WriteString("\n<!-- docs/" + filepath.Base(p) + " -->\n\n" + strings.TrimSpace(string(b)) + "\n")
	}
	return s.String(), f.String(), nil
}
