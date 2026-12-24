package view

import (
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// A new build of a public file must get a new link, or browsers show new HTML
// with the old CSS.
func TestAssetLinkChangesWithTheFile(t *testing.T) {
	views := fstest.MapFS{"home.html": {Data: []byte(`{{asset "app.css"}} {{asset "/missing.js"}}`)}}
	public := fstest.MapFS{"app.css": {Data: []byte("a{}")}}
	render := func(e *Engine) string {
		var b strings.Builder
		if err := e.Render(&b, "home", nil); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}

	old := render(New(views, Options{Assets: public}))
	if !regexp.MustCompile(`^/assets/app\.css\?v=[0-9a-f]{8} /assets/missing\.js$`).MatchString(old) {
		t.Fatalf("links = %q", old)
	}
	public["app.css"] = &fstest.MapFile{Data: []byte("b{}")}
	if got := render(New(views, Options{Assets: public})); got == old {
		t.Fatalf("link did not change: %q", got)
	}

	// While coding (Reload) the link follows the file without a restart.
	e := New(views, Options{Assets: public, Reload: true})
	before := render(e)
	public["app.css"] = &fstest.MapFile{Data: []byte("c{}")}
	if got := render(e); got == before {
		t.Fatalf("link did not change with Reload: %q", got)
	}

	if got := render(New(views, Options{})); got != "/assets/app.css /assets/missing.js" {
		t.Fatalf("without a public folder: %q", got)
	}
}
