package database

import (
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/Ardiputra614/arves-go/errs"
)

// Hosting panels hand an app its database in DATABASE_URL, or in DB_HOST,
// DB_PORT, DB_DATABASE, DB_USERNAME and DB_PASSWORD. ConfigFromEnv uses them
// when DB_DSN is empty. An error here never repeats the URL: it holds the
// password, and even the parser's own message quotes it.

// urlSchemes are the DB_CONNECTION names a DATABASE_URL may start with.
var urlSchemes = map[string]string{
	"postgres": "postgres", "postgresql": "postgres", "pgsql": "postgres",
	"mysql": "mysql", "mariadb": "mariadb",
	"sqlite": "sqlite", "sqlite3": "sqlite",
	"sqlserver": "sqlserver", "mssql": "sqlserver",
}

// fromPanel fills Connection and DSN from what a hosting panel sets.
func (c *Config) fromPanel() {
	if strings.TrimSpace(c.DSN) != "" {
		return
	}
	raw := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	parts := os.Getenv("DB_DATABASE") != "" && c.partsDSN() != ""
	if raw == "" {
		if parts {
			c.DSN = c.partsDSN()
		}
		return
	}
	conn, dsn, ok := parseDatabaseURL(raw)
	switch {
	case ok && (c.Connection == "" || sameServer(c.Connection, conn)):
		if c.Connection == "" {
			c.Connection = conn
		}
		c.DSN = dsn
	case parts: // DB_CONNECTION chose the other database of the two
		c.DSN = c.partsDSN()
	case ok:
		c.err = errs.New("ARV-DB-022", conn, c.Connection).At(".env", 0)
	default:
		c.err = errs.New("ARV-DB-021").At(".env", 0)
		if c.Connection == "" {
			c.Connection = "DATABASE_URL" // not empty, so the app stops with err
		}
	}
}

// sameServer reports whether a DB_CONNECTION name and a URL mean the same
// kind of server; mysql and mariadb speak the same protocol.
func sameServer(connection, fromURL string) bool {
	kind := func(s string) string {
		if s = urlSchemes[strings.ToLower(s)]; s == "mariadb" {
			return "mysql"
		}
		return s
	}
	return kind(connection) == kind(fromURL)
}

// parseDatabaseURL turns a DATABASE_URL into a DB_CONNECTION name and the
// DSN its driver reads.
func parseDatabaseURL(raw string) (connection, dsn string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", false
	}
	connection = urlSchemes[u.Scheme]
	switch connection {
	case "postgres":
		if u.Scheme == "pgsql" { // Laravel's name, which drivers do not know
			raw = "postgres" + strings.TrimPrefix(raw, "pgsql")
		}
		return connection, raw, u.Host != "" || u.Query().Get("host") != ""
	case "mysql", "mariadb":
		if u.Host == "" || strings.Trim(u.Path, "/") == "" {
			return "", "", false
		}
		pass, _ := u.User.Password()
		return connection, mysqlDSN(u.User.Username(), pass, u.Host, strings.Trim(u.Path, "/"), u.Query()), true
	case "sqlite":
		// sqlite:data/app.db, sqlite://data/app.db or sqlite:///srv/app.db
		_, file, _ := strings.Cut(raw, ":")
		file = strings.TrimPrefix(file, "//")
		return connection, "file:" + file, file != "" && !strings.HasPrefix(file, "?")
	case "sqlserver":
		u.Scheme = "sqlserver"
		return connection, u.String(), u.Host != ""
	}
	return "", "", false
}

// partsDSN builds the DSN from DB_HOST and the settings next to it, or
// returns "" when Connection is not a server they describe.
func (c *Config) partsDSN() string {
	host, port := os.Getenv("DB_HOST"), os.Getenv("DB_PORT")
	if host == "" {
		host = "127.0.0.1"
	}
	name, user, pass := os.Getenv("DB_DATABASE"), os.Getenv("DB_USERNAME"), os.Getenv("DB_PASSWORD")
	switch urlSchemes[strings.ToLower(c.Connection)] {
	case "postgres":
		if port == "" {
			port = "5432"
		}
		u := url.URL{Scheme: "postgres", User: url.UserPassword(user, pass), Host: net.JoinHostPort(host, port), Path: "/" + name}
		return u.String()
	case "mysql", "mariadb":
		if port == "" {
			port = "3306"
		}
		return mysqlDSN(user, pass, net.JoinHostPort(host, port), name, url.Values{})
	}
	return ""
}

// mysqlDSN writes the form go-sql-driver/mysql reads. The password goes in
// as it is; times need parseTime.
func mysqlDSN(user, pass, host, name string, q url.Values) string {
	if !q.Has("parseTime") {
		q.Set("parseTime", "true")
	}
	return user + ":" + pass + "@tcp(" + host + ")/" + url.PathEscape(name) + "?" + q.Encode()
}
