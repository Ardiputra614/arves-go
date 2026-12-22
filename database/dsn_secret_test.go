package database_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/database"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Connection errors must not carry the password from DB_DSN, whether they
// are shown, logged, or unwrapped by the app.
func TestConnectErrorsHideThePassword(t *testing.T) {
	for kind, dsn := range map[string]string{
		"postgres": "postgres://app:SuperRahasia99@127.0.0.1:1/x?connect_timeout=1",
		"mysql":    "app:SuperRahasia99@tcp(127.0.0.1:1)/x?timeout=1s",
		"mariadb":  "app:SuperRahasia99@tcp(127.0.0.1:1/x",
	} {
		_, err := database.Open("x", database.Config{Connection: kind, DSN: dsn})
		if err == nil {
			t.Fatalf("%s: connected to nothing?", kind)
		}
		for e := err; e != nil; e = errors.Unwrap(e) {
			if strings.Contains(e.Error(), "SuperRahasia99") || strings.Contains(fmt.Sprintf("%+v", e), "SuperRahasia99") {
				t.Errorf("%s: an error in the chain shows the password: %v", kind, e)
			}
		}
	}
}
