// Command creampi is a Go terminal UI for the Pi coding agent. Pi runs as a
// child process in RPC mode; creampi brings the Pi, its extensions and the screen.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/extension"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/agentdir"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/debuglog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/install"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/langfuse"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/openspec"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pack"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/shelltool"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/snapshot"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/app"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/kitty"
)

// version is set at build time (-ldflags "-X main.version=...") by releases.
var version = "0.1.0-dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "creampi:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "install":
			return runInstall()
		case "doctor":
			return runDoctor(os.Args[2:])
		case "profiles":
			return errProfiles
		case "extensions", "ext":
			return runExtensions(os.Args[2:])
		case "image-test":
			return runImageTest()
		}
	}
	var (
		cont, resume, showVersion bool
		session, model, name      string
		uiTheme                   string
	)
	fs := flag.NewFlagSet("creampi", flag.ContinueOnError)
	fs.BoolVar(&cont, "c", false, "continue the most recent session in this folder")
	fs.BoolVar(&cont, "continue", false, "same as -c")
	fs.BoolVar(&resume, "r", false, "pick a session to resume")
	fs.BoolVar(&resume, "resume", false, "same as -r")
	fs.StringVar(&session, "session", "", "open a session by `path or id` prefix")
	fs.StringVar(&model, "model", "", "model `pattern` (provider/id[:thinking])")
	fs.StringVar(&name, "name", "", "session display `name`")
	fs.StringVar(&uiTheme, "ui-theme", "", "creampi colour `theme` (charm, omarchy, a pack such as tokyonight, or a file in the themes folder); saved choice is used when empty")
	fs.BoolVar(&showVersion, "version", false, "print version")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: creampi [-c] [-r] [--session path|id] [--model p] [--name n] [-- pi args…]")
		fmt.Fprintln(os.Stderr, "       creampi doctor [--report [--log]] | install | extensions | image-test")
		fs.PrintDefaults()
	}
	for _, a := range os.Args[1:] {
		if a == "--" {
			break
		}
		if f := strings.TrimLeft(a, "-"); f != a && (f == "profile" || strings.HasPrefix(f, "profile=")) {
			return errProfiles
		}
	}
	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if showVersion {
		fmt.Println("creampi", version)
		return nil
	}
	passthrough := fs.Args()

	home, _ := os.UserHomeDir()
	state := stateDir()
	agentDir := agentdir.Find(home, os.Getenv)
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	if resume {
		dir := pi.SessionDir(pi.SessionDirOpts{AgentDir: agentDir, Cwd: cwd, Env: os.Environ()})
		picked, err := pi.Choose(os.Stdin, os.Stderr, pi.Scan(dir, nil))
		if err != nil {
			return err
		}
		session = picked.File
	}
	target, err := pi.Resolve(pi.ResolveOpts{
		SessionDirOpts: pi.SessionDirOpts{AgentDir: agentDir, Cwd: cwd, Env: os.Environ()},
		Continue:       cont, Session: session,
	})
	if err != nil {
		return err
	}
	holder := &lock.Holder{Version: version}
	defer holder.Release()
	if target.File != "" {
		target, err = guardSession(holder, agentDir, target, os.Stdin, os.Stderr)
		if err != nil {
			return err
		}
	}
	dlog, _ := debuglog.Open(filepath.Join(state, "debug.log"), 5<<20)
	defer dlog.Close()

	// the profile's secrets: in Pi's environment at every start and restart, in the shell
	// sessions', and kept current in the running Pi by the bridge (see secrets.Syncer)
	vault := secrets.NewVault(secretsPath(state, agentDir, home))
	if dlog != nil { // nil when the debug log cannot be opened; its methods are nil-safe, assigning a field is not
		dlog.Scrub = langfuse.Chain(vault.Scrub, langfuseScrub(vault, agentDir)) // follows the vault, so a secret added later is hidden in the log too; and the Langfuse keys
	}
	if _, err := os.Stat(vault.Path); err == nil { // a file that exists is kept private; none is made until it is wanted
		if _, err := secrets.Ensure(vault.Path); err != nil {
			dlog.Printf("secrets: %v", err)
		}
	}

	cfg := config.Load(config.Path())
	bridgeArgs := []string{}
	env := pi.ChildEnv(os.Environ())
	srv, bridgeFile := startBridge(state, dlog)
	if srv != nil {
		defer srv.Close()
		bridgeArgs = append(bridgeArgs, "-e", bridgeFile) // first, so the other extensions start from what it set
		env = append(env, srv.Env()...)
		env = append(env, guideEnv(home, cfg, dlog)...)
	}

	app.Version = version
	m := app.New()
	m.DebugLog = dlog                       // the usage window logs which providers it asked, never a credential
	if os.Getenv("CREAMPI_TIMING") == "1" { // UI timing to the debug log; off unless asked
		m.Trace = dlog
	}
	// send hands a message to the UI. Messages that come before the UI knows Pi is up (the bridge's first greeting
	// arrives while Pi is still starting) wait and go out right after that: dropping the greeting would leave
	// the extension without the secrets, so their redaction and the file guard would be off for the whole session.
	out := newOutbox()
	send := out.send
	pip := &piProcess{} // starts behind the window, further down
	var baseEnv envBox  // Pi's environment without the secrets, complete once it is known which Pi runs
	baseEnv.set(env)

	shells := shell.New(shell.Options{
		Env:     func() []string { return vault.Environ(os.Environ()) },
		OnEvent: func(shell.Event) { go send(app.ShellEventMsg{}) },
	}) // sessions end with creampi (quit asks first)
	m.SetShells(shells)
	m.SetShellAgents(func() map[string]shelltool.Agent {
		return shelltool.MergeAgents(config.Load(config.Path()).Shell.Agents)
	})
	var wired *shelltool.Wired
	var syncer *secrets.Syncer
	var broker *secrets.Broker
	if srv != nil {
		wired = shelltool.Wire(srv, shelltool.Config{
			Mgr: shells, Cwd: func() string { return pip.cwd(cwd) }, UI: m.ShellUI(),
			Agents: func() map[string]shelltool.Agent {
				return shelltool.MergeAgents(config.Load(config.Path()).Shell.Agents)
			},
		})
		defer wired.Close()
		syncer = &secrets.Syncer{V: vault, Base: env, Guard: secrets.Dir(state), C: srv}
		broker = &secrets.Broker{V: vault, Sync: syncer, UI: app.SecretAsker{Send: send}}
		srv.Handle("secret.", broker.Handle)
		// Once the session switches are back, Pi gets the complete set of secrets and only then do waiting
		// notices go out: a notice starts an agent turn, and that turn must not run before the variables are in.
		// It runs off the UI goroutine because it waits on the bridge.
		m.SetOnHelloSettled(func() {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if h, ok := srv.Hello(); ok {
					broker.SessionChanged(h.SessionFile)
				}
				if err := syncer.Sync(ctx); err != nil {
					dlog.Printf("secrets: could not send them to Pi: %v", err)
				}
				wired.Hello()
			}()
		})
	}
	if srv != nil {
		go func() {
			for ev := range srv.Events() {
				if ev.Topic == "secret.cancel" { // the agent's tool was aborted: the field closes
					var c struct {
						Name string `json:"name"`
					}
					_ = json.Unmarshal(ev.Data, &c)
					broker.Cancel(c.Name)
					continue
				}
				send(app.BridgeEvent{Topic: ev.Topic, Data: ev.Data})
			}
		}()
	}
	m.SetCwd(cwd)
	m.SetAgentDir(agentDir)
	m.SetSecrets(vault, syncer)
	if _, warns, err := vault.Reload(); err != nil {
		m.AddNotice("warning", "secrets: "+err.Error())
	} else {
		for _, w := range warns {
			m.AddNotice("warning", "secrets file, "+w.String())
		}
	}
	m.LoadConfig()
	chosen := uiTheme
	if chosen == "" {
		chosen = cfg.Theme
	}
	m.SetTheme(chosen)
	graphics, hint := imageSupport(cfg.Images, os.Getenv, tmuxPassthrough)
	m.SetGraphics(graphics, os.Getenv("TMUX") != "")
	m.SetImageHint(hint)
	m.SetSnapshots(snapshot.New())
	m.SetOpenSpec(openspec.New())
	m.SetStateDir(state)
	prog := tea.NewProgram(m)
	m.SetStarting(target.File != "" || target.Fork != "", send)
	// The window opens now and Pi starts behind it: loading its extensions takes a second or more, and longer on a busy machine.
	ctx, stopStart := context.WithCancel(context.Background())
	store := pack.DefaultStore(home, os.Getenv)
	var plan piPlan
	pip.start(ctx, func(ctx context.Context) (proc.Spec, error) {
		workDir := cwd
		if h, err := pi.ReadHeader(target.File); target.File != "" && err == nil && h.Cwd != "" {
			workDir = h.Cwd
		}
		_, _, _ = vault.Reload()
		vars := vault.Set()
		var err error
		plan, err = planPi(ctx, planRequest{Config: cfg, Store: store, AgentDir: agentDir, Cwd: workDir, Home: home,
			Tracing:  tracingOn(agentDir, func(k string) string { return vars[k] }),
			LookPath: exec.LookPath, Get: pack.HTTPGet, Say: func(text string) { prog.Send(app.StartingMsg{Text: text}) }})
		if err != nil {
			return proc.Spec{}, err
		}
		prog.Send(app.StartingMsg{}) // a download is over: Pi starts
		baseEnv.set(append(slices.Clone(env), plan.Env...))
		args := append(slices.Clone(bridgeArgs), plan.Args...)
		if model != "" {
			args = append(args, "--model", resolveModel(plan.Path, baseEnv.get(), model, passthrough, cfg.Models, pi.SignInKinds(agentDir)))
		}
		if name != "" {
			args = append(args, "--name", name)
		}
		return proc.Spec{
			PiPath: plan.Path, Cwd: cwd, Args: append(args, passthrough...),
			EnvFn: func() []string { // read at every start: a secret added during the session is in the next Pi
				_, _, _ = vault.Reload()
				return vault.Environ(baseEnv.get())
			}, Target: target, Diag: dlog,
			OnDiag:    func(level, text string) { send(app.NoticeMsg{Level: level, Text: text}) },
			OnSession: func(_, file string) error { return holder.Switch(file) },
			Ready:     bridgeReady(srv),
			QuitWait:  func() time.Duration { return pi.QuitWait(memoryLoaded(cfg, agentDir), true, os.Environ()) },
			OnClient: func(c *rpc.Client) {
				go func() {
					for rec := range c.Events() {
						send(app.PiEvent{Rec: rec})
					}
				}()
			},
		}, nil
	}, func(runner *proc.Runner, err error) {
		if err != nil {
			prog.Send(app.StartFailedMsg{})
			return
		}
		go func() {
			for c := range runner.Crashed() {
				logCrash(dlog, c)
				send(app.CrashMsg{Err: c.Err, Stderr: c.Stderr})
			}
		}()
		prog.Send(app.StartedMsg{Backend: app.RunnerBackend{R: runner, Locks: holder, Bridge: srv}, Cwd: runner.Cwd(),
			PiPath: plan.Path, Extensions: planExtensions(plan, store, cfg, tracingOn(agentDir), home)})
		for _, n := range plan.Notices {
			send(app.NoticeMsg{Level: "warning", Text: n})
		}
		go store.Prune()
		out.start(prog.Send) // everything that waited goes out now, in order
	})
	defer func() {
		stopStart() // left while Pi was still starting: do not wait for it
		pip.stop()
	}()
	// A terminal hang-up or SIGTERM quits the normal way, so Pi shuts down and
	// the lock is released by the deferred calls.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	go func() {
		if _, ok := <-sigs; ok {
			prog.Send(tea.QuitMsg{})
		}
	}()
	if _, err = prog.Run(); err != nil {
		return err
	}
	return pip.failed()
}

