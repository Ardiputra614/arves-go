package realtime

import (
	"bufio"
	"crypto/sha1" // #nosec G505 -- RFC 6455 requires SHA-1 for the handshake; it is not used for security
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/web"
)

// WSOptions tunes WebSocket. The zero value is safe.
type WSOptions struct {
	// Origins lists other sites allowed to connect, like
	// "https://app.contoh.com". Pages on the same host are always allowed.
	// Other sites are refused, which stops cross-site WebSocket hijacking.
	Origins []string
	// OnMessage receives text the browser sends, for chat or typing signals.
	// Leave it nil for a listen-only channel; incoming text is then ignored.
	OnMessage func(c *web.Context, channel string, msg []byte)
	// MaxMessage caps one incoming message. Default 64 KB.
	MaxMessage int
	// IdleTimeout closes a connection that sends nothing, not even the pong
	// that answers the server's ping every 25 seconds. Default 70 seconds.
	// It frees connections whose browser vanished without closing them.
	IdleTimeout time.Duration
}

// WebSocket is like Handler but speaks WebSocket (?channel=name), for pages
// that also send messages back. Each event arrives as JSON:
// {"event":"created","data":...}.
//
//	r.Get("/ws", hub.WebSocket(allow, realtime.WSOptions{}))
//	// in the page:
//	const ws = new WebSocket(`wss://${location.host}/ws?channel=orders`)
//	ws.onmessage = e => console.log(JSON.parse(e.data))
func (h *Hub) WebSocket(allow func(c *web.Context, channel string) bool, opt WSOptions) web.Handler {
	if opt.MaxMessage <= 0 {
		opt.MaxMessage = 64 << 10
	}
	if opt.IdleTimeout <= 0 {
		opt.IdleTimeout = 70 * time.Second
	}
	return func(c *web.Context) error {
		r := c.Request
		channel := c.Query("channel")
		if channel == "" || len(channel) > 100 {
			return web.Abort(http.StatusBadRequest, "channel is required")
		}
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || !headerHas(r.Header, "Connection", "upgrade") ||
			r.Header.Get("Sec-WebSocket-Version") != "13" || r.Header.Get("Sec-WebSocket-Key") == "" {
			return web.Abort(http.StatusBadRequest, "websocket handshake expected")
		}
		if !originAllowed(r, opt.Origins) {
			return web.Abort(http.StatusForbidden, "origin not allowed")
		}
		if !h.tenantAllowed(c, channel, allow != nil) || !permitted(c, channel, allow) {
			return web.Abort(http.StatusForbidden, "not allowed")
		}
		release, ok := h.take(c)
		if !ok {
			return web.Abort(http.StatusTooManyRequests, "too many open connections")
		}
		defer release()
		var here []Member
		presence := isPresence(channel)
		if presence {
			var leave func()
			var ok bool
			if here, leave, ok = h.join(c, channel); !ok {
				return web.Abort(http.StatusForbidden, "not allowed")
			}
			defer leave()
		}
		conn, rw, err := http.NewResponseController(c.Response).Hijack()
		if err != nil {
			return web.Abort(http.StatusInternalServerError, "websocket not supported")
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Time{})
		accept := acceptKey(r.Header.Get("Sec-WebSocket-Key"))
		if _, err := rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n"); err != nil {
			return nil
		}
		if err := rw.Flush(); err != nil {
			return nil
		}
		ws := &wsConn{conn: conn, r: rw.Reader, max: opt.MaxMessage, idle: opt.IdleTimeout}
		events, stop := h.Subscribe(channel)
		defer stop()
		if presence {
			b, _ := json.Marshal(map[string]any{"event": "presence:here", "data": here})
			if ws.write(opText, b) != nil {
				return nil
			}
		}

		done := make(chan struct{})
		go func() {
			defer close(done)
			// This goroutine is outside the request, where net/http would
			// catch a panic; a panic in OnMessage must close this connection,
			// not stop the whole server.
			defer func() {
				if p := recover(); p != nil {
					c.Logger().Error("websocket OnMessage panicked; connection closed", "channel", channel, "panic", p)
				}
			}()
			for {
				msg, err := ws.readMessage()
				if err != nil {
					return
				}
				if opt.OnMessage != nil {
					opt.OnMessage(c, channel, msg)
				}
			}
		}()
		ping := time.NewTicker(25 * time.Second)
		defer ping.Stop()
		closing := web.Closing(c.Context())
		for {
			select {
			case <-done:
				return nil
			case <-closing:
				_ = ws.write(opClose, []byte{0x03, 0xe9}) // 1001 going away
				return nil
			case <-c.Context().Done():
				_ = ws.write(opClose, []byte{0x03, 0xe9}) // 1001 going away
				return nil
			case <-ping.C:
				if ws.write(opPing, nil) != nil {
					return nil
				}
			case ev := <-events:
				data := json.RawMessage(ev.Data)
				if !json.Valid(data) {
					b, _ := json.Marshal(ev.Data)
					data = b
				}
				b, _ := json.Marshal(struct {
					Event string          `json:"event"`
					Data  json.RawMessage `json:"data"`
				}{ev.Name, data})
				if ws.write(opText, b) != nil {
					return nil
				}
			}
		}
	}
}

