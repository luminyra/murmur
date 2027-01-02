//go:build integration

package e2e

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	wardevent "github.com/luminyra/ward/event"
	"github.com/nats-io/nats.go/jetstream"
)

// The token of a session that ward ended, or of a user that it disabled, is
// refused at once, also by a murmur that started after.
func TestEndedSession(t *testing.T) {
	t.Parallel()
	e := start(t)
	if _, err := e.js.CreateStream(t.Context(), jetstream.StreamConfig{Name: "WARD_EVENTS", Subjects: []string{"ward.events.>"}}); err != nil {
		t.Fatal(err)
	}
	list := func(user string) int {
		status, _ := e.call(http.MethodGet, "/v1/feed/posts", bearer(e.token(shop, user)), nil)
		return status
	}
	for _, user := range []string{"ann", "bob", "cid"} {
		if got := list(user); got != 200 {
			t.Fatal(user, got)
		}
	}
	tell := func(typ wardevent.Type, data any) {
		body, err := json.Marshal(map[string]any{"type": typ, "timestamp": time.Now().UTC(), "data": data})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.js.Publish(t.Context(), wardevent.Subject("", shop, typ), body); err != nil {
			t.Fatal(err)
		}
	}
	tell(wardevent.SessionEnded, map[string]any{"appId": shop, "userId": "ann", "sessionId": "s-ann", "reason": "revoked"})
	tell(wardevent.UserUpdated, map[string]any{"appId": shop, "user": map[string]any{"userId": "bob", "disabled": true}})
	e.eventually("ann and bob to be out", func() bool { return list("ann") == http.StatusUnauthorized && list("bob") == http.StatusUnauthorized })
	if got := list("cid"); got != 200 {
		t.Fatal("cid:", got)
	}
	e.addrs = e.run()
	e.eventually("them to be out of the next one", func() bool { return list("ann") == http.StatusUnauthorized && list("bob") == http.StatusUnauthorized })
	tell(wardevent.UserUpdated, map[string]any{"appId": shop, "user": map[string]any{"userId": "bob"}})
	e.eventually("bob to be back", func() bool { return list("bob") == 200 })
}

// A body without an end: who has no token hears so at once, and the
// connection ends.
func TestNobodysBody(t *testing.T) {
	t.Parallel()
	e := start(t)
	send := func(authorization string) (*bufio.Reader, time.Time) {
		c, err := new(net.Dialer).DialContext(t.Context(), "tcp", e.addrs["http"].String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetDeadline(time.Now().Add(25 * time.Second))
		_, _ = fmt.Fprintf(c, "POST /v1/feed/posts HTTP/1.1\r\nHost: murmur\r\nContent-Type: application/json\r\n%sContent-Length: 1000\r\n\r\n{", authorization)
		return bufio.NewReader(c), time.Now()
	}
	for _, authorization := range []string{"", "Authorization: Bearer junk\r\n", "Identity-Subject: ann\r\nIdentity-Signature: t=1,v1=00\r\n"} {
		r, t0 := send(authorization)
		resp, err := http.ReadResponse(r, nil)
		if err != nil || resp.StatusCode != http.StatusUnauthorized || time.Since(t0) > 2*time.Second || !resp.Close {
			t.Fatalf("%q: %v %v after %s", authorization, resp, err, time.Since(t0))
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if _, err := r.ReadByte(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) || time.Since(t0) > 2*time.Second {
			t.Fatalf("the connection goes on: %v after %s", err, time.Since(t0))
		}
	}
	r, t0 := send("Authorization: Bearer " + e.token(shop, "ann") + "\r\n")
	resp, err := http.ReadResponse(r, nil)
	if took := time.Since(t0); err != nil || resp.StatusCode < 400 || took < 8*time.Second || took > 13*time.Second {
		t.Fatalf("a slow body: %v %v after %s", resp, err, took)
	}
	_ = resp.Body.Close()
}
