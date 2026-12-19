package realtime

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
	"github.com/Ardiputra614/arves-go/web"
)

func TestChannelsAllow(t *testing.T) {
	cs := Channels{
		"orders":             Public,
		"private-user.{id}":  func(c *web.Context, p map[string]string) bool { return p["id"] == "7" },
		"presence-room.{id}": func(*web.Context, map[string]string) bool { return true },
	}
	cases := map[string]bool{
		"orders": true, "private-user.7": true, "private-user.8": false, "private-user.": false,
		"private-user.7.x": false, "presence-room.1": true, "other": false,
	}
	for ch, want := range cases {
		if got := cs.Allow(nil, ch); got != want {
			t.Errorf("%s: got %v want %v", ch, got, want)
		}
	}
	if permitted(nil, "private-x", nil) || permitted(nil, "presence-x", nil) || !permitted(nil, "public", nil) {
		t.Fatal("private and presence channels need an allow function")
	}
}

func TestPresence(t *testing.T) {
	h := NewHub()
	h.Identify = func(c *web.Context) (string, any) {
		u := c.Query("u")
		return u, map[string]string{"name": strings.ToUpper(u)}
	}
	k := &web.Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv := httptest.NewServer(k.Serve(h.WebSocket(Channels{"presence-room": Public}.Allow, WSOptions{})))
	t.Cleanup(srv.Close)

	a, abr, st := dial(t, srv, "presence-room&u=ani", "")
	if !strings.HasPrefix(st, "101") {
		t.Fatal(st)
	}
	if _, msg := readFrame(t, abr); msg != `{"data":[{"id":"ani","info":{"name":"ANI"}}],"event":"presence:here"}` {
		t.Fatal(msg)
	}
	b, bbr, _ := dial(t, srv, "presence-room&u=budi", "")
	if _, msg := readFrame(t, bbr); !strings.Contains(msg, `"ani"`) || !strings.Contains(msg, `"budi"`) {
		t.Fatal("here list:", msg)
	}
	a.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, msg := readFrame(t, abr); msg != `{"event":"presence:join","data":{"id":"budi","info":{"name":"BUDI"}}}` {
		t.Fatal(msg)
	}
	if got := len(h.Members("presence-room")); got != 2 {
		t.Fatalf("members %d", got)
	}
	b.Close()
	if _, msg := readFrame(t, abr); msg != `{"event":"presence:leave","data":{"id":"budi"}}` {
		t.Fatal(msg)
	}
	if _, _, st := dial(t, srv, "presence-room", ""); !strings.HasPrefix(st, "403") {
		t.Fatal("no identity must be refused:", st)
	}
}

func TestRedisBroker(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	one, two := NewHub(), NewHub()
	prefix := "test" + time.Now().Format("150405.000")
	one.UseRedis(ctx, redis.New(redis.Options{Addr: addr}), prefix)
	two.UseRedis(ctx, redis.New(redis.Options{Addr: addr}), prefix)
	events, stop := two.Subscribe("orders")
	defer stop()
	deadline := time.After(3 * time.Second)
	for {
		one.Publish("orders", "created", map[string]int{"id": 1})
		select {
		case ev := <-events:
			if ev.Name != "created" || ev.Data != `{"id":1}` {
				t.Fatal(ev)
			}
			return
		case <-time.After(100 * time.Millisecond): // the listener may still be connecting
		case <-deadline:
			t.Fatal("event did not cross Redis")
		}
	}
}