const (
	opCont  = 0x0
	opText  = 0x1
	opBin   = 0x2
	opClose = 0x8
	opPing  = 0x9
	opPong  = 0xA
)

var errTooBig = errors.New("websocket: message too big")

type wsConn struct {
	conn net.Conn
	r    *bufio.Reader
	max  int
	idle time.Duration // 0: no read deadline
	mu   sync.Mutex    // one writer at a time
}

func (w *wsConn) write(op byte, payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	head := []byte{0x80 | op}
	switch n := len(payload); {
	case n < 126:
		head = append(head, byte(n))
	case n <= 0xFFFF:
		head = append(head, 126, byte(n>>8), byte(n))
	default:
		head = append(head, 127)
		head = binary.BigEndian.AppendUint64(head, uint64(n))
	}
	if _, err := w.conn.Write(append(head, payload...)); err != nil {
		return err
	}
	return nil
}

// readMessage returns the next text or binary message, answering pings and
// close frames on the way. Browser frames must be masked.
func (w *wsConn) readMessage() ([]byte, error) {
	var msg []byte
	for {
		if w.idle > 0 {
			_ = w.conn.SetReadDeadline(time.Now().Add(w.idle))
		}
		var h [2]byte
		if _, err := io.ReadFull(w.r, h[:]); err != nil {
			return nil, err
		}
		fin, op := h[0]&0x80 != 0, h[0]&0x0F
		if h[0]&0x70 != 0 || h[1]&0x80 == 0 { // reserved bits set, or not masked
			_ = w.write(opClose, []byte{0x03, 0xea}) // 1002 protocol error
			return nil, errors.New("websocket: protocol error")
		}
		n := uint64(h[1] & 0x7F)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(w.r, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(w.r, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if op >= opClose && n > 125 {
			return nil, errors.New("websocket: control frame too big")
		}
		if n > uint64(w.max) || uint64(len(msg))+n > uint64(w.max) {
			_ = w.write(opClose, []byte{0x03, 0xf1}) // 1009 message too big
			return nil, errTooBig
		}
		var mask [4]byte
		if _, err := io.ReadFull(w.r, mask[:]); err != nil {
			return nil, err
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(w.r, payload); err != nil {
			return nil, err
		}
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
		switch op {
		case opPing:
			if err := w.write(opPong, payload); err != nil {
				return nil, err
			}
			continue
		case opPong:
			continue
		case opClose:
			_ = w.write(opClose, payload)
			return nil, io.EOF
		case opText, opBin, opCont:
			msg = append(msg, payload...)
			if fin {
				return msg, nil
			}
		default:
			return nil, errors.New("websocket: unknown frame")
		}
	}
}

func acceptKey(key string) string {
	h := sha1.New() // #nosec G401 -- required by RFC 6455
	h.Write([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func headerHas(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

// originAllowed accepts no Origin (apps and scripts), the same host, or a
// listed site.
func originAllowed(r *http.Request, extra []string) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	for _, e := range extra {
		if strings.EqualFold(strings.TrimSuffix(e, "/"), o) {
			return true
		}
	}
	return false
}
