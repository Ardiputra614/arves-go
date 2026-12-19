package schedule

import (
	"context"
	"testing"
	"time"
)

func TestNextAndList(t *testing.T) {
	s := New(time.UTC, nil)
	s.Call("backup", func(context.Context) error { return nil }).DailyAt("02:30")
	s.Call("stok", func(context.Context) error { return nil }).Hourly()
	from := time.Date(2026, 12, 19, 10, 15, 0, 0, time.UTC)
	tasks := s.Tasks()
	if len(tasks) != 2 || tasks[0].Expr() != "30 2 * * *" {
		t.Fatalf("tasks: %d %q", len(tasks), tasks[0].Expr())
	}
	if n := tasks[0].Next(from); !n.Equal(time.Date(2026, 12, 20, 2, 30, 0, 0, time.UTC)) {
		t.Fatalf("next backup: %v", n)
	}
	if n := tasks[1].Next(from); !n.Equal(time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC)) {
		t.Fatalf("next hourly: %v", n)
	}
}
