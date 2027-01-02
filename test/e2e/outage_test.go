//go:build integration

package e2e

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/luminyra/murmur/event"
	murmursdk "github.com/luminyra/murmur/sdk/go"
	wardevent "github.com/luminyra/ward/event"
	"github.com/nats-io/nats.go/jetstream"
)

// internal returns the status and the body of a page of the internal
// listener.
func (e *env) internal(path string) (int, string) {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), http.MethodGet, "http://"+e.addrs["internal"].String()+path, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// connected waits for the gauge of the NATS connection to be value, with
// murmur ready all the while.
func (e *env) connected(value string) {
	e.t.Helper()
	e.eventually("messaging_client_connected "+value, func() bool {
		if code, body := e.internal("/readyz"); code != http.StatusOK {
			e.t.Fatalf("not ready: %d %s", code, body)
		}
		_, metrics := e.internal("/metrics")
		return slices.ContainsFunc(strings.Split(metrics, "\n"), func(line string) bool {
			return strings.HasPrefix(line, "messaging_client_connected{") && strings.HasSuffix(line, " "+value)
		})
	})
}

// published waits until the stream of murmur's events holds as many of a type
// as were told of.
func (e *env) published(typ event.Type, want int) {
	e.t.Helper()
	e.eventually(fmt.Sprintf("%d events %s", want, typ), func() bool {
		stream, err := e.js.Stream(e.t.Context(), "MURMUR_EVENTS")
		if err != nil {
			return false
		}
		info, err := stream.Info(e.t.Context(), jetstream.WithSubjectFilter(event.Subject("", "shop", typ)))
		if err != nil {
			return false
		}
		n := 0
		for _, of := range info.State.Subjects {
			n += int(of)
		}
		if n > want {
			e.t.Fatalf("%d events %s, want %d", n, typ, want)
		}
		return n == want
	})
}

// TestNATSOutages starts murmur without NATS, brings NATS up, stops it and
// starts it again: murmur is ready and takes posts throughout, and what
// happened meanwhile is told once there is a connection.
func TestNATSOutages(t *testing.T) {
	t.Parallel()
	server := newNATS(t)
	e := startOn(t, server, settings{})

	// It listens a moment before it is ready; from then on it has to stay so.
	e.eventually("murmur to be ready", func() bool { code, _ := e.internal("/readyz"); return code == http.StatusOK })
	e.connected("0")
	e.post("ann", murmursdk.Everyone("text"))
	e.post("over", murmursdk.Everyone("text"))
	e.eventually("the missing connection in the log", func() bool { return strings.Contains(e.log.String(), "not connected to NATS yet") })

	server.start(t)
	e.connected("1")
	e.published(event.PostCreated, 2)
	e.eventually("ward's stream", func() bool {
		_, err := e.js.CreateOrUpdateStream(t.Context(), jetstream.StreamConfig{Name: "WARD_EVENTS", Subjects: []string{"ward.events.>"}})
		return err == nil
	})
	if _, err := e.js.Publish(t.Context(), wardevent.Subject("", shop, wardevent.UserDeleted), deleted(shop, "over")); err != nil {
		t.Fatal(err)
	}
	e.eventually("the post of whom ward deleted to go", func() bool {
		return e.count("SELECT count(*) FROM posts WHERE author = 'over' AND deleted_at IS NULL") == 0
	})

	server.stop()
	e.connected("0")
	e.post("ann", murmursdk.Everyone("text"))
	e.eventually("the lost connection in the log", func() bool { return strings.Contains(e.log.String(), "disconnected from NATS") })

	server.start(t)
	e.connected("1")
	e.published(event.PostCreated, 3)

	// murmur stops in good time without it, which the harness checks.
	server.stop()
	e.connected("0")
}
