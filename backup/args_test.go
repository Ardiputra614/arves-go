package backup

import (
	"slices"
	"strings"
	"testing"
)

// Database passwords never reach the command line, where any user of the
// server can read them with ps.
func TestPasswordsStayOffTheCommandLine(t *testing.T) {
	cases := []struct{ dsn, wantDB, wantEnv string }{
		{"postgres://app:s3cr3t@db.local:5432/toko?sslmode=require", "--dbname=postgres://app@db.local:5432/toko?sslmode=require", "PGPASSWORD=s3cr3t"},
		{"host=db.local user=app password=s3cr3t dbname=toko", "--dbname=host=db.local user=app dbname=toko", "PGPASSWORD=s3cr3t"},
		{"postgres://app@db.local/toko", "--dbname=postgres://app@db.local/toko", ""},
	}
	for _, c := range cases {
		args := pgArgs(c.dsn)
		line := strings.Join(cleanArgs(args), " ")
		if strings.Contains(line, "s3cr3t") {
			t.Errorf("password on the command line: %s", line)
		}
		if !slices.Contains(cleanArgs(args), c.wantDB) {
			t.Errorf("%s: got %v", c.dsn, cleanArgs(args))
		}
		env := extraEnv(args)
		if (c.wantEnv == "") != (len(env) == 0) || (c.wantEnv != "" && env[0] != c.wantEnv) {
			t.Errorf("%s: env %v", c.dsn, env)
		}
	}
	my, err := mysqlArgs("app:s3cr3t@tcp(db.local:3306)/toko?parseTime=true")
	if err != nil || strings.Contains(strings.Join(cleanArgs(my), " "), "s3cr3t") || extraEnv(my)[0] != "MYSQL_PWD=s3cr3t" {
		t.Errorf("mysql: %v %v", my, err)
	}
}