// memoryLoaded reports whether pi-memory is configured, which makes quitting
// wait for its exit summary.
func memoryLoaded(cfg config.File, agentDir string) bool {
	if cfg.Extensions.Own() {
		it, _ := pack.Find("memory")
		return extChoice(cfg).Active(it, false)
	}
	for _, e := range pi.ListExtensions(agentDir) {
		if strings.Contains(e.Name, "pi-memory") {
			return !e.Disabled
		}
	}
	return false
}

// startBridge opens the companion socket and writes the extension file. Any
// failure means "no bridge": creampi still works, minus bridge features.
func startBridge(state string, log *debuglog.Log) (*bridge.Server, string) {
	runDir := filepath.Join(state, "run")
	if x := os.Getenv("XDG_RUNTIME_DIR"); x != "" {
		runDir = filepath.Join(x, "creampi")
	}
	srv, err := bridge.Listen(runDir)
	if err != nil {
		note(log, "bridge disabled: "+err.Error())
		return nil, ""
	}
	file := installedBridge()
	if file == "" {
		file = filepath.Join(state, "creampi-bridge.ts")
		if err := os.WriteFile(file, extension.Bridge, 0o600); err != nil {
			note(log, "bridge disabled: "+err.Error())
			srv.Close()
			return nil, ""
		}
	}
	return srv, file
}

