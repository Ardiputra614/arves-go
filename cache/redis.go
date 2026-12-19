package cache

import (
	"context"
	"errors"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
)

// Redis keeps the cache in Redis, shared by every server.
//
//	store := cache.Redis{Client: redis.New(redis.Options{Addr: "127.0.0.1:6379"}), Prefix: "toko:"}
type Redis struct {
	Client *redis.Client
	Prefix string
}

// Get returns the value and whether it was there.
func (r Redis) Get(ctx context.Context, key string) ([]byte, bool, error) {
	v, err := r.Client.Get(ctx, r.Prefix+key)
	if errors.Is(err, redis.ErrNil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return v, true, nil
}

// Set stores the value for ttl; 0 keeps it until deleted.
func (r Redis) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return r.Client.Set(ctx, r.Prefix+key, val, ttl)
}

// Delete removes the key.
func (r Redis) Delete(ctx context.Context, key string) error {
	return r.Client.Del(ctx, r.Prefix+key)
}
