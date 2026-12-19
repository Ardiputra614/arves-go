package database_test

// Drivers for running the database tests against real servers in CI:
//
//	ARVES_TEST_DB=postgres ARVES_TEST_DSN=postgres://... go test ./database
//	ARVES_TEST_DB=mysql    ARVES_TEST_DSN=user:pass@tcp(127.0.0.1:3306)/arves?parseTime=true go test ./database
//	ARVES_TEST_DB=sqlserver ARVES_TEST_DSN=sqlserver://sa:pass@127.0.0.1:1433?database=master go test ./database
import (
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/microsoft/go-mssqldb"
)
