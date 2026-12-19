// Package errs gives every framework error the same short shape:
// at most three lines of at most 100 characters each.
//
//	ARV-VIEW-007  resources/views/products/show.html:15  unknown function "rupiahh"
//	Cause: typo in a template helper name.
//	Fix: use {{ rupiah .Price }}; see the list of helpers in the README.
//
// English is the default. Set APP_LANG=id for Indonesian.
package errs

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// MaxLine is the longest a line of an error message may be, in characters.
const MaxLine = 100

var lang atomic.Value // "en" or "id"

func init() { lang.Store("en") }

// SetLang picks the language of error messages: "en" (default) or "id".
func SetLang(l string) {
	if l == "id" {
		lang.Store("id")
		return
	}
	lang.Store("en")
}

// Lang returns the current language of error messages.
func Lang() string { return lang.Load().(string) }

// Error is a framework error with a code, a place, a cause and a fix.
type Error struct {
	Code   string // for example ARV-VIEW-007
	File   string // file the user should open, if known
	Line   int    // line in File, if known
	Status int    // HTTP status, 500 when empty
	Args   []any  // values for the message, cause and fix
	Err    error  // the original error, if any
}

// New makes an error for code with the values that its message needs.
func New(code string, args ...any) *Error {
	return &Error{Code: code, Args: args}
}

// At sets the file and line of the error.
func (e *Error) At(file string, line int) *Error {
	e.File, e.Line = file, line
	return e
}

// Wrap keeps the original error, so errors.Is and errors.As still work.
func (e *Error) Wrap(err error) *Error {
	e.Err = err
	return e
}

// WithStatus sets the HTTP status to answer with.
func (e *Error) WithStatus(status int) *Error {
	e.Status = status
	return e
}

func (e *Error) Unwrap() error { return e.Err }

// HTTPStatus returns the status to answer with, 500 when none was set.
func (e *Error) HTTPStatus() int {
	if e.Status != 0 {
		return e.Status
	}
	if m, ok := catalog[e.Code]; ok && m.Status != 0 {
		return m.Status
	}
	return 500
}

// Error returns the three lines in the current language.
func (e *Error) Error() string { return e.Format(Lang()) }

// Message returns what is wrong, in the current language, without code or place.
func (e *Error) Message() string { return e.text(Lang()).Message }

// Format returns the three lines in the given language.
func (e *Error) Format(l string) string {
	t := e.text(l)
	first := e.Code
	if place := e.Place(); place != "" {
		first += "  " + place
	}
	first += "  " + t.Message
	lines := []string{clip(noBreaks(first))}
	if t.Cause != "" {
		lines = append(lines, clip(noBreaks(label(l, "cause")+t.Cause)))
	}
	if t.Fix != "" {
		lines = append(lines, clip(noBreaks(label(l, "fix")+t.Fix)))
	}
	return strings.Join(lines, "\n")
}

// Place returns "file:line", "file" or "".
func (e *Error) Place() string {
	switch {
	case e.File != "" && e.Line > 0:
		return fmt.Sprintf("%s:%d", e.File, e.Line)
	case e.File != "":
		return e.File
	}
	return ""
}

// Text is one error written out in one language.
type Text struct {
	Message string
	Cause   string
	Fix     string
	Detail  string
}

func (e *Error) text(l string) Text {
	m, ok := catalog[e.Code]
	if !ok {
		msg := e.Code
		if e.Err != nil {
			msg = e.Err.Error()
		}
		return Text{Message: oneLine(msg)}
	}
	t := m.EN
	if l == "id" && m.ID.Message != "" {
		t = m.ID
	}
	return Text{
		Message: oneLine(sprintf(t.Message, e.Args)),
		Cause:   oneLine(sprintf(t.Cause, e.Args)),
		Fix:     oneLine(sprintf(t.Fix, e.Args)),
		Detail:  sprintf(t.Detail, e.Args),
	}
}

// Explain returns the long explanation of a code, as used by arves explain.
func Explain(code, l string) (string, bool) {
	m, ok := catalog[code]
	if !ok {
		return "", false
	}
	t := m.EN
	if l == "id" && m.ID.Message != "" {
		t = m.ID
	}
	var b strings.Builder
	b.WriteString(code + "\n\n")
	b.WriteString(stripVerbs(t.Message) + "\n\n")
	b.WriteString(label(l, "cause") + stripVerbs(t.Cause) + "\n")
	b.WriteString(label(l, "fix") + stripVerbs(t.Fix) + "\n")
	if t.Detail != "" {
		b.WriteString("\n" + stripVerbs(t.Detail) + "\n")
	}
	return b.String(), true
}

// As finds an *Error in err's chain.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// Exit prints err in the three-line shape and stops the program.
// It does nothing when err is nil, so errs.Exit(app.Start()) is safe.
func Exit(err error) {
	if err == nil {
		return
	}
	if e, ok := As(err); ok {
		fmt.Fprintln(os.Stderr, e.Error())
	} else {
		fmt.Fprintln(os.Stderr, clip(err.Error()))
	}
	os.Exit(1)
}

func label(l, kind string) string {
	if l == "id" {
		if kind == "cause" {
			return "Penyebab: "
		}
		return "Perbaiki: "
	}
	if kind == "cause" {
		return "Cause: "
	}
	return "Fix: "
}

func sprintf(format string, args []any) string {
	if format == "" {
		return ""
	}
	out := fmt.Sprintf(format, args...)
	if i := strings.Index(out, "%!(EXTRA"); i >= 0 {
		out = out[:i]
	}
	return missing.ReplaceAllString(out, "?")
}

var verb = regexp.MustCompile(`%(\[\d+\])?[qsdv]`)

var missing = regexp.MustCompile(`%!\w\(MISSING\)`)

func stripVerbs(s string) string {
	return verb.ReplaceAllString(s, "…")
}

// noBreaks turns line breaks into spaces, so each part stays on its line.
func noBreaks(s string) string {
	return strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.Join(strings.Fields(s), " ")
}

func clip(s string) string {
	if utf8.RuneCountInString(s) <= MaxLine {
		return s
	}
	r := []rune(s)
	return string(r[:MaxLine-1]) + "…"
}

// Codes lists every known error code, sorted.
func Codes() []string {
	out := make([]string, 0, len(catalog))
	for c := range catalog {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}
