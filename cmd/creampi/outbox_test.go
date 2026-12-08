package main

import (
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type tag string

// deliveries is a deliver function that records messages and, until released, blocks like tea.Program.Send does
// before Run has started.
type deliveries struct {
	mu      sync.Mutex
	got     []tea.Msg
	release chan struct{}
}

func (d *deliveries) deliver(m tea.Msg) {
	<-d.release
	d.mu.Lock()
	d.got = append(d.got, m)
	d.mu.Unlock()
}

func (d *deliveries) list() []tea.Msg {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]tea.Msg(nil), d.got...)
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestStartReturnsAtOnceEvenWhenDeliveryBlocksUntilTheProgramRuns(t *testing.T) {
	o := newOutbox()
	o.send(tag("hello")) // the bridge's greeting, while Pi is still starting
	o.send(tag("lens"))
	d := &deliveries{release: make(chan struct{})}
	returned := make(chan struct{})
	go func() { o.start(d.deliver); close(returned) }()
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("start blocked: with tea.Program.Send it would deadlock startup before Run")
	}
	o.send(tag("meanwhile")) // sent while the program is not running yet
	close(d.release)         // Run begins
	waitFor(t, func() bool { return len(d.list()) == 3 })
	o.send(tag("after"))
	waitFor(t, func() bool { return len(d.list()) == 4 })
	want := []tea.Msg{tag("hello"), tag("lens"), tag("meanwhile"), tag("after")}
	for i, m := range d.list() {
		if m != want[i] {
			t.Errorf("%d: %v want %v (order)", i, m, want[i])
		}
	}
}

func TestAMessageSentFromInsideADeliveryKeepsItsPlace(t *testing.T) {
	o := newOutbox()
	o.send(tag("one"))
	d := &deliveries{release: make(chan struct{})}
	close(d.release)
	o.start(func(m tea.Msg) {
		d.deliver(m)
		if m == tag("one") {
			o.send(tag("two"))
		}
	})
	waitFor(t, func() bool { return len(d.list()) == 2 })
	if g := d.list(); g[0] != tag("one") || g[1] != tag("two") {
		t.Errorf("%v", g)
	}
}
