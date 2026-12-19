// Package lang translates text in your app from JSON files:
//
//	lang/en.json  {"welcome": "Welcome, %s"}
//	lang/id.json  {"welcome": "Selamat datang, %s"}
//
// In views: {{t "welcome" .Name}}. The language comes from APP_LANG.
package lang

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"sync"
)

var (
	mu    sync.RWMutex
	texts = map[string]map[string]string{}
)

// Load reads every *.json file in fsys; the file name is the language.
func Load(fsys fs.FS) error {
	files, err := fs.Glob(fsys, "*.json")
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	for _, f := range files {
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return err
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			return fmt.Errorf("lang: %s: %w", f, err)
		}
		texts[strings.TrimSuffix(f, ".json")] = m
	}
	return nil
}

// T returns the text for key in language l, filled with args. When the key
// is missing it falls back to English, then to the key itself, so a missing
// translation is visible but never breaks the page.
func T(l, key string, args ...any) string {
	mu.RLock()
	s, ok := texts[l][key]
	if !ok {
		s, ok = texts["en"][key]
	}
	mu.RUnlock()
	if !ok {
		s = key
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}
