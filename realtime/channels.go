package realtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
	"github.com/Ardiputra614/arves-go/tenant"
	"github.com/Ardiputra614/arves-go/web"
)

// Rule decides whether the user may listen. params holds the {names} from
// the channel pattern.
type Rule func(c *web.Context, params map[string]string) bool

// Public lets anyone listen.
func Public(*web.Context, map[string]string) bool { return true }

// Channels maps channel patterns to rules. A pattern is split on dots and a
// {name} part matches any one part:
//
//	allow := realtime.Channels{
//	    "orders":             realtime.Public,
//	    "private-user.{id}":  func(c *web.Context, p map[string]string) bool { return p["id"] == myID(c) },
//	    "presence-room.{id}": func(c *web.Context, p map[string]string) bool { return auth.LoggedIn(c) },
//	}.Allow
//	r.Get("/ws", hub.WebSocket(allow, realtime.WSOptions{}))
//
// A channel that matches no pattern is refused.
type Channels map[string]Rule

// Allow is the allow function for Handler and WebSocket.
func (cs Channels) Allow(c *web.Context, channel string) bool {
	parts := strings.Split(channel, ".")
	for pattern, rule := range cs {
		if params, ok := match(pattern, parts); ok {
			return rule != nil && rule(c, params)
		}
	}
	return false
}

func match(pattern string, parts []string) (map[string]string, bool) {
	pp := strings.Split(pattern, ".")
	if len(pp) != len(parts) {
		return nil, false
	}
	params := map[string]string{}
	for i, p := range pp {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			if parts[i] == "" {
				return nil, false
			}
			params[p[1:len(p)-1]] = parts[i]
		} else if p != parts[i] {
			return nil, false
		}
	}
	return params, true
}

func isPresence(channel string) bool { return strings.HasPrefix(channel, "presence-") }

// permitted refuses private-* and presence-* channels when nobody checks who
// listens, so forgetting the allow function never opens them to everyone.
func permitted(c *web.Context, channel string, allow func(*web.Context, string) bool) bool {
	if allow == nil {
		return !strings.HasPrefix(channel, "private-") && !isPresence(channel)
	}
	return allow(c, channel)
}

// tenantOf is the tenant a channel name belongs to ("tenant.acme.orders",
// "presence-tenant.acme.room"), if it names one.
func tenantOf(channel string) (string, bool) {
	name := strings.TrimPrefix(strings.TrimPrefix(channel, "presence-"), "private-")
	rest, ok := strings.CutPrefix(name, "tenant.")
	if !ok {
		return "", false
	}
	id, _, _ := strings.Cut(rest, ".")
	return id, true
}

// tenantAllowed keeps a tenant's channels to that tenant, whatever the allow
// function says. checked is false when there is no allow function: then a
// tenant channel is never open.
func (h *Hub) tenantAllowed(c *web.Context, channel string, checked bool) bool {
	id, ok := tenantOf(channel)
	if !ok {
		return true
	}
	if !checked {
		return false
	}
	if own, has := tenant.ID(c.Context()); has {
		return own == id
	}
	return h.CrossTenant != nil && h.CrossTenant(c)
}

// Member is someone on a presence channel.
type Member struct {
	ID   string `json:"id"`
	Info any    `json:"info,omitempty"`
}

type member struct {
	conns int
	info  any
}

// join adds the user to a presence channel. The first tab of a user
// announces presence:join; closing the last tab announces presence:leave.
// With UseRedis this holds across servers: a user with tabs on two servers
// joins once and leaves when the last tab anywhere closes.
func (h *Hub) join(c *web.Context, channel string) ([]Member, func(), bool) {
	if h.Identify == nil {
		return nil, nil, false
	}
	id, info := h.Identify(c)
	if id == "" {
		return nil, nil, false
	}
	h.mu.Lock()
	if h.presence[channel] == nil {
		h.presence[channel] = map[string]*member{}
	}
	m := h.presence[channel][id]
	first := m == nil
	if first {
		m = &member{info: info}
		h.presence[channel][id] = m
	}
	m.conns++
	shared := h.shared
	h.mu.Unlock()
	if first {
		announce := true
		if shared != nil {
			elsewhere, err := shared.join(channel, id, info)
			if err != nil {
				slog.Error("realtime: presence join in redis failed", "channel", channel, "err", err)
			}
			announce = err != nil || !elsewhere
		}
		if announce {
			h.Publish(channel, "presence:join", Member{ID: id, Info: info})
		}
	}
	leave := func() {
		h.mu.Lock()
		m.conns--
		last := m.conns == 0
		if last {
			delete(h.presence[channel], id)
			if len(h.presence[channel]) == 0 {
				delete(h.presence, channel)
			}
		}
		h.mu.Unlock()
		if !last {
			return
		}
		if shared != nil {
			elsewhere, err := shared.leave(channel, id)
			if err != nil {
				slog.Error("realtime: presence leave in redis failed", "channel", channel, "err", err)
			}
			if err == nil && elsewhere {
				return // still connected through another server
			}
		}
		h.Publish(channel, "presence:leave", Member{ID: id})
	}
	return h.Members(channel), leave, true
}

