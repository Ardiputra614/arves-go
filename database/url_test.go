package database_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
)

// panelEnv clears every database setting, then sets the given ones.
func panelEnv(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range []string{"DB_CONNECTION", "DB_DSN", "DB_READ_DSN", "DB_DRIVER", "DB_MAX_OPEN", "DATABASE_URL",
		"DB_HOST", "DB_PORT", "DB_DATABASE", "DB_USERNAME", "DB_PASSWORD"} {
		t.Setenv(k, env[k])
	}
}

func TestDatabaseURLFromHostingPanel(t *testing.T) {
	const arvedeploy = "postgres://arv_x1:s3cret@127.0.0.1:5432/arv_x1?sslmode=disable"
	for name, c := range map[string]struct {
		env       map[string]string
		conn, dsn string
	}{
		"postgres":                {map[string]string{"DATABASE_URL": arvedeploy}, "postgres", arvedeploy},
		"postgresql scheme":       {map[string]string{"DATABASE_URL": "postgresql://a:b@h/x"}, "postgres", "postgresql://a:b@h/x"},
		"pgsql scheme":            {map[string]string{"DATABASE_URL": "pgsql://a:b@h/x"}, "postgres", "postgres://a:b@h/x"},
		"same connection":         {map[string]string{"DATABASE_URL": arvedeploy, "DB_CONNECTION": "pgsql"}, "pgsql", arvedeploy},
		"DB_DSN wins":             {map[string]string{"DATABASE_URL": arvedeploy, "DB_CONNECTION": "sqlite", "DB_DSN": "file:x.db"}, "sqlite", "file:x.db"},
		"mysql":                   {map[string]string{"DATABASE_URL": "mysql://u:p%40ss%2Fw@h:3307/toko"}, "mysql", "u:p@ss/w@tcp(h:3307)/toko?parseTime=true"},
		"mysql for mariadb":       {map[string]string{"DATABASE_URL": "mysql://u:p@h/toko", "DB_CONNECTION": "mariadb"}, "mariadb", "u:p@tcp(h)/toko?parseTime=true"},
		"sqlite":                  {map[string]string{"DATABASE_URL": "sqlite:///srv/app.db"}, "sqlite", "file:/srv/app.db"},
		"sqlite relative":         {map[string]string{"DATABASE_URL": "sqlite:data/app.db"}, "sqlite", "file:data/app.db"},
		"sqlserver":               {map[string]string{"DATABASE_URL": "mssql://sa:p@h:1433?database=x"}, "sqlserver", "sqlserver://sa:p@h:1433?database=x"},
		"parts":                   {map[string]string{"DB_CONNECTION": "mysql", "DB_HOST": "127.0.0.1", "DB_PORT": "3306", "DB_DATABASE": "arv_x1", "DB_USERNAME": "arv_x1", "DB_PASSWORD": "p@:/w"}, "mysql", "arv_x1:p@:/w@tcp(127.0.0.1:3306)/arv_x1?parseTime=true"},
		"parts for postgres":      {map[string]string{"DB_CONNECTION": "postgres", "DB_DATABASE": "x", "DB_USERNAME": "u", "DB_PASSWORD": "p@:/w"}, "postgres", "postgres://u:p%40%3A%2Fw@127.0.0.1:5432/x"},
		"parts of the chosen one": {map[string]string{"DATABASE_URL": arvedeploy, "DB_CONNECTION": "mysql", "DB_DATABASE": "x", "DB_USERNAME": "u", "DB_PASSWORD": "p"}, "mysql", "u:p@tcp(127.0.0.1:3306)/x?parseTime=true"},
		"nothing set":             {nil, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			panelEnv(t, c.env)
			got := database.ConfigFromEnv("")
			if got.Connection != c.conn || got.DSN != c.dsn {
				t.Fatalf("got %q %q", got.Connection, got.DSN)
			}
			if other := database.ConfigFromEnv("REPORTS"); other.Connection != "" || other.DSN != "" {
				t.Fatalf("a named connection must not use DATABASE_URL: %+v", other)
			}
		})
	}
}

// The drivers read the made-up DSN back with the same user and password.
func TestPanelPasswordsReachTheDriver(t *testing.T) {
	const pass = `a@b:c/d#e%f?g&h=i j`
	for conn := range map[string]bool{"mysql": true, "postgres": true} {
		panelEnv(t, map[string]string{"DB_CONNECTION": conn, "DB_HOST": "db.test", "DB_DATABASE": "toko", "DB_USERNAME": "budi", "DB_PASSWORD": pass})
		dsn := database.ConfigFromEnv("").DSN
		var user, got, name string
		if conn == "mysql" {
			c, err := mysql.ParseDSN(dsn)
			if err != nil {
				t.Fatal("mysql: the driver cannot read the DSN")
			}
			user, got, name = c.User, c.Passwd, c.DBName
		} else {
			c, err := pgx.ParseConfig(dsn)
			if err != nil {
				t.Fatal("postgres: the driver cannot read the DSN")
			}
			user, got, name = c.User, c.Password, c.Database
		}
		if user != "budi" || got != pass || name != "toko" {
			t.Errorf("%s: user %q, database %q, password kept: %v", conn, user, name, got == pass)
		}
	}
}

// A bad DATABASE_URL stops the app with a clear error that never shows it.
func TestDatabaseURLErrorsHideThePassword(t *testing.T) {
	const secret = "SuperRahasia99"
	for name, c := range map[string]struct{ url, conn, code string }{
		"other database":     {"postgres://app:" + secret + "@h/x", "mysql", "ARV-DB-022"},
		"sqlite chosen":      {"postgres://app:" + secret + "@h/x", "sqlite", "ARV-DB-022"},
		"unknown connection": {"postgres://app:" + secret + "@h/x", "oracle", "ARV-DB-022"},
		"unknown scheme":     {"mongodb://app:" + secret + "@h/x", "", "ARV-DB-021"},
		"no scheme":          {secret + ":x@h/x", "", "ARV-DB-021"},
		"bad escape":         {"postgres://app:%zz" + secret + "@h/x", "", "ARV-DB-021"},
		"bad port":           {"postgres://app:" + secret + "@h:" + secret + "/x", "postgres", "ARV-DB-021"},
		"no host":            {"mysql:///" + secret, "", "ARV-DB-021"},
		"pgx refuses it":     {"postgres://app:" + secret + "@127.0.0.1:1/x?sslmode=" + "salah", "", "ARV-DB-003"},
		"server is down":     {"postgres://app:" + secret + "@127.0.0.1:1/x?connect_timeout=1", "", "ARV-DB-003"},
		"mysql is down":      {"mysql://app:" + secret + "@127.0.0.1:1/x?timeout=1s", "", "ARV-DB-003"},
	} {
		t.Run(name, func(t *testing.T) {
			panelEnv(t, map[string]string{"DATABASE_URL": c.url, "DB_CONNECTION": c.conn})
			cfg := database.ConfigFromEnv("")
			if cfg.Connection == "" {
				t.Fatal("the app would start without a database")
			}
			_, err := database.Open("default", cfg)
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != c.code {
				t.Fatalf("want %s", c.code)
			}
			for x := err; x != nil; x = errors.Unwrap(x) {
				if strings.Contains(x.Error(), secret) || strings.Contains(fmt.Sprintf("%+v", x), secret) || strings.Contains(e.Format("id"), secret) {
					t.Fatal("an error in the chain shows the password")
				}
			}
		})
	}
}
