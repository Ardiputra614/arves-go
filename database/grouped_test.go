package database_test

import (
	"testing"

	"github.com/Ardiputra614/arves-go/database"
)

// A condition added after an OR must narrow all of it. Without Grouped, SQL
// reads "a OR b AND id = 1" as "a OR (b AND id = 1)".
func TestGroupedKeepsOrTogether(t *testing.T) {
	db, _, a, _, ia, _ := twoTenants(t)
	q := database.For[Invoice](db).Where("id", ia.ID).OrWhere("total", ">", -1).Grouped()
	if n, err := q.Where("id", -5).Count(a); err != nil || n != 0 {
		t.Errorf("found %d rows (%v), want none", n, err)
	}
	if n, err := q.Count(a); err != nil || n == 0 {
		t.Errorf("the group itself: %d %v", n, err)
	}
	all, _ := database.For[Invoice](db).Count(a)
	if n, err := database.For[Invoice](db).Grouped().Count(a); err != nil || n != all {
		t.Errorf("no conditions: %d of %d, %v", n, all, err)
	}
	if n, err := q.Where("id", -5).ForceDelete(a); err != nil || n != 0 {
		t.Errorf("deleted %d rows (%v), want none", n, err)
	}
}
