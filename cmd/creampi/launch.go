package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pack"
)

// piPlan is which Pi is started and with which extensions.
type piPlan struct {
	Path string
	Args []string
	Env  []string
	// Own is true for creampi's own Pi and set of extensions, false for the ones of the user's Pi.
	Own     bool
	Notices []string
}

type planRequest struct {
	Config        config.File
	Store         pack.Store
	Tracing       bool
	AgentDir, Cwd string
	Home          string
	LookPath      func(string) (string, error)
	Get           pack.Getter
	Say           func(string) // progress of a download
}

// planPi decides that, downloading creampi's Pi and extensions when they are not there yet (the first start, or the first
// after an update). Without a network it falls back to the user's own Pi, so creampi still starts.
func planPi(ctx context.Context, r planRequest) (piPlan, error) {
	own := func() (piPlan, error) {
		p, err := r.LookPath("pi")
		if err != nil {
			return piPlan{}, errors.New("pi not found on PATH")
		}
		return piPlan{Path: p}, nil
	}
	if !r.Config.Extensions.Own() {
		return own()
	}
	if !r.Store.Ready() {
		if err := r.Store.Install(ctx, r.Get, r.Say); err != nil {
			if ctx.Err() != nil {
				return piPlan{}, ctx.Err()
			}
			p, perr := own()
			if perr != nil {
				return piPlan{}, fmt.Errorf("creampi could not download its Pi and extensions, and there is no other Pi to use: %w", err)
			}
			p.Notices = append(p.Notices, "creampi could not download its own Pi and extensions ("+err.Error()+"), so this session runs on your own Pi and its extensions. The next start tries again.")
			return p, nil
		}
	}
	l := r.Store.Launch(extChoice(r.Config), r.Tracing, r.AgentDir, r.Cwd, r.Home)
	p := piPlan{Path: r.Store.Pi(), Args: l.Args, Env: l.Env, Own: true}
	if len(l.Missing) > 0 {
		p.Notices = append(p.Notices, "not found, so not loaded: "+strings.Join(l.Missing, ", ")+" (creampi extensions remove PATH takes it out of the list)")
	}
	return p, nil
}
