package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

// fakeExt is a connection that has said hello with the right token.
func fakeExt(t *testing.T, srv *Server) (net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("unix", srv.Path())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	hello := `{"op":"event","topic":"hello","data":{"token":"` + srv.token + `","version":1,"features":["secrets"]}}` + "\n"
	if _, err := c.Write([]byte(hello)); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.WaitHello(ctxT(t, 5*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	return c, bufio.NewReader(c)
}

func reqAndReply(t *testing.T, c net.Conn, r *bufio.Reader, id, method string) wire {
	t.Helper()
	b, _ := json.Marshal(wire{Op: "req", ID: id, Method: method, Params: map[string]any{}})
	if _, err := c.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := r.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var w wire
	if err := json.Unmarshal(line, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestHandlersShareTheSocketByMethodPrefix(t *testing.T) {
	srv, err := Listen(t.TempDir())
	if err != nil {
		t.Skip(err)
	}
	defer srv.Close()
	srv.Handle("shell.", func(_ context.Context, m string, _ json.RawMessage) (any, error) { return "shell:" + m, nil })
	srv.Handle("secret.", func(_ context.Context, m string, _ json.RawMessage) (any, error) { return "secret:" + m, nil })
	srv.Handle("secret.cancel", func(_ context.Context, m string, _ json.RawMessage) (any, error) { return "longest:" + m, nil })
	c, r := fakeExt(t, srv)
	for id, c2 := range map[string][2]string{
		"1": {"shell.call", `"shell:shell.call"`},
		"2": {"secret.request", `"secret:secret.request"`},
		"3": {"secret.cancel", `"longest:secret.cancel"`},
	} {
		w := reqAndReply(t, c, r, id, c2[0])
		if !w.OK || string(w.Result) != c2[1] {
			t.Errorf("%s: %+v", c2[0], w)
		}
	}
	if w := reqAndReply(t, c, r, "9", "other.thing"); w.OK || !strings.Contains(w.Error, "no handler") {
		t.Errorf("a method nobody claims: %+v", w)
	}
	srv.SetHandler(func(_ context.Context, m string, _ json.RawMessage) (any, error) { return "default:" + m, nil })
	if w := reqAndReply(t, c, r, "10", "other.thing"); !w.OK || string(w.Result) != `"default:other.thing"` {
		t.Errorf("the default handler: %+v", w)
	}
}

func TestAHandlerWaitingOnTheUserStopsWhenTheConnectionCloses(t *testing.T) {
	srv, err := Listen(t.TempDir())
	if err != nil {
		t.Skip(err)
	}
	defer srv.Close()
	started, ended := make(chan struct{}), make(chan error, 1)
	srv.Handle("secret.", func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
		close(started)
		<-ctx.Done()
		ended <- ctx.Err()
		return nil, ctx.Err()
	})
	c, _ := fakeExt(t, srv)
	b, _ := json.Marshal(wire{Op: "req", ID: "1", Method: "secret.request", Params: map[string]any{}})
	_, _ = c.Write(append(b, '\n'))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("handler never ran")
	}
	c.Close()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("context ended without an error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the handler kept waiting after the connection closed")
	}
}
