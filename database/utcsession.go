package database

import "strings"

// utcSession makes the database's own clock (CURRENT_TIMESTAMP, triggers, ON
// UPDATE) write UTC, the same as the times this package writes. Without it a
// server set to local time mixes two clocks in one column. A DSN that sets a
// time zone itself is left alone.
func utcSession(dialect, dsn string) string {
	lower := strings.ToLower(dsn)
	add := func(param string) string {
		if strings.Contains(dsn, "?") {
			if strings.HasSuffix(dsn, "?") || strings.HasSuffix(dsn, "&") {
				return dsn + param
			}
			return dsn + "&" + param
		}
		return dsn + "?" + param
	}
	switch dialect {
	case "postgres":
		if strings.Contains(lower, "timezone") {
			return dsn
		}
		if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
			return add("timezone=UTC")
		}
		return dsn + " timezone=UTC"
	case "mysql", "mariadb":
		if strings.Contains(lower, "time_zone") {
			return dsn
		}
		return add("time_zone=%27%2B00%3A00%27")
	}
	return dsn
}
