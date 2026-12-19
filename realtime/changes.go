package realtime

import (
	"context"

	"github.com/Ardiputra614/arves-go/database"
)

// BroadcastChanges sends every write made through the query builder to open
// pages, on the channel named after the table, with the action as the event
// name ("created", "updated", "deleted", ...) and the database.Change as data.
// Pass tables to limit it; none means every table. Pages still need your
// allow function to let them listen on that channel.
//
//	app.Hub.BroadcastChanges(app.DB, "orders")
//	// page: <div hx-ext="sse" sse-connect="/realtime?channel=orders"
//	//            hx-get="/orders/rows" hx-trigger="sse:created, sse:updated, sse:deleted"></div>
func (h *Hub) BroadcastChanges(db *database.DB, tables ...string) {
	only := map[string]bool{}
	for _, t := range tables {
		only[t] = true
	}
	db.OnChange(func(_ context.Context, c database.Change) {
		if len(only) > 0 && !only[c.Table] {
			return
		}
		h.Publish(c.Table, c.Action, c)
	})
}
