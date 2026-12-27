package backup

import (
	"slices"
	"strings"
	"testing"
)

func TestPostgresPasswordNeverOnTheCommandLine(t *testing.T) {
	for _, dsn := range []string{
		"postgres://app:rahasia@db/toko",
		"postgres://app@db/toko?password=rahasia&sslmode=disable",
		"postgresql:///toko?user=app&password=rahasia",
		"host=db user=app password=rahasia dbname=toko",
		"host=db password = 'rahasia sekali \\' panjang' dbname=toko",
	} {
		args := pgArgs(dsn)
		shown := strings.Join(cleanArgs(args), " ")
		for _, secret := range []string{"rahasia", "sekali", "panjang"} {
			if strings.Contains(shown, secret) {
				t.Errorf("%q leaks %q: %s", dsn, secret, shown)
			}
		}
		if !strings.Contains(shown, "toko") || !slices.ContainsFunc(extraEnv(args), func(e string) bool { return strings.HasPrefix(e, "PGPASSWORD=rahasia") }) {
			t.Errorf("%q: %v", dsn, args)
		}
	}
	if got := pgArgs("host=db password='a b\\'c' dbname=toko"); extraEnv(got)[0] != "PGPASSWORD=a b'c" {
		t.Errorf("quoted password: %v", extraEnv(got))
	}
}
