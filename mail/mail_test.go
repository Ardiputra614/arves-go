package mail

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestBuildRefusesHeaderInjection(t *testing.T) {
	ok := Message{From: "a@x.test", To: []string{"b@x.test"}, Subject: "Halo", Text: "isi"}
	if _, err := Build(ok); err != nil {
		t.Fatal(err)
	}
	bad := []Message{
		{From: "a@x.test", To: []string{"b@x.test\r\nBcc: korban@x.test"}},
		{From: "a@x.test", To: []string{"b@x.test"}, Subject: "Hi\r\nX-Evil: 1"},
		{From: "a@x.test", To: []string{"b@x.test"}, Cc: []string{"c@x.test\n"}},
		{From: "a@x.test", To: []string{"b@x.test"}, Bcc: []string{"d@x.test\r\nRCPT TO:<e@x.test>"}},
		{From: "a@x.test\r\nSubject: palsu", To: []string{"b@x.test"}},
		{From: "a@x.test", To: []string{"b@x.test"}, ReplyTo: "r@x.test\n"},
	}
	for i, m := range bad {
		if _, err := Build(m); err == nil {
			t.Errorf("case %d: line break accepted", i)
		}
	}
}

// A server that accepts the connection and then never answers must not keep
// Send waiting forever.
func TestSendGivesUpOnSilentServer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // hold it open, say nothing
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	s := &SMTP{Host: host, Port: port, From: "a@x.test"}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = s.Send(ctx, Message{To: []string{"b@x.test"}, Subject: "x", Text: "x"})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("send did not give up: %v after %v", err, time.Since(start))
	}
	if !strings.Contains(err.Error(), "timeout") && !strings.Contains(err.Error(), "deadline") {
		t.Logf("error: %v", err)
	}
}
