// Package redis is a small Redis client with no outside library. It covers
// what the framework needs: GET/SET/DEL for the cache, PUBLISH/SUBSCRIBE for
// realtime across several servers, and EVAL for the shared rate limiter and
// presence lists.
//
//	r := redis.New(redis.Options{Addr: "127.0.0.1:6379"})
//	_ = r.Set(ctx, "key", []byte("value"), time.Minute)
package redis

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Options says where Redis is. The zero value talks to 127.0.0.1:6379.
type Options struct {
	Addr     string // host:port, default 127.0.0.1:6379
	Username string // Redis 6 ACL user, optional
	Password string
	DB       int
	TLS      bool // for managed Redis that needs TLS
	Timeout  time.Duration
}

// ErrNil means the key does not exist.
var ErrNil = errors.New("redis: nil")

// Client keeps a few connections and reuses them. It is safe for many goroutines.
type Client struct {
	opt  Options
	mu   sync.Mutex
	idle []*conn
}

// New makes a client. Connections open when first needed.
func New(opt Options) *Client {
	if opt.Addr == "" {
		opt.Addr = "127.0.0.1:6379"
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 5 * time.Second
	}
	return &Client{opt: opt}
}

type conn struct {
	nc net.Conn
	r  *bufio.Reader
}

func (c *Client) dial(ctx context.Context) (*conn, error) {
	d := net.Dialer{Timeout: c.opt.Timeout}
	var nc net.Conn
	var err error
	if c.opt.TLS {
		host, _, _ := net.SplitHostPort(c.opt.Addr)
		td := tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
		nc, err = td.DialContext(ctx, "tcp", c.opt.Addr)
	} else {
		nc, err = d.DialContext(ctx, "tcp", c.opt.Addr)
	}
	if err != nil {
		return nil, err
	}
	cn := &conn{nc: nc, r: bufio.NewReader(nc)}
	if c.opt.Password != "" {
		args := []string{"AUTH", c.opt.Password}
		if c.opt.Username != "" {
			args = []string{"AUTH", c.opt.Username, c.opt.Password}
		}
		if _, err := cn.do(c.opt.Timeout, args...); err != nil {
			nc.Close()
			return nil, err
		}
	}
	if c.opt.DB != 0 {
		if _, err := cn.do(c.opt.Timeout, "SELECT", strconv.Itoa(c.opt.DB)); err != nil {
			nc.Close()
			return nil, err
		}
	}
	return cn, nil
}

// get returns a connection and whether it came from the idle pool.
func (c *Client) get(ctx context.Context) (*conn, bool, error) {
	c.mu.Lock()
	if n := len(c.idle); n > 0 {
		cn := c.idle[n-1]
		c.idle = c.idle[:n-1]
		c.mu.Unlock()
		return cn, true, nil
	}
	c.mu.Unlock()
	cn, err := c.dial(ctx)
	return cn, false, err
}

func (c *Client) put(cn *conn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.idle) < 8 {
		c.idle = append(c.idle, cn)
		return
	}
	cn.nc.Close()
}

// Do runs one command and returns its reply: string, int64, []any, nil or an error.
//
// A connection that waited in the pool may have been closed by Redis (its
// idle timeout, a restart, a failover). When such a connection fails at once
// with a closed-connection error, the command is sent again once on a new
// connection, so callers do not see an error for a connection they never
// chose.
//
// The command gives up at Options.Timeout, or earlier when ctx has an
// earlier deadline; a ctx that has already ended sends nothing.
func (c *Client) Do(ctx context.Context, args ...string) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		cn, pooled, err := c.get(ctx)
		if err != nil {
			return nil, err
		}
		timeout := c.opt.Timeout
		if dl, ok := ctx.Deadline(); ok && time.Until(dl) < timeout {
			timeout = max(time.Until(dl), time.Millisecond)
		}
		v, err := cn.do(timeout, args...)
		var re Error
		if err != nil && !errors.As(err, &re) {
			cn.nc.Close() // the connection may be out of step; do not reuse it
			if pooled && attempt == 0 && staleConn(err) {
				continue
			}
			return nil, err
		}
		c.put(cn)
		return v, err
	}
}

// staleConn reports an error that means the other side had already closed
// the connection.
func staleConn(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, net.ErrClosed)
}

