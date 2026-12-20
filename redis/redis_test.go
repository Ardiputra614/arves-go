package redis

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"
)

// Needs a Redis server; set REDIS_ADDR (CI does) or run one on 127.0.0.1:6379.
func client(t *testing.T) *Client {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	return New(Options{Addr: addr})
}

func TestGetSetDel(t *testing.T) {
	c := client(t)
	ctx := context.Background()
	if err := c.Set(ctx, "arves:t", []byte("halo\r\nbaris"), time.Minute); err != nil {
		t.Fatal(err)
	}
	v, err := c.Get(ctx, "arves:t")
	if err != nil || string(v) != "halo\r\nbaris" {
		t.Fatalf("got %q %v", v, err)
	}
	_ = c.Del(ctx, "arves:t")
	if _, err := c.Get(ctx, "arves:t"); !errors.Is(err, ErrNil) {
		t.Fatalf("want ErrNil, got %v", err)
	}
	if _, err := c.Do(ctx, "NOPE"); err == nil {
		t.Fatal("unknown command must fail")
	}
	if _, err := c.Do(ctx, "PING"); err != nil { // the connection still works after an error reply
		t.Fatal(err)
	}
}

func TestPubSub(t *testing.T) {
	c := client(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan string, 1)
	go func() { _ = c.Subscribe(ctx, "arves:ps:*", func(ch, msg string) { got <- ch + "=" + msg }) }()
	deadline := time.After(3 * time.Second)
	for {
		_ = c.Publish(ctx, "arves:ps:a", "satu")
		select {
		case s := <-got:
			if s != "arves:ps:a=satu" {
				t.Fatal(s)
			}
			return
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			t.Fatal("no message")
		}
	}
}

// Redis closed the pooled connection (idle timeout, restart): the next
// command still works.
func TestPooledConnectionClosedByServer(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	ctx := context.Background()
	c := New(Options{Addr: addr})
	defer c.Close()
	if err := c.Set(ctx, "arves:stale", []byte("ok"), time.Minute); err != nil {
		t.Fatal(err)
	}
	id, err := c.Do(ctx, "CLIENT", "ID") // the pooled connection's id
	if err != nil {
		t.Fatal(err)
	}
	admin := New(Options{Addr: addr})
	defer admin.Close()
	if _, err := admin.Do(ctx, "CLIENT", "KILL", "ID", strconv.FormatInt(id.(int64), 10)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	got, err := c.Get(ctx, "arves:stale")
	if err != nil || string(got) != "ok" {
		t.Fatalf("after the server closed the pooled connection: %q %v", got, err)
	}
}