// installedBridge is the copy `creampi install` puts under ~/.local/share/creampi.
func installedBridge() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	p := filepath.Join(home, ".local", "share", "creampi", "creampi-bridge.ts")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// bridgeReady waits a little for the extension's hello after Pi starts. If it
// never comes the UI simply runs without bridge features.
func bridgeReady(srv *bridge.Server) func(context.Context, *rpc.Client) error {
	if srv == nil {
		return nil
	}
	return func(ctx context.Context, _ *rpc.Client) error {
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, _ = srv.WaitHello(wctx, srv.Hellos()-1)
		return nil
	}
}

// logCrash writes Pi's exit and its last stderr lines to the debug log. The
// chat notice goes away with the window; Bun's crash report, which names the
// fault, would be lost with it.
func logCrash(log *debuglog.Log, c proc.Crash) {
	log.Printf("pi exited unexpectedly: %v", c.Err)
	for _, l := range c.Stderr {
		log.Printf("pi stderr: %s", l)
	}
}

func note(log *debuglog.Log, msg string) {
	if log != nil {
		log.Printf("%s", msg)
	}
}

// runInstall copies this binary to ~/.local/bin and the extension to
// ~/.local/share/creampi. It never edits Pi's settings.
func runInstall() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	res, err := install.Run(install.Defaults(home, exe, extension.Bridge, os.Getenv("PATH")))
	fmt.Print(res.Report())
	if err != nil || !config.Load(config.Path()).Extensions.Own() {
		return err
	}
	store := pack.DefaultStore(home, os.Getenv)
	if store.Ready() {
		fmt.Printf("Pi %s and creampi's extensions are installed\n", pack.PiVersion)
		return nil
	}
	fmt.Printf("downloading Pi %s and creampi's extensions (about 100 MB)…\n", pack.PiVersion)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := store.Install(ctx, pack.HTTPGet, nil); err != nil {
		fmt.Printf("not downloaded: %v\nThe first start of creampi tries again.\n", err)
		return nil
	}
	fmt.Println("done")
	return nil
}

