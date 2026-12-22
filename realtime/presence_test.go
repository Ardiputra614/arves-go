package realtime

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
	"github.com/Ardiputra614/arves-go/tenant"
	"github.com/Ardiputra614/arves-go/web"
)

func ctxFor(user string) *web.Context {
	r := httptest.NewRequest("GET", "/?u="+user, nil)
	return web.NewContext(nil, httptest.NewRecorder(), r)
}

func presenceHub(ctx context.Context, t *testing.T, addr, prefix string, ttl time.Duration) *Hub {
	h := NewHub()
	h.PresenceTTL = ttl
	h.Identify = func(c *web.Context) (string, any) { return c.Query("u"), map[string]string{"name": c.Query("u")} }
	h.UseRedis(ctx, redis.New(redis.Options{Addr: addr}), prefix)
	return h
}

func ids(ms []Member) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return strings.Join(out, ",")
}

// next waits for the next presence event on ch, skipping nothing.
func next(t *testing.T, ch <-chan Event) string {
	t.Helper()
	select {
	case ev := <-ch:
		return ev.Name + " " + ev.Data
	case <-time.After(3 * time.Second):
		return "none"
	}
}

func quiet(t *testing.T, ch <-chan Event) {
	t.Helper()
	select {
	case ev := <-ch:
		t.Fatalf("unexpected event %s %s", ev.Name, ev.Data)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestPresenceAcrossServers(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	prefix := "ptest" + time.Now().Format("150405.000000")
	one := presenceHub(ctx, t, addr, prefix, time.Minute)
	two := presenceHub(ctx, t, addr, prefix, time.Minute)
	const ch = "presence-room"
	events, stop := two.Subscribe(ch)
	defer stop()
	time.Sleep(200 * time.Millisecond) // let the Redis listeners connect

	_, leaveAni1, _ := one.join(ctxFor("ani"), ch)
	if got := next(t, events); !strings.HasPrefix(got, `presence:join {"id":"ani"`) {
		t.Fatalf("join across servers: %s", got)
	}
	here, leaveBudi, _ := two.join(ctxFor("budi"), ch)
	if ids(here) != "ani,budi" {
		t.Fatalf("server two sees %q, want both members", ids(here))
	}
	next(t, events) // budi's join
	if got := ids(one.Members(ch)); got != "ani,budi" {
		t.Fatalf("server one sees %q", got)
	}

	// ani opens a second tab on the other server: no second join.
	_, leaveAni2, _ := two.join(ctxFor("ani"), ch)
	quiet(t, events)
	if got := ids(one.Members(ch)); got != "ani,budi" {
		t.Fatalf("a user on two servers must be one member: %q", got)
	}
	// Closing the first tab is not a leave while the other is open.
	leaveAni1()
	quiet(t, events)
	if got := ids(two.Members(ch)); got != "ani,budi" {
		t.Fatalf("after one of two tabs closed: %q", got)
	}
	leaveAni2()
	if got := next(t, events); got != `presence:leave {"id":"ani"}` {
		t.Fatalf("last tab closed: %s", got)
	}
	leaveBudi()
	if got := ids(one.Members(ch)); got != "" {
		t.Fatalf("everyone left, still %q", got)
	}
}

// A server that dies without saying goodbye: its users drop out of the list
// and the surviving server announces the leave.
func TestPresenceDeadServerExpires(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	prefix := "pdead" + time.Now().Format("150405.000000")
	ttl := 300 * time.Millisecond
	alive := presenceHub(ctx, t, addr, prefix, ttl)
	deadCtx, kill := context.WithCancel(ctx)
	dead := presenceHub(deadCtx, t, addr, prefix, ttl)
	const ch = "presence-room"
	events, stop := alive.Subscribe(ch)
	defer stop()
	time.Sleep(200 * time.Millisecond)
	alive.join(ctxFor("budi"), ch)
	next(t, events)
	dead.join(ctxFor("ani"), ch)
	next(t, events)
	kill() // the server stops its heartbeat and never calls leave
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Name == "presence:leave" && ev.Data == `{"id":"ani"}` {
				if got := ids(alive.Members(ch)); got != "budi" {
					t.Fatalf("after the dead server expired: %q", got)
				}
				return
			}
		case <-deadline:
			t.Fatalf("the dead server's user never left; members %q", ids(alive.Members(ch)))
		}
	}
}

func TestTenantChannels(t *testing.T) {
	allow := Channels{
		"tenant.{tenant}.orders":        InTenant(Public),
		"presence-tenant.{tenant}.room": InTenant(Public),
	}.Allow
	c := func(id string) *web.Context {
		r := httptest.NewRequest("GET", "/", nil)
		if id != "" {
			r = r.WithContext(tenant.With(r.Context(), id))
		}
		return web.NewContext(nil, httptest.NewRecorder(), r)
	}
	cases := []struct {
		tenant, channel string
		want            bool
	}{
		{"acme", "tenant.acme.orders", true},
		{"acme", "tenant.beta.orders", false},
		{"acme", "presence-tenant.beta.room", false},
		{"acme", "presence-tenant.acme.room", true},
		{"", "tenant.acme.orders", false},
	}
	for _, k := range cases {
		if got := allow(c(k.tenant), k.channel); got != k.want {
			t.Errorf("tenant %q channel %q: %v", k.tenant, k.channel, got)
		}
	}
	ctx := tenant.With(context.Background(), "acme")
	if TenantChannel(ctx, "orders") != "tenant.acme.orders" || TenantChannel(ctx, "presence-room") != "presence-tenant.acme.room" ||
		TenantChannel(context.Background(), "orders") != "" {
		t.Fatal("TenantChannel names")
	}
}
