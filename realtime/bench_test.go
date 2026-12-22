package realtime

import (
	"fmt"
	"testing"
)

// Publish to one channel with 100 listeners, on one server. Each listener
// drains its events so the buffers never fill.
func BenchmarkHubPublish(b *testing.B) {
	h := NewHub()
	for range 100 {
		ch, stop := h.Subscribe("orders")
		b.Cleanup(stop)
		go func() {
			for range ch {
			}
		}()
	}
	data := map[string]int{"id": 1}
	b.ReportAllocs()
	for b.Loop() {
		h.Publish("orders", "created", data)
	}
}

// Subscribing and leaving, as each page view of a per-user channel does.
func BenchmarkHubSubscribe(b *testing.B) {
	h := NewHub()
	i := 0
	b.ReportAllocs()
	for b.Loop() {
		_, stop := h.Subscribe(fmt.Sprint("private-user.", i%1000))
		stop()
		i++
	}
}
