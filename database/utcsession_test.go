package database

import "testing"

func TestUTCSession(t *testing.T) {
	for _, c := range [][3]string{
		{"postgres", "postgres://u:p@h/db", "postgres://u:p@h/db?timezone=UTC"},
		{"postgres", "postgres://u:p@h/db?sslmode=disable", "postgres://u:p@h/db?sslmode=disable&timezone=UTC"},
		{"postgres", "host=h dbname=db", "host=h dbname=db timezone=UTC"},
		{"postgres", "host=h TimeZone=Asia/Jakarta", "host=h TimeZone=Asia/Jakarta"},
		{"mysql", "u:p@tcp(h)/db?parseTime=true", "u:p@tcp(h)/db?parseTime=true&time_zone=%27%2B00%3A00%27"},
		{"mariadb", "u:p@tcp(h)/db?time_zone=%27%2B07%3A00%27", "u:p@tcp(h)/db?time_zone=%27%2B07%3A00%27"},
		{"sqlite", "file.db", "file.db"},
	} {
		if got := utcSession(c[0], c[1]); got != c[2] {
			t.Errorf("%s: %s", c[1], got)
		}
	}
}
