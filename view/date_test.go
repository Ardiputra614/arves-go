package view

import (
	"testing"
	"time"
)

func TestDate(t *testing.T) {
	d := time.Date(2026, 8, 5, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		lang string
		long bool
		want string
	}{{"id", true, "5 Agustus 2026"}, {"id", false, "5 Agu 2026"}, {"en", true, "5 August 2026"}, {"en", false, "5 Aug 2026"}} {
		if got := Date(d, c.lang, c.long); got != c.want {
			t.Error(got, "want", c.want)
		}
	}
}
