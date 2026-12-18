package database

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"sync"

	"github.com/Ardiputra614/arves-go/errs"
)

type trackerKey struct{}

type tracker struct {
	mu    sync.Mutex
	count map[string]int
}

func (t *tracker) add(q string) {
	t.mu.Lock()
	t.count[q]++
	t.mu.Unlock()
}

func trackerFrom(ctx context.Context) *tracker {
	t, _ := ctx.Value(trackerKey{}).(*tracker)
	return t
}

// QueryCounts lists queries run with ctx and how often, when ctx came from
// TrackQueries. Useful in tests: assert a page runs a fixed number of queries.
func QueryCounts(ctx context.Context) map[string]int {
	t := trackerFrom(ctx)
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]int, len(t.count))
	for k, v := range t.count {
		out[k] = v
	}
	return out
}

// TrackQueries returns a context that counts the queries run with it.
func TrackQueries(ctx context.Context) context.Context {
	return context.WithValue(ctx, trackerKey{}, &tracker{count: map[string]int{}})
}

// DetectN1 is middleware that warns when the same query runs many times in one
// request, the usual sign of an N+1 problem (a query inside a loop). Fix it
// with eager loading: Query.With("Category"). Turn it on while coding.
func DetectN1(log *slog.Logger, threshold int) func(http.Handler) http.Handler {
	if threshold <= 0 {
		threshold = 5
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := TrackQueries(r.Context())
			next.ServeHTTP(w, r.WithContext(ctx))
			counts := QueryCounts(ctx)
			keys := make([]string, 0, len(counts))
			for q, n := range counts {
				if n >= threshold {
					keys = append(keys, q)
				}
			}
			sort.Strings(keys)
			for _, q := range keys {
				log.Warn("ARV-DB-N1  same query ran many times in one request; use .With(...) to load related data at once",
					"times", counts[q], "path", r.URL.Path, "sql", q)
			}
		})
	}
}

func errOf(code string, args ...any) error { return errs.New(code, args...) }
