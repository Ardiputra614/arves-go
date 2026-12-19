package web

import "testing"

func TestIsLocalPath(t *testing.T) {
	for p, want := range map[string]bool{
		"/": true, "/orders/12?tab=a": true, "/a//b": true,
		"": false, "orders": false, "//evil.test": false, "/\\evil.test": false,
		"https://evil.test": false, "/\\/evil.test": false,
	} {
		if got := IsLocalPath(p); got != want {
			t.Errorf("%q: got %v want %v", p, got, want)
		}
	}
}