// runDoctor prints what it can tell without starting anything. A failure
// exits non-zero so scripts can use it.
func runDoctor(args []string) error {
	dfs := flag.NewFlagSet("creampi doctor", flag.ContinueOnError)
	dfs.Bool("report", false, "print a block for a bug report: versions, system, terminal, findings and extensions")
	dfs.Bool("log", false, "with --report: add the last 40 lines of creampi's debug log (secrets and the home folder hidden)")
	if err := dfs.Parse(args); err != nil {
		return err
	}
	sys := doctor.System(extension.Bridge, version)
	cfg, store := config.Load(config.Path()), pack.DefaultStore(sys.Home, os.Getenv)
	if cfg.Extensions.Own() {
		sys.OwnPi = pack.PiVersion
	}
	fs := doctor.Run(sys)
	exts := extensionFindings(cfg, store, sys.AgentDir, exec.LookPath)
	fs = append(fs, exts...)
	if wantReport, withLog := reportFlags(args); wantReport {
		fmt.Print(buildReport(sys, fs, exts, withLog))
		return nil
	}
	fmt.Print(doctor.Format(fs))
	if doctor.Worst(fs) == doctor.Fail {
		return errors.New("doctor found a problem")
	}
	return nil
}

// reportFlags reads --report and --log from `creampi doctor`'s arguments.
func reportFlags(args []string) (report, log bool) {
	for _, a := range args {
		switch a {
		case "--report", "-report":
			report = true
		case "--log", "-log":
			log = true
		}
	}
	return report, log && report
}

