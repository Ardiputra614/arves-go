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
// servers, publish through a shared broker (Redis package) into each hub.
type Hub struct {
	mu   sync.RWMutex
	subs map[string]map[chan Event]struct{}
}

// NewHub makes an empty hub.
func NewHub() *Hub { return &Hub{subs: map[string]map[chan Event]struct{}{}} }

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
	defer h.mu.RUnlock()
	for ch := range h.subs[channel] {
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
		if allow != nil && !allow(c, channel) {
			return web.Abort(http.StatusForbidden, "not allowed")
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
		flusher.Flush()

		events, stop := h.Subscribe(channel)
		defer stop()
		ping := time.NewTicker(25 * time.Second)
		defer ping.Stop()
		for {
			select {
			case <-c.Context().Done():
				return nil
			case <-ping.C:
				fmt.Fprint(w, ": ping\n\n")
			case ev := <-events:
				fmt.Fprintf(w, "event: %s\n", ev.Name)
				for _, line := range strings.Split(ev.Data, "\n") {
					fmt.Fprintf(w, "data: %s\n", line)
				}
				fmt.Fprint(w, "\n")
			}
			flusher.Flush()
		}
	}
}