// Members lists who is on a presence channel, sorted by id. With UseRedis
// it is everyone on every server; otherwise (or while Redis fails) the
// people on this server.
func (h *Hub) Members(channel string) []Member {
	h.mu.RLock()
	shared := h.shared
	h.mu.RUnlock()
	if shared != nil {
		list, err := shared.members(channel)
		if err == nil {
			return list
		}
		slog.Error("realtime: presence list from redis failed, showing this server only", "channel", channel, "err", err)
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]Member, 0, len(h.presence[channel]))
	for id, m := range h.presence[channel] {
		out = append(out, Member{ID: id, Info: m.info})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// UseRedis sends every Publish through Redis so the hubs on all servers get
// it. prefix keeps apps on one Redis apart (default "arves"). It returns at
// once; the listener reconnects by itself until ctx ends.
//
// Presence lists are shared too: Members and presence:here show everyone
// on every server, a user with tabs on several servers is one member, and
// a server that dies drops its users within PresenceTTL (default one
// minute) through a heartbeat every PresenceTTL/3. Set PresenceTTL before
// calling UseRedis.
func (h *Hub) UseRedis(ctx context.Context, r *redis.Client, prefix string) {
	if prefix == "" {
		prefix = "arves"
	}
	h.mu.Lock()
	h.shared = newSharedPresence(r, prefix+":", h.PresenceTTL)
	shared := h.shared
	h.mu.Unlock()
	go h.heartbeat(ctx, shared)
	prefix += ":rt:"
	type wire struct {
		N string `json:"n"`
		D string `json:"d"`
	}
	h.mu.Lock()
	h.broker = func(ev Event) {
		b, _ := json.Marshal(wire{ev.Name, ev.Data})
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := r.Publish(pctx, prefix+ev.Channel, string(b)); err != nil {
			slog.Error("realtime: redis publish failed, sending on this server only", "err", err)
			h.deliver(ev)
		}
	}
	h.mu.Unlock()
	go func() {
		wait := time.Second
		for ctx.Err() == nil {
			err := r.Subscribe(ctx, prefix+"*", func(ch, msg string) {
				var w wire
				if json.Unmarshal([]byte(msg), &w) == nil {
					h.deliver(Event{Channel: strings.TrimPrefix(ch, prefix), Name: w.N, Data: w.D})
				}
			})
			if ctx.Err() != nil {
				return
			}
			slog.Error("realtime: redis listener stopped, retrying", "err", err, "in", wait)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if wait < 30*time.Second {
				wait *= 2
			}
		}
	}()
}

// InTenant limits a channel rule to the request's own tenant. Put the tenant
// in the channel name as {tenant}; a user of tenant acme can then listen to
// tenant.acme.orders but never to tenant.beta.orders, and presence lists
// never show members of another tenant. Requests without a tenant are
// refused.
//
//	allow := realtime.Channels{
//	    "tenant.{tenant}.orders":        realtime.InTenant(realtime.Public),
//	    "presence-tenant.{tenant}.room": realtime.InTenant(loggedIn),
//	}.Allow
//
// Publish with TenantChannel so the name matches:
//
//	hub.Publish(realtime.TenantChannel(ctx, "orders"), "created", order)
func InTenant(rule Rule) Rule {
	return func(c *web.Context, params map[string]string) bool {
		id, ok := tenant.ID(c.Context())
		if !ok || params["tenant"] != id || rule == nil {
			return false
		}
		return rule(c, params)
	}
}

// TenantChannel names a channel of the context's tenant:
// TenantChannel(ctx, "orders") is "tenant.acme.orders", and a presence or
// private prefix stays in front ("presence-room" becomes
// "presence-tenant.acme.room"). Without a tenant it returns "", which no
// rule allows.
func TenantChannel(ctx context.Context, name string) string {
	id, ok := tenant.ID(ctx)
	if !ok {
		return ""
	}
	for _, p := range []string{"presence-", "private-"} {
		if rest, found := strings.CutPrefix(name, p); found {
			return p + "tenant." + id + "." + rest
		}
	}
	return "tenant." + id + "." + name
}
