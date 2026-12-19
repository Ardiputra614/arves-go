package schedule

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/redis"
	"github.com/Ardiputra614/arves-go/secure"
)

// Locker gives a named lock that several processes or servers share. A lock
// that is never released ends by itself after ttl, so a crashed server cannot
// block a task forever.
type Locker interface {
	// Acquire takes the lock. ok is false when another process holds it.
	Acquire(ctx context.Context, name string, ttl time.Duration) (release func(), ok bool, err error)
}

// ---- in one process ----

// MemoryLock is a Locker for one process. It is what the scheduler uses
// when no Locker is set.
type MemoryLock struct {
	mu    sync.Mutex
	until map[string]time.Time
}

func (m *MemoryLock) Acquire(_ context.Context, name string, ttl time.Duration) (func(), bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.until == nil {
		m.until = map[string]time.Time{}
	}
	now := time.Now()
	if t, held := m.until[name]; held && now.Before(t) {
		return nil, false, nil
	}
	for k, t := range m.until { // keep the map small
		if !now.Before(t) {
			delete(m.until, k)
		}
	}
	end := now.Add(ttl)
	m.until[name] = end
	return func() {
		m.mu.Lock()
		if m.until[name].Equal(end) {
			delete(m.until, name)
		}
		m.mu.Unlock()
	}, true, nil
}

// ---- database ----

// Lock is a row in schedule_locks.
type Lock struct {
	database.Model
	Name      string    `db:"name"`
	Owner     string    `db:"owner"`
	ExpiresAt time.Time `db:"expires_at"`
}

// TableName is "schedule_locks".
func (Lock) TableName() string { return "schedule_locks" }

// DatabaseLock shares locks through the app database, so every server that
// uses the same database sees them. Add RegisterMigrations to your migrations.
type DatabaseLock struct{ DB *database.DB }

func (d DatabaseLock) Acquire(ctx context.Context, name string, ttl time.Duration) (func(), bool, error) {
	now := time.Now().UTC()
	locks := database.For[Lock](d.DB)
	if _, err := locks.Where("expires_at", "<", now).ForceDelete(ctx); err != nil { // old locks of any task
		return nil, false, err
	}
	l := Lock{Name: name, Owner: secure.RandomToken(16), ExpiresAt: now.Add(ttl)}
	if err := database.For[Lock](d.DB).Create(ctx, &l); err != nil {
		// The unique index refused it: someone else holds the lock.
		if n, cerr := locks.Where("name", name).Count(ctx); cerr == nil && n > 0 {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() {
		_, _ = database.For[Lock](d.DB).Where("name", name).Where("owner", l.Owner).ForceDelete(context.WithoutCancel(ctx))
	}, true, nil
}

var registerOnce sync.Once

// RegisterMigrations adds the schedule_locks table to your migrations. It is
// safe to call more than once.
func RegisterMigrations() { registerOnce.Do(registerMigrations) }

func registerMigrations() {
	migrate.Register("0000_00_00_000060_create_schedule_locks_table",
		func(s *migrate.Schema) error {
			return s.Create("schedule_locks", func(t *migrate.Table) {
				t.ID()
				t.String("name", 191).Unique()
				t.String("owner", 64)
				t.DateTime("expires_at").Index()
				t.Timestamps()
			})
		},
		func(s *migrate.Schema) error { return s.Drop("schedule_locks") })
}

// ---- redis ----

// RedisLock shares locks through Redis (SET NX with an expiry).
type RedisLock struct{ Client *redis.Client }

func (r RedisLock) Acquire(ctx context.Context, name string, ttl time.Duration) (func(), bool, error) {
	key := "arves:lock:" + name
	owner := secure.RandomToken(16)
	ms := ttl.Milliseconds()
	if ms < 1 {
		ms = 1
	}
	v, err := r.Client.Do(ctx, "SET", key, owner, "NX", "PX", strconv.FormatInt(ms, 10))
	if err != nil {
		return nil, false, err
	}
	if v == nil {
		return nil, false, nil
	}
	return func() {
		// delete only our own lock, never one taken over after expiry
		_, _ = r.Client.Do(context.WithoutCancel(ctx), "EVAL",
			`if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) end return 0`,
			"1", key, owner)
	}, true, nil
}
