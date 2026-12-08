package rpc

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

// `!cmd` output reaches the model on the next prompt; `!!cmd` output does not.
func TestBashContextInclusion(t *testing.T) {
	e := harness.New(t)
	c := startPi(t, e)
	ctx := context.Background()

	r, err := c.Bash(ctx, "echo visible-token-123", false)
	if err != nil || strings.TrimSpace(r.Output) != "visible-token-123" || r.ExitCode != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := c.Bash(ctx, "echo hidden-token-456", true); err != nil {
		t.Fatal(err)
	}
	call(t, c, map[string]any{"type": "prompt", "message": "hello"})
	waitSettled(t, c)

	var body []byte
	for _, b := range e.Fake.Requests() {
		body = append(body, b...)
	}
	if !bytes.Contains(body, []byte("visible-token-123")) {
		t.Error("`!cmd` output should be in the model's context")
	}
	if bytes.Contains(body, []byte("hidden-token-456")) {
		t.Error("`!!cmd` output must stay out of the model's context")
	}
}

// Abort stops a running command quickly and reports it as cancelled.
func TestAbortBash(t *testing.T) {
	e := harness.New(t)
	c := startPi(t, e)
	type res struct {
		r   BashResult
		err error
	}
	done := make(chan res, 1)
	go func() {
		r, err := c.Bash(context.Background(), "sleep 30", false)
		done <- res{r, err}
	}()
	time.Sleep(700 * time.Millisecond)
	start := time.Now()
	if err := c.AbortBash(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.err != nil || !got.r.Cancelled {
			t.Fatalf("%+v %v", got.r, got.err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("abort took %v", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("bash did not return after abort")
	}
}
