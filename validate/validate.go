// Package validate checks input with rules written as struct tags:
//
//	type ProductForm struct {
//	    Name  string `form:"name"  validate:"required,max=120"`
//	    Price int64  `form:"price" validate:"required,min=0"`
//	    Email string `form:"email" validate:"omitempty,email"`
//	}
//
// Rules: required, omitempty, min, max, len, maxbytes (for new passwords:
// maxbytes=72, the most bcrypt takes), slug, email, url, in=a|b|c, numeric,
// alpha, alphanum, uuid, date (YYYY-MM-DD), confirmed (needs Field +
// "Confirmation"), and regex is left out on purpose: write a Check method
// for anything special.
package validate

import (
	"fmt"
	"math"
	"net/mail"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Errors maps a field name to its messages. It is also an error.
type Errors map[string][]string

func (e Errors) Error() string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+strings.Join(e[k], ", "))
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// Add records a message for a field. Use it in your own checks.
func (e Errors) Add(field, msg string) { e[field] = append(e[field], msg) }

// First returns the first message for a field, or "".
func (e Errors) First(field string) string {
	if m := e[field]; len(m) > 0 {
		return m[0]
	}
	return ""
}

// Checker lets a struct add its own rules after the tags pass.
type Checker interface{ Check(e Errors) }

var messages = map[string]map[string]string{
	"en": {
		"required": "is required", "min_s": "must be at least %s characters", "max_s": "may not be longer than %s characters",
		"min_n": "must be at least %s", "max_n": "may not be greater than %s", "len": "must be exactly %s characters", "maxbytes": "is too long",
		"slug":  "may only contain lowercase letters, digits and single dashes",
		"email": "must be a valid email address", "url": "must be a valid URL", "in": "must be one of: %s",
		"numeric": "must be a number", "alpha": "may only contain letters", "alphanum": "may only contain letters and digits",
		"uuid": "must be a valid UUID", "date": "must be a date like 2026-12-31", "confirmed": "confirmation does not match",
	},
	"id": {
		"required": "wajib diisi", "min_s": "minimal %s karakter", "max_s": "maksimal %s karakter",
		"min_n": "minimal %s", "max_n": "maksimal %s", "len": "harus tepat %s karakter", "maxbytes": "terlalu panjang",
		"slug":  "hanya boleh huruf kecil, angka dan satu tanda hubung di antaranya",
		"email": "harus alamat email yang benar", "url": "harus URL yang benar", "in": "harus salah satu dari: %s",
		"numeric": "harus angka", "alpha": "hanya boleh huruf", "alphanum": "hanya boleh huruf dan angka",
		"uuid": "harus UUID yang benar", "date": "harus tanggal seperti 2026-12-31", "confirmed": "konfirmasi tidak sama",
	},
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Slug reports whether s is a URL part such as "kopi-susu".
func Slug(s string) bool { return slugRe.MatchString(s) }

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Struct checks v (a struct or pointer to one) and returns Errors, or nil.
// lang picks the message language: "en" or "id".
func Struct(v any, lang string) error {
	msgs, ok := messages[lang]
	if !ok {
		msgs = messages["en"]
	}
	rv := reflect.Indirect(reflect.ValueOf(v))
	rt := rv.Type()
	errs := Errors{}
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		tag := f.Tag.Get("validate")
		if tag == "" || !f.IsExported() {
			continue
		}
		name := fieldName(f)
		fv := rv.Field(i)
		rules := strings.Split(tag, ",")
		empty := isEmpty(fv)
		if empty && contains(rules, "omitempty") {
			continue
		}
		for _, rule := range rules {
			key, arg, _ := strings.Cut(rule, "=")
			msg := check(key, arg, fv, empty, rv, f.Name)
			if msg == "" {
				continue
			}
			m := msgs[msg]
			if strings.Contains(m, "%s") {
				m = fmt.Sprintf(m, strings.ReplaceAll(arg, "|", ", "))
			}
			errs.Add(name, m)
			if key == "required" {
				break
			}
		}
	}
	if len(errs) == 0 {
		if c, ok := v.(Checker); ok {
			c.Check(errs)
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

func fieldName(f reflect.StructField) string {
	for _, t := range []string{"form", "json"} {
		if n, _, _ := strings.Cut(f.Tag.Get(t), ","); n != "" && n != "-" {
			return n
		}
	}
	return strings.ToLower(f.Name)
}

func check(rule, arg string, v reflect.Value, empty bool, parent reflect.Value, field string) string {
	s := fmt.Sprint(v.Interface())
	isStr := v.Kind() == reflect.String
	switch rule {
	case "required":
		if empty {
			return "required"
		}
	case "min", "max":
		n, _ := strconv.ParseFloat(arg, 64)
		var got float64
		suffix := "_n"
		switch {
		case isStr:
			got, suffix = float64(utf8.RuneCountInString(s)), "_s"
		case v.CanInt():
			got = float64(v.Int())
		case v.CanUint():
			got = float64(v.Uint())
		case v.CanFloat():
			got = v.Float()
		case v.Kind() == reflect.Slice:
			got, suffix = float64(v.Len()), "_n"
		}
		if (rule == "min" && got < n) || (rule == "max" && got > n) {
			return rule + suffix
		}
	case "slug":
		if !slugRe.MatchString(s) {
			return "slug"
		}
	case "maxbytes":
		if n, _ := strconv.Atoi(arg); len(s) > n {
			return "maxbytes"
		}
	case "len":
		n, _ := strconv.Atoi(arg)
		if utf8.RuneCountInString(s) != n {
			return "len"
		}
	case "email":
		a, err := mail.ParseAddress(s)
		if err != nil || a.Address != s || !strings.Contains(s[strings.LastIndex(s, "@"):], ".") {
			return "email"
		}
	case "url":
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "url"
		}
	case "in":
		if !contains(strings.Split(arg, "|"), s) {
			return "in"
		}
	case "numeric":
		// ParseFloat also takes "NaN", "Inf" and "1e999"; none is a number a
		// form should accept, and NaN breaks every comparison after it.
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "numeric"
		}
	case "alpha":
		if strings.IndexFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0 {
			return "alpha"
		}
	case "alphanum":
		if strings.IndexFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) >= 0 {
			return "alphanum"
		}
	case "uuid":
		if !uuidRe.MatchString(s) {
			return "uuid"
		}
	case "date":
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return "date"
		}
	case "confirmed":
		c := parent.FieldByName(field + "Confirmation")
		if !c.IsValid() || fmt.Sprint(c.Interface()) != s {
			return "confirmed"
		}
	}
	return ""
}

func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.String:
		return strings.TrimSpace(v.String()) == ""
	case reflect.Slice, reflect.Map:
		return v.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return v.IsNil()
	}
	return v.IsZero() && v.Kind() != reflect.Bool && !v.CanInt() && !v.CanFloat() && !v.CanUint()
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
