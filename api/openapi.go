package api

import (
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/router"
)

// Info heads the OpenAPI document.
type Info struct {
	Title   string
	Version string
	Prefix  string // only routes under this path; default "/api"
	Bearer  bool   // routes need "Authorization: Bearer <token>"
}

var pathParam = regexp.MustCompile(`\{([^}:]+)(:[^}]*)?\}`)

// OpenAPI builds an OpenAPI 3.1 document from the routes. Every route under
// the prefix appears with its method, path and parameters. Request bodies and
// answers appear when a route has .Accepts and .Returns; validate tags become
// rules (required, min, max, email, in and more).
func OpenAPI(r *router.Router, info Info) ([]byte, error) {
	if info.Prefix == "" {
		info.Prefix = "/api"
	}
	if info.Version == "" {
		info.Version = "1.0.0"
	}
	paths := map[string]map[string]any{}
	for _, rt := range r.Routes() {
		if !strings.HasPrefix(rt.Pattern, info.Prefix) || rt.Method == "HEAD" {
			continue
		}
		p := pathParam.ReplaceAllString(strings.TrimSuffix(rt.Pattern, "/*"), "{$1}")
		op := map[string]any{"responses": map[string]any{}}
		if rt.Name != "" {
			op["operationId"] = rt.Name
		}
		if rt.Summary != "" {
			op["summary"] = rt.Summary
		}
		var params []any
		for _, m := range pathParam.FindAllStringSubmatch(rt.Pattern, -1) {
			params = append(params, map[string]any{"name": m[1], "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
		}
		if len(params) > 0 {
			op["parameters"] = params
		}
		if rt.Input != nil {
			op["requestBody"] = map[string]any{"required": true, "content": map[string]any{
				"application/json": map[string]any{"schema": Schema(rt.Input)},
			}}
		}
		res := op["responses"].(map[string]any)
		codes := make([]int, 0, len(rt.Outputs))
		for c := range rt.Outputs {
			codes = append(codes, c)
		}
		sort.Ints(codes)
		for _, c := range codes {
			res[strconv.Itoa(c)] = map[string]any{"description": http.StatusText(c), "content": map[string]any{
				"application/json": map[string]any{"schema": Schema(rt.Outputs[c])},
			}}
		}
		if len(res) == 0 {
			res["200"] = map[string]any{"description": "OK"}
		}
		if rt.Input != nil {
			res["422"] = map[string]any{"description": "The input broke a rule", "content": problem}
		}
		res["default"] = map[string]any{"description": "Error", "content": problem}
		if paths[p] == nil {
			paths[p] = map[string]any{}
		}
		paths[p][strings.ToLower(rt.Method)] = op
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]any{"title": info.Title, "version": info.Version},
		"paths":   paths,
		"components": map[string]any{"schemas": map[string]any{"Problem": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"type": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"},
				"status": map[string]any{"type": "integer"}, "detail": map[string]any{"type": "string"},
				"code": map[string]any{"type": "string"}, "request_id": map[string]any{"type": "string"},
				"errors": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}},
			},
		}}},
	}
	if info.Bearer {
		doc["components"].(map[string]any)["securitySchemes"] = map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer"}}
		doc["security"] = []any{map[string]any{"bearer": []any{}}}
	}
	return json.MarshalIndent(doc, "", "  ")
}

var problem = map[string]any{"application/problem+json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Problem"}}}

// Handler serves the document, for example at /api/openapi.json.
func Handler(r *router.Router, info Info) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		b, err := OpenAPI(r, info)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}
}

var timeType = reflect.TypeOf(time.Time{})

// Schema describes a Go value as a JSON Schema, reading json and validate tags.
func Schema(v any) map[string]any {
	return schemaOf(reflect.TypeOf(v), map[reflect.Type]bool{})
}

func schemaOf(t reflect.Type, seen map[reflect.Type]bool) map[string]any {
	nullable := false
	for t.Kind() == reflect.Pointer {
		t, nullable = t.Elem(), true
	}
	var s map[string]any
	switch {
	case t == timeType:
		s = map[string]any{"type": "string", "format": "date-time"}
	case t.Kind() == reflect.String:
		s = map[string]any{"type": "string"}
	case t.Kind() == reflect.Bool:
		s = map[string]any{"type": "boolean"}
	case t.Kind() >= reflect.Int && t.Kind() <= reflect.Uint64:
		s = map[string]any{"type": "integer"}
	case t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64:
		s = map[string]any{"type": "number"}
	case t.Kind() == reflect.Slice || t.Kind() == reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			s = map[string]any{"type": "string", "contentEncoding": "base64"}
		} else {
			s = map[string]any{"type": "array", "items": schemaOf(t.Elem(), seen)}
		}
	case t.Kind() == reflect.Map:
		s = map[string]any{"type": "object", "additionalProperties": schemaOf(t.Elem(), seen)}
	case t.Kind() == reflect.Struct:
		if seen[t] {
			return map[string]any{"type": "object"} // a type that contains itself
		}
		seen[t] = true
		props, required := map[string]any{}, []string{}
		addFields(t, props, &required, seen)
		delete(seen, t)
		s = map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			s["required"] = required
		}
	default:
		s = map[string]any{}
	}
	if nullable {
		if typ, ok := s["type"].(string); ok {
			s["type"] = []string{typ, "null"}
		}
	}
	return s
}

func addFields(t reflect.Type, props map[string]any, required *[]string, seen map[reflect.Type]bool) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, skip := fieldName(f)
		if skip {
			continue
		}
		if f.Anonymous && f.Tag.Get("json") == "" && f.Type.Kind() == reflect.Struct {
			addFields(f.Type, props, required, seen) // embedded, like database.Model
			continue
		}
		fs := schemaOf(f.Type, seen)
		for _, rule := range strings.Split(f.Tag.Get("validate"), ",") {
			k, arg, _ := strings.Cut(rule, "=")
			n, numErr := strconv.ParseFloat(arg, 64)
			isText := fs["type"] == "string"
			switch k {
			case "required":
				*required = append(*required, name)
			case "email":
				fs["format"] = "email"
			case "url":
				fs["format"] = "uri"
			case "uuid":
				fs["format"] = "uuid"
			case "date":
				fs["format"] = "date"
			case "in":
				enum := []any{}
				for _, e := range strings.Split(arg, "|") {
					enum = append(enum, e)
				}
				fs["enum"] = enum
			case "min", "max", "len":
				if numErr != nil {
					continue
				}
				switch {
				case isText && k == "len":
					fs["minLength"], fs["maxLength"] = n, n
				case isText:
					fs[k+"Length"] = n
				case fs["type"] == "array":
					fs[k+"Items"] = n
				default:
					fs[map[string]string{"min": "minimum", "max": "maximum", "len": "const"}[k]] = n
				}
			}
		}
		props[name] = fs
	}
}

func fieldName(f reflect.StructField) (string, bool) {
	for _, tag := range []string{"json", "form"} {
		if v := f.Tag.Get(tag); v != "" {
			n, _, _ := strings.Cut(v, ",")
			if n == "-" {
				return "", true
			}
			if n != "" {
				return n, false
			}
		}
	}
	return f.Name, false
}
