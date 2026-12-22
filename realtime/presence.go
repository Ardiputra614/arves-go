package realtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
)

// sharedPresence keeps presence lists in Redis so every server sees the
// same members. Each server writes one field per (channel, user) it has
// connections for: "<server id><user id>" = "<expiry ms>|<info JSON>".
// Fields are refreshed by a heartbeat and expire when a server dies, so a
// crashed server's users drop out of the list within ttl.
type sharedPresence struct {
	r      *redis.Client
	prefix string
	server string // 16 hex characters, unique per hub
	ttl    time.Duration
}

func newSharedPresence(r *redis.Client, prefix string, ttl time.Duration) *sharedPresence {
	b := make([]byte, 8)
	rand.Read(b)
	if ttl <= 0 {
		ttl = time.Minute
	}
	return &sharedPresence{r: r, prefix: prefix + "pr:", server: hex.EncodeToString(b), ttl: ttl}
}

// othersLua counts live fields of the same user written by other servers.
const othersLua = `
local function others(key, mine, user, now)
  local all = redis.call('HGETALL', key)
  local n = 0
  for i = 1, #all, 2 do
    local f = all[i]
    if f ~= mine and string.sub(f, 17) == user then
      local exp = tonumber(string.match(all[i+1], '^(%d+)|'))
      if exp and exp > now then n = n + 1 end
    end
  end
  return n
end
`

// KEYS[1] channel hash; ARGV: field, value, now ms, key ttl ms, user id.
// Returns how many other servers already have this user on the channel.
const joinLua = othersLua + `
redis.call('HSET', KEYS[1], ARGV[1], ARGV[2])
redis.call('PEXPIRE', KEYS[1], ARGV[4])
return others(KEYS[1], ARGV[1], ARGV[5], tonumber(ARGV[3]))`

// KEYS[1] channel hash; ARGV: field, now ms, user id.
const leaveLua = othersLua + `
redis.call('HDEL', KEYS[1], ARGV[1])
return others(KEYS[1], ARGV[1], ARGV[3], tonumber(ARGV[2]))`

// KEYS[1] channel hash; ARGV: now ms, key ttl ms, then field, value pairs
// this server refreshes. It also removes expired fields (servers that
// died) and returns the users who no longer have any live field: they left.
const beatLua = othersLua + `
local now = tonumber(ARGV[1])
for i = 3, #ARGV, 2 do redis.call('HSET', KEYS[1], ARGV[i], ARGV[i+1]) end
redis.call('PEXPIRE', KEYS[1], ARGV[2])
local all = redis.call('HGETALL', KEYS[1])
local gone = {}
for i = 1, #all, 2 do
  local exp = tonumber(string.match(all[i+1], '^(%d+)|'))
  if not exp or exp <= now then
    redis.call('HDEL', KEYS[1], all[i])
    local user = string.sub(all[i], 17)
    if others(KEYS[1], all[i], user, now) == 0 then table.insert(gone, user) end
  end
end
return gone`

func (p *sharedPresence) key(channel string) string { return p.prefix + channel }

func (p *sharedPresence) value(info any) string {
	b, _ := json.Marshal(info)
	return strconv.FormatInt(time.Now().Add(p.ttl).UnixMilli(), 10) + "|" + string(b)
}

func (p *sharedPresence) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 3*time.Second)
}

// join records the user on this server and reports whether the user was
// already on the channel through another server.
func (p *sharedPresence) join(channel, id string, info any) (elsewhere bool, err error) {
	ctx, cancel := p.ctx()
	defer cancel()
	now := time.Now().UnixMilli()
	v, err := p.r.Eval(ctx, joinLua, []string{p.key(channel)}, p.server+id, p.value(info),
		strconv.FormatInt(now, 10), strconv.FormatInt(3*p.ttl.Milliseconds(), 10), id)
	n, _ := v.(int64)
	return n > 0, err
}

// leave removes this server's field and reports whether the user is still
// on the channel through another server.
func (p *sharedPresence) leave(channel, id string) (elsewhere bool, err error) {
	ctx, cancel := p.ctx()
	defer cancel()
	v, err := p.r.Eval(ctx, leaveLua, []string{p.key(channel)}, p.server+id, strconv.FormatInt(time.Now().UnixMilli(), 10), id)
	n, _ := v.(int64)
	return n > 0, err
}

// members reads the live members of a channel from every server.
func (p *sharedPresence) members(channel string) ([]Member, error) {
	ctx, cancel := p.ctx()
	defer cancel()
	v, err := p.r.Do(ctx, "HGETALL", p.key(channel))
	if err != nil {
		return nil, err
	}
	arr, _ := v.([]any)
	now := time.Now().UnixMilli()
	seen := map[string]Member{}
	for i := 0; i+1 < len(arr); i += 2 {
		f, _ := arr[i].(string)
		val, _ := arr[i+1].(string)
		exp, rest, ok := strings.Cut(val, "|")
		ms, err := strconv.ParseInt(exp, 10, 64)
		if !ok || err != nil || ms <= now || len(f) <= 16 {
			continue
		}
		id := f[16:]
		if _, dup := seen[id]; dup {
			continue // the same user on several servers is one member
		}
		var info any
		json.Unmarshal([]byte(rest), &info)
		seen[id] = Member{ID: id, Info: info}
	}
	out := make([]Member, 0, len(seen))
	for _, m := range seen {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// beat refreshes this server's members of one channel and returns users of
// other (dead) servers who are now gone.
func (p *sharedPresence) beat(channel string, local map[string]any) ([]string, error) {
	ctx, cancel := p.ctx()
	defer cancel()
	args := []string{strconv.FormatInt(time.Now().UnixMilli(), 10), strconv.FormatInt(3*p.ttl.Milliseconds(), 10)}
	for id, info := range local {
		args = append(args, p.server+id, p.value(info))
	}
	v, err := p.r.Eval(ctx, beatLua, []string{p.key(channel)}, args...)
	if err != nil {
		return nil, err
	}
	arr, _ := v.([]any)
	gone := make([]string, 0, len(arr))
	for _, x := range arr {
		if s, ok := x.(string); ok {
			gone = append(gone, s)
		}
	}
	return gone, nil
}

// heartbeat refreshes this server's presence fields every ttl/3 until ctx
// ends. One goroutine per hub, started by UseRedis.
func (h *Hub) heartbeat(ctx context.Context, p *sharedPresence) {
	t := time.NewTicker(p.ttl / 3)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		h.mu.RLock()
		work := make(map[string]map[string]any, len(h.presence))
		for ch, ms := range h.presence {
			local := make(map[string]any, len(ms))
			for id, m := range ms {
				local[id] = m.info
			}
			work[ch] = local
		}
		h.mu.RUnlock()
		for ch, local := range work {
			gone, err := p.beat(ch, local)
			if err != nil {
				slog.Error("realtime: presence heartbeat failed", "channel", ch, "err", err)
				continue
			}
			for _, id := range gone {
				h.Publish(ch, "presence:leave", Member{ID: id})
			}
		}
	}
}
