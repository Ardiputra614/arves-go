package realtime

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/database"
)

type note struct {
	database.Model
	Body string `db:"body"`
}

func (note) TableName() string { return "notes" }

func TestBroadcastChanges(t *testing.T) {
	raw, err := sql.Open("sqlite", "file:bc?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.Exec(`CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT, created_at DATETIME, updated_at DATETIME)`)
	raw.Exec(`CREATE TABLE other (id INTEGER PRIMARY KEY)`)
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("test", raw, d)
	h := NewHub()
	h.BroadcastChanges(db, "notes")
	events, stop := h.Subscribe("notes")
	defer stop()
	n := note{Body: "halo"}
	if err := database.For[note](db).Create(context.Background(), &n); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.Name != "created" || ev.Data != `{"table":"notes","action":"created","ids":[1],"count":1}` {
			t.Fatalf("event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
}