// stateDir is creampi's state folder.
func stateDir() string {
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "creampi")
	}
	return filepath.Join(os.Getenv("HOME"), ".local", "state", "creampi")
}

// imageSupport decides whether thumbnails can be drawn and, if the terminal
// could but tmux will not pass them through, returns a one-time hint.
func imageSupport(mode string, getenv func(string) string, passthrough func() string) (bool, string) {
	switch {
	case kitty.Mode(mode) == kitty.Off:
		return false, "thumbnails are off (Settings → Images), so pictures show as markers"
	case !kitty.Supported(kitty.Mode(mode), getenv):
		return false, "this terminal is not known to draw pictures, so they show as markers; if yours can, set Settings → Images to on"
	case getenv("TMUX") != "" && !kitty.PassthroughOK(passthrough()):
		return false, "pictures show as markers: set `allow-passthrough on` in tmux to see thumbnails"
	}
	return true, ""
}

func tmuxPassthrough() string {
	out, err := exec.Command("tmux", "show", "-gv", "allow-passthrough").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// secretsPath is the secrets file of the agent folder in use (agentdir.FolderKey).
func secretsPath(state, agentDir, home string) string {
	return secrets.Path(state, agentdir.FolderKey(agentDir, home))
}

var errProfiles = errors.New("creampi has one setup now, so there are no profiles to choose. It uses Pi's usual folder (~/.pi/agent); to use another one, set PI_CODING_AGENT_DIR for that start")

// planExtensions are the extensions of creampi's own set as the UI lists them; nil when Pi loads its own.
func planExtensions(p piPlan, st pack.Store, cfg config.File, tracing bool, home string) []pi.Extension {
	if !p.Own {
		return nil
	}
	out := []pi.Extension{}
	for _, it := range pack.Items() {
		if extChoice(cfg).Active(it, tracing) {
			name := it.Package
			if name == "" {
				name = it.ID
			}
			out = append(out, pi.Extension{Name: name, Kind: "creampi", Source: "creampi", Path: st.Root(it)})
		}
	}
	for _, x := range cfg.Extensions.Extra {
		if rest, ok := strings.CutPrefix(x, "~/"); ok {
			x = filepath.Join(home, rest)
		}
		out = append(out, pi.Extension{Name: strings.TrimSuffix(filepath.Base(x), filepath.Ext(x)), Kind: "local", Source: x, Path: x})
	}
	return out
}

// envBox holds an environment that is settled while other goroutines already read it.
type envBox struct {
	mu  sync.Mutex
	env []string
}

func (b *envBox) set(e []string) { b.mu.Lock(); b.env = e; b.mu.Unlock() }
func (b *envBox) get() []string  { b.mu.Lock(); defer b.mu.Unlock(); return b.env }
