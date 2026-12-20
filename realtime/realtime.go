// Package realtime pushes updates to open pages with Server-Sent Events,
// which work through proxies and reconnect by themselves.
//
//	hub := realtime.NewHub()
//	r.Get("/realtime", hub.Handler(func(c *web.Context, ch string) bool { return auth.LoggedIn(c) }))
//	hub.Publish("orders", "created", order)          // JSON data
//	hub.Publish("orders", "row", "<tr>...</tr>")      // HTML for the htmx sse extension
//
// In the page:  new EventSource("/realtime?channel=orders")
// or with htmx: <div hx-ext="sse" sse-connect="/realtime?channel=orders" sse-swap="row"></div>
package realtime

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/web"
)

// Event is one message.
type Event struct {
	Channel string
	Name    string
	Data    string
}

// Hub fans events out to subscribers. It lives in one process; for several
// servers, call UseRedis so every server's hub gets every event.
type Hub struct {
	// Identify names the user on presence channels (presence-*). Return an
	// empty id to refuse. info is shown to the other members, so keep it to
	// public details like a name.
	Identify func(c *web.Context) (id string, info any)

	// PresenceTTL is how long a presence entry in Redis lives without a
	// heartbeat (default one minute). Only used with UseRedis.
	PresenceTTL time.Duration

	mu       sync.RWMutex
	subs     map[string]map[chan Event]struct{}
	broker   func(Event)
	presence map[string]map[string]*member
	shared   *sharedPresence // presence lists in Redis, set by UseRedis
}

// NewHub makes an empty hub.
func NewHub() *Hub {
	return &Hub{subs: map[string]map[chan Event]struct{}{}, presence: map[string]map[string]*member{}}
}

// Subscribe returns a channel of events and a function to stop.
func (h *Hub) Subscribe(channel string) (<-chan Event, func()) {
	ch := make(chan Event, 16)
	h.mu.Lock()
	if h.subs[channel] == nil {
		h.subs[channel] = map[chan Event]struct{}{}
	}
	h.subs[channel][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[channel], ch)
		if len(h.subs[channel]) == 0 {
			delete(h.subs, channel) // per-user channels would otherwise pile up
		}
		h.mu.Unlock()
	}
}

// Publish sends data to everyone on channel. Strings go as they are;
// anything else is sent as JSON. Slow clients miss events instead of
// slowing the app down.
func (h *Hub) Publish(channel, name string, data any) {
	s, ok := data.(string)
	if !ok {
		b, _ := json.Marshal(data)
		s = string(b)
	}
	ev := Event{Channel: channel, Name: name, Data: s}
	h.mu.RLock()
	broker := h.broker
	h.mu.RUnlock()
	if broker != nil {
		broker(ev)
		return
	}
	h.deliver(ev)
}

// deliver hands an event to this process' subscribers.
func (h *Hub) deliver(ev Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subs[ev.Channel] {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Count returns how many clients listen on channel.
func (h *Hub) Count(channel string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs[channel])
}

// Handler streams one channel (?channel=name) to the browser. allow decides
// who may listen; return false to answer 403.
func (h *Hub) Handler(allow func(c *web.Context, channel string) bool) web.Handler {
	return func(c *web.Context) error {
		channel := c.Query("channel")
		if channel == "" || len(channel) > 100 {
			return web.Abort(http.StatusBadRequest, "channel is required")
		}
		if !permitted(c, channel, allow) {
			return web.Abort(http.StatusForbidden, "not allowed")
		}
		var leave func()
		var here []Member
		if isPresence(channel) {
			var ok bool
			if here, leave, ok = h.join(c, channel); !ok {
				return web.Abort(http.StatusForbidden, "not allowed")
			}
			defer leave()
		}
		w := c.Response
		flusher, ok := w.(http.Flusher)
		if !ok {
			if u, ok2 := w.(interface{ Unwrap() http.ResponseWriter }); ok2 {
				flusher, ok = u.Unwrap().(http.Flusher)
			}
		}
		if !ok {
			return web.Abort(http.StatusInternalServerError, "streaming not supported")
		}
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Time{}) // a stream outlives the server's write timeout
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "retry: 3000\n\n")
		events, stop := h.Subscribe(channel)
		if leave != nil {
			b, _ := json.Marshal(here)
			fmt.Fprintf(w, "event: presence:here\ndata: %s\n\n", b)
		}
		flusher.Flush()

		defer stop()
		ping := time.NewTicker(25 * time.Second)
		defer ping.Stop()
		closing := web.Closing(c.Context())
		for {
			var msg string
			select {
			case <-c.Context().Done():
				return nil
			case <-closing:
				return nil // the server is shutting down; the browser reconnects to the next one
			case <-ping.C:
				msg = ": ping\n\n"
			case ev := <-events:
				msg = sseEvent(ev)
			}
			// a browser that stopped reading must not hold this stream open
			_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := io.WriteString(w, msg); err != nil {
				return nil
			}
			if err := rc.Flush(); err != nil {
				return nil
			}
		}
	}
}

// sseEvent formats one event. A line break in the name would start a new
// field, so it is replaced; data lines each get their own "data:" field.
func sseEvent(ev Event) string {
	var b strings.Builder
	b.WriteString("event: ")
	b.WriteString(strings.NewReplacer("\r", " ", "\n", " ").Replace(ev.Name))
	b.WriteString("\n")
	for _, line := range strings.Split(strings.ReplaceAll(ev.Data, "\r", ""), "\n") {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteString("\n")
	}
	b.WriteString("\n")
	return b.String()
}
