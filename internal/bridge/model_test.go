package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeModelExt says hello with the given features and answers requests with fn (which writes its
// own lines: deltas, a reply, or nothing).
func fakeModelExt(t *testing.T, features string, fn func(c net.Conn, w wire)) *Server {
	t.Helper()
	srv, err := Listen(t.TempDir())
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(srv.Close)
	c, err := net.Dial("unix", srv.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	hello := `{"op":"event","topic":"hello","data":{"token":"` + srv.token + `","version":1,"features":[` + features + `]}}` + "\n"
	if _, err := c.Write([]byte(hello)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.WaitHello(ctxT(t, 5*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	go func() {
		r := bufio.NewReader(c)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var w wire
			if json.Unmarshal(line, &w) == nil && w.Op == "req" {
				fn(c, w)
			}
		}
	}()
	return srv
}

func line(c net.Conn, v any) {
	b, _ := json.Marshal(v)
	_, _ = c.Write(append(b, '\n'))
}

func TestCompleteStreamsTextAndReturnsTheAnswer(t *testing.T) {
	var got ModelCall
	srv := fakeModelExt(t, `"model.complete"`, func(c net.Conn, w wire) {
		b, _ := json.Marshal(w.Params)
		_ = json.Unmarshal(b, &got)
		for _, s := range []string{"Hel", "Hello"} {
			line(c, map[string]any{"op": "event", "topic": "model.delta", "data": map[string]string{"id": w.ID, "text": s}})
		}
		line(c, map[string]any{"op": "event", "topic": "model.delta", "data": map[string]string{"id": "someone-else", "text": "x"}})
		line(c, map[string]any{"op": "res", "id": w.ID, "ok": true, "result": map[string]string{"text": "Hello there"}})
	})
	var mu sync.Mutex
	var seen []string
	text, err := srv.Complete(ctxT(t, 5*time.Second), ModelCall{Model: "p/m", System: "s", Tools: true,
		Messages: []ModelMessage{{Role: "user", Text: "hi"}}}, func(s string) { mu.Lock(); seen = append(seen, s); mu.Unlock() })
	if err != nil || text != "Hello there" {
		t.Fatalf("%q %v", text, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(seen, "|") != "Hel|Hello" {
		t.Fatalf("deltas %q", seen)
	}
	if got.Model != "p/m" || got.System != "s" || !got.Tools || len(got.Messages) != 1 {
		t.Fatalf("sent %+v", got)
	}
	// deltas are not public events
	for {
		select {
		case ev := <-srv.Events():
			if ev.Topic == "model.delta" {
				t.Fatalf("a model.delta leaked to Events: %+v", ev)
			}
			continue
		default:
		}
		break
	}
}

func TestCompleteReportsAFailure(t *testing.T) {
	srv := fakeModelExt(t, `"model.complete"`, func(c net.Conn, w wire) {
		line(c, map[string]any{"op": "res", "id": w.ID, "ok": false, "error": "model not found: x/y"})
	})
	if _, err := srv.Complete(ctxT(t, 5*time.Second), ModelCall{Model: "x/y"}, nil); err == nil || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("%v", err)
	}
}

func TestCompleteCancelledAbortsTheCallInPi(t *testing.T) {
	aborted := make(chan string, 1)
	srv := fakeModelExt(t, `"model.complete"`, func(c net.Conn, w wire) {
		switch w.Method {
		case "model.complete": // never answers
		case "model.abort":
			var p struct{ ID string }
			b, _ := json.Marshal(w.Params)
			_ = json.Unmarshal(b, &p)
			aborted <- p.ID
			line(c, map[string]any{"op": "res", "id": w.ID, "ok": true, "result": map[string]any{}})
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	if _, err := srv.Complete(ctx, ModelCall{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	select {
	case id := <-aborted:
		if id == "" {
			t.Fatal("abort without the call's id")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the call was not aborted in Pi")
	}
}

func TestCompleteWithoutTheFeatureOrABridge(t *testing.T) {
	srv := fakeModelExt(t, `"secrets"`, func(net.Conn, wire) {})
	if _, err := srv.Complete(ctxT(t, time.Second), ModelCall{}, nil); !errors.Is(err, ErrNoModelCalls) {
		t.Fatalf("an older companion: %v", err)
	}
	none, err := Listen(t.TempDir())
	if err != nil {
		t.Skip(err)
	}
	defer none.Close()
	if _, err := none.Complete(ctxT(t, time.Second), ModelCall{}, nil); !errors.Is(err, ErrNoModelCalls) {
		t.Fatalf("no companion: %v", err)
	}
}
