package web

import (
	"encoding/json"
	"errors"
	"math"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/validate"
)

// Bind fills v from a JSON body or a form, by the form:"..." (or json:"...")
// tag of each field. Unknown fields are ignored, so users cannot set fields
// you did not list (mass assignment).
func (c *Context) Bind(v any) error {
	ct, _, _ := mime.ParseMediaType(c.Request.Header.Get("Content-Type"))
	if ct == "application/json" {
		dec := json.NewDecoder(c.Request.Body)
		if err := dec.Decode(v); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				return errs.New("ARV-HTTP-413")
			}
			return Abort(http.StatusBadRequest, "the JSON body could not be read")
		}
		return nil
	}
	if ct == "multipart/form-data" {
		if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				return errs.New("ARV-HTTP-413")
			}
			return Abort(http.StatusBadRequest, "the form could not be read")
		}
	} else if err := c.Request.ParseForm(); err != nil {
		return Abort(http.StatusBadRequest, "the form could not be read")
	}
	return bindValues(c.Request.Form, v)
}

// Validate binds v and checks its validate:"..." rules. On failure it returns
// validate.Errors: browsers are sent back to the form with the errors and old
// input, and JSON clients get 422 with the errors.
func (c *Context) Validate(v any) error {
	if err := c.Bind(v); err != nil {
		return err
	}
	return validate.Struct(v, errs.Lang())
}

func bindValues(form url.Values, v any) error {
	rv := reflect.Indirect(reflect.ValueOf(v))
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("form"), ",")
		if name == "" {
			name, _, _ = strings.Cut(f.Tag.Get("json"), ",")
		}
		if name == "" || name == "-" {
			continue
		}
		vals, ok := form[name]
		if !ok || len(vals) == 0 {
			continue
		}
		if err := setField(rv.Field(i), vals); err != nil {
			e := validate.Errors{}
			e.Add(name, "has a wrong format")
			return e
		}
	}
	return nil
}

func setField(f reflect.Value, vals []string) error {
	s := strings.TrimSpace(vals[0])
	if f.Kind() == reflect.Pointer {
		if s == "" {
			return nil
		}
		p := reflect.New(f.Type().Elem())
		if err := setField(p.Elem(), vals); err != nil {
			return err
		}
		f.Set(p)
		return nil
	}
	switch f.Kind() {
	case reflect.String:
		f.SetString(s)
	case reflect.Bool:
		f.SetBool(s == "1" || s == "on" || strings.EqualFold(s, "true") || s == "yes")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if s == "" {
			return nil
		}
		n, err := strconv.ParseInt(strings.ReplaceAll(s, ".", ""), 10, 64)
		if err != nil {
			return err
		}
		if f.OverflowInt(n) {
			return strconv.ErrRange // "300" into an int8 would silently become 44
		}
		f.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if s == "" {
			return nil
		}
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return err
		}
		if f.OverflowUint(n) {
			return strconv.ErrRange
		}
		f.SetUint(n)
	case reflect.Float32, reflect.Float64:
		if s == "" {
			return nil
		}
		n, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
		if err != nil {
			return err
		}
		if math.IsNaN(n) || math.IsInf(n, 0) || f.OverflowFloat(n) {
			return strconv.ErrRange // NaN passes every min/max check after it
		}
		f.SetFloat(n)
	case reflect.Slice:
		if f.Type().Elem().Kind() == reflect.String {
			f.Set(reflect.ValueOf(append([]string{}, vals...)))
		}
	case reflect.Struct:
		if f.Type() == reflect.TypeOf(time.Time{}) && s != "" {
			for _, layout := range []string{"2006-01-02T15:04", "2006-01-02", time.RFC3339} {
				if t, err := time.Parse(layout, s); err == nil {
					f.Set(reflect.ValueOf(t))
					return nil
				}
			}
			return errors.New("bad time")
		}
	}
	return nil
}