// Get returns the value of key, or ErrNil.
func (c *Client) Get(ctx context.Context, key string) ([]byte, error) {
	v, err := c.Do(ctx, "GET", key)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, ErrNil
	}
	return []byte(v.(string)), nil
}

// Set stores value; ttl 0 keeps it forever.
func (c *Client) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	args := []string{"SET", key, string(value)}
	if ttl > 0 {
		args = append(args, "PX", strconv.FormatInt(ttl.Milliseconds(), 10))
	}
	_, err := c.Do(ctx, args...)
	return err
}

// Del removes keys.
func (c *Client) Del(ctx context.Context, keys ...string) error {
	_, err := c.Do(ctx, append([]string{"DEL"}, keys...)...)
	return err
}

// Eval runs a Lua script atomically on the server with keys and args, and
// returns its reply. Scripts let several commands happen as one step, which
// the rate limiter and presence use.
func (c *Client) Eval(ctx context.Context, script string, keys []string, args ...string) (any, error) {
	cmd := make([]string, 0, 3+len(keys)+len(args))
	cmd = append(cmd, "EVAL", script, strconv.Itoa(len(keys)))
	cmd = append(cmd, keys...)
	cmd = append(cmd, args...)
	return c.Do(ctx, cmd...)
}

// Ping checks that Redis answers, for a readiness check.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.Do(ctx, "PING")
	return err
}

// Publish sends a message to a channel.
func (c *Client) Publish(ctx context.Context, channel, message string) error {
	_, err := c.Do(ctx, "PUBLISH", channel, message)
	return err
}

// Subscribe listens on channels matching pattern (like "arves:*") until ctx
// ends or the connection breaks. fn gets the channel and the message.
func (c *Client) Subscribe(ctx context.Context, pattern string, fn func(channel, message string)) error {
	cn, err := c.dial(ctx)
	if err != nil {
		return err
	}
	defer cn.nc.Close()
	stop := context.AfterFunc(ctx, func() { cn.nc.Close() })
	defer stop()
	if err := cn.write("PSUBSCRIBE", pattern); err != nil {
		return err
	}
	for {
		_ = cn.nc.SetReadDeadline(time.Time{})
		v, err := cn.read()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		arr, ok := v.([]any)
		if !ok || len(arr) < 4 {
			continue
		}
		if kind, _ := arr[0].(string); kind == "pmessage" {
			ch, _ := arr[2].(string)
			msg, _ := arr[3].(string)
			fn(ch, msg)
		}
	}
}

// Close closes idle connections.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cn := range c.idle {
		cn.nc.Close()
	}
	c.idle = nil
	return nil
}

// Error is an error reply from Redis, like "WRONGTYPE ...".
type Error string

func (e Error) Error() string { return "redis: " + string(e) }

func (cn *conn) do(timeout time.Duration, args ...string) (any, error) {
	_ = cn.nc.SetDeadline(time.Now().Add(timeout))
	if err := cn.write(args...); err != nil {
		return nil, err
	}
	return cn.read()
}

func (cn *conn) write(args ...string) error {
	b := make([]byte, 0, 64)
	b = append(b, '*')
	b = strconv.AppendInt(b, int64(len(args)), 10)
	b = append(b, '\r', '\n')
	for _, a := range args {
		b = append(b, '$')
		b = strconv.AppendInt(b, int64(len(a)), 10)
		b = append(b, '\r', '\n')
		b = append(b, a...)
		b = append(b, '\r', '\n')
	}
	_, err := cn.nc.Write(b)
	return err
}

const maxBulk = 512 << 20 // Redis' own limit for one value

func (cn *conn) read() (any, error) {
	line, err := cn.r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || line[len(line)-2] != '\r' {
		return nil, errors.New("redis: bad reply")
	}
	kind, body := line[0], line[1:len(line)-2]
	switch kind {
	case '+':
		return body, nil
	case '-':
		return nil, Error(body)
	case ':':
		return strconv.ParseInt(body, 10, 64)
	case '$':
		n, err := strconv.Atoi(body)
		if err != nil || n > maxBulk {
			return nil, errors.New("redis: bad bulk length")
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(cn.r, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(body)
		if err != nil || n > 1<<20 {
			return nil, errors.New("redis: bad array length")
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, n)
		for i := range out {
			v, err := cn.read()
			var re Error
			if err != nil && !errors.As(err, &re) {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	}
	return nil, fmt.Errorf("redis: unknown reply %q", kind)
}
