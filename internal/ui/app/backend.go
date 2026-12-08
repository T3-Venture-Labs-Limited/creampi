package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/mcp"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// Backend is everything the UI needs from Pi. It is an interface so the model
// can be tested without a process.
type Backend interface {
	Call(ctx context.Context, cmd map[string]any) (rpc.Response, error)
	Write(v any) error
	// Restart restarts Pi on the same session; onWait is called if the stop
	// has to wait for extensions to finish.
	Restart(ctx context.Context, onWait func()) error
	// RestartFork restarts Pi on a copy of another session (that session is not
	// written); if it cannot, Pi is started again on the current one.
	RestartFork(ctx context.Context, src string, onWait func()) error
	// PausePi stops Pi as a quit does, keeping the session lock, and ResumePi starts it again on the same
	// session. Between them Pi's own files can be replaced (`/update pi`).
	PausePi(onWait func())
	ResumePi(ctx context.Context) error
	// Shutdown stops Pi for good; onWait is called when the wait starts.
	Shutdown(onWait func())
	// SessionFile is the open session's file ("" if unknown).
	SessionFile() string
	// Reopen makes Pi load the same session file again (picks up outside writes).
	Reopen(ctx context.Context) error
	// Clone copies the current branch into a new session and follows it
	// (the lock moves to the new file).
	Clone(ctx context.Context) error
	// Switch opens another session file. The lock moves only after Pi accepts.
	Switch(ctx context.Context, path string) error
	// NewSession starts a fresh session.
	NewSession(ctx context.Context) error
	// Fork branches from an earlier user message and returns its text.
	Fork(ctx context.Context, entryID string) (string, error)
	// Rename sets the session display name.
	Rename(ctx context.Context, name string) error
	// CanNavigate reports whether in-place tree moves are available (bridge).
	CanNavigate() bool
	// CanRenameOther reports whether sessions that are not open can be renamed (bridge).
	CanRenameOther() bool
	// CanMove reports whether the session can move to another folder (bridge).
	CanMove() bool
	// CanOverride reports whether session-only skill and memory switches work (bridge).
	CanOverride() bool
	// SetSessionOverrides replaces the bridge's session-only switches.
	SetSessionOverrides(ctx context.Context, skillsOff []string, memoryOff bool) (MemoryState, error)
	// MemoryInjected returns the memory block of the last request.
	MemoryInjected(ctx context.Context) (InjectedMemory, error)
	// ContextSupport says whether the companion can report the sizes of what a request is built from.
	ContextSupport() ContextSupport
	// ContextSizes asks the companion for those sizes: names, paths and character counts, never text.
	ContextSizes(ctx context.Context) (ContextSizes, error)
	// Inventory returns the tool names Pi has and the MCP servers extensions registered (bridge).
	Inventory(ctx context.Context) (Inventory, error)
	// CanSetTools says whether the bridge can change this session's active tools now.
	CanSetTools() bool
	// SetTools makes exactly these tools active in the running session.
	SetTools(ctx context.Context, names []string) ([]string, error)
	// CanReload reports whether Pi can reload extensions in place (bridge).
	CanReload() bool
	// Reload makes Pi re-read settings, packages, extensions and skills in place.
	Reload(ctx context.Context) error
	// CanControlSubagents reports whether pi-subagents answered the bridge's probe.
	CanControlSubagents() bool
	// Subagents sends status, steer, stop, interrupt or resume to pi-subagents.
	Subagents(ctx context.Context, method string, params map[string]any) (json.RawMessage, error)
	// MoveSession moves the conversation into target and follows it.
	MoveSession(ctx context.Context, target string) error
	// RenameFile renames a session that is not open, through Pi's own code.
	RenameFile(ctx context.Context, file, name string) error
	// Navigate moves the session to an entry in place.
	Navigate(ctx context.Context, entryID string, summarize bool) (cancelled bool, err error)
	// CanLogin reports whether in-window sign-in works: the companion extension is connected and
	// this Pi has the internals it needs (the bridge's auth.login feature).
	CanLogin() bool
	// AuthProviders lists the providers Pi offers for sign-in, with their status.
	AuthProviders(ctx context.Context) ([]AuthProvider, error)
	// AuthLogin starts Pi's sign-in flow for a provider ("oauth" or "api_key"). Its steps arrive as
	// BridgeEvents (auth.event, auth.prompt, auth.done).
	AuthLogin(ctx context.Context, provider, method string) (loginID string, err error)
	// AuthAnswer answers a prompt of a sign-in. The value is never logged.
	AuthAnswer(ctx context.Context, loginID, promptID, value string) error
	// AuthCancel stops a sign-in.
	AuthCancel(ctx context.Context, loginID string) error
	// AuthLogout removes a provider's stored credentials.
	AuthLogout(ctx context.Context, provider string) error
	// Complete asks the running Pi for an answer with its own providers and sign-ins, adding nothing
	// to the session. onText gets the text so far. bridge.ErrNoModelCalls means the
	// companion cannot do it.
	Complete(ctx context.Context, call bridge.ModelCall, onText func(string)) (string, error)
	// CanComplete reports whether Complete can work: the companion is connected and new enough.
	CanComplete() bool
}

// AuthStatus is whether Pi holds a credential for a provider and where it came from.
type AuthStatus struct {
	Configured bool   `json:"configured"`
	Source     string `json:"source"` // "stored", "runtime", "environment", ...
	Label      string `json:"label"`  // the environment variable's name, for "environment"
	OAuth      bool   `json:"oauth"`  // a stored subscription sign-in, not a stored key
}

// AuthProvider is one provider Pi can sign in to.
type AuthProvider struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	OAuth        bool       `json:"oauth"`
	OAuthName    string     `json:"oauthName"`
	Subscription bool       `json:"subscription"`
	APIKey       bool       `json:"apiKey"`
	Status       AuthStatus `json:"status"`
}

// RunnerBackend adapts a proc.Runner. Locks, if set, follows session changes.
type RunnerBackend struct {
	R      *proc.Runner
	Locks  *lock.Holder
	Bridge *bridge.Server // nil when the companion extension is not available
}

func (b RunnerBackend) Call(ctx context.Context, cmd map[string]any) (rpc.Response, error) {
	return b.R.Client().Call(ctx, cmd)
}
func (b RunnerBackend) Write(v any) error { return b.R.Client().Write(v) }
func (b RunnerBackend) Restart(ctx context.Context, onWait func()) error {
	return b.R.Restart(ctx, onWait)
}
func (b RunnerBackend) RestartFork(ctx context.Context, src string, onWait func()) error {
	return b.R.RestartFork(ctx, src, onWait)
}
func (b RunnerBackend) PausePi(onWait func()) {
	if onWait == nil {
		b.R.Pause()
		return
	}
	b.R.Pause(onWait)
}
func (b RunnerBackend) ResumePi(ctx context.Context) error { return b.R.Resume(ctx) }
func (b RunnerBackend) Shutdown(onWait func())             { b.R.Stop(onWait) }
func (b RunnerBackend) SessionFile() string                { return b.R.SessionFile() }

func (b RunnerBackend) Reopen(ctx context.Context) error {
	file := b.R.SessionFile()
	if err := b.switchCall(ctx, map[string]any{"type": "switch_session", "sessionPath": file}); err != nil {
		return err
	}
	return b.R.Sync(ctx)
}

func (b RunnerBackend) Clone(ctx context.Context) error {
	if err := b.switchCall(ctx, map[string]any{"type": "clone"}); err != nil {
		return err
	}
	if err := b.R.Sync(ctx); err != nil {
		return err
	}
	if b.Locks != nil {
		return b.Locks.Switch(b.R.SessionFile())
	}
	return nil
}

// switchCall sends a session-changing command and turns an extension veto into an error.
func (b RunnerBackend) switchCall(ctx context.Context, cmd map[string]any) error {
	resp, err := b.R.Client().Call(ctx, cmd)
	if err != nil {
		return err
	}
	var d struct {
		Cancelled bool `json:"cancelled"`
	}
	if json.Unmarshal(resp.Data, &d) == nil && d.Cancelled {
		return errors.New("an extension cancelled the change")
	}
	return nil
}

func (b RunnerBackend) Cwd() string { return b.R.Cwd() }

func (b RunnerBackend) follow(ctx context.Context, cmd map[string]any) error {
	if err := b.switchCall(ctx, cmd); err != nil {
		return err
	}
	if err := b.R.Sync(ctx); err != nil {
		return err
	}
	if b.Locks != nil {
		return b.Locks.Switch(b.R.SessionFile())
	}
	return nil
}

func (b RunnerBackend) Switch(ctx context.Context, path string) error {
	if b.Locks != nil {
		if err := b.Locks.Switch(path); err != nil {
			return err
		}
	}
	if err := b.switchCall(ctx, map[string]any{"type": "switch_session", "sessionPath": path}); err != nil {
		return err
	}
	return b.R.Sync(ctx)
}

func (b RunnerBackend) NewSession(ctx context.Context) error {
	return b.follow(ctx, map[string]any{"type": "new_session"})
}

func (b RunnerBackend) Fork(ctx context.Context, entryID string) (string, error) {
	resp, err := b.R.Client().Call(ctx, map[string]any{"type": "fork", "entryId": entryID})
	if err != nil {
		return "", err
	}
	var d struct {
		Text      string `json:"text"`
		Cancelled bool   `json:"cancelled"`
	}
	_ = json.Unmarshal(resp.Data, &d)
	if d.Cancelled {
		return "", errors.New("an extension cancelled the change")
	}
	if err := b.R.Sync(ctx); err != nil {
		return "", err
	}
	if b.Locks != nil {
		if err := b.Locks.Switch(b.R.SessionFile()); err != nil {
			return "", err
		}
	}
	return d.Text, nil
}

func (b RunnerBackend) Rename(ctx context.Context, name string) error {
	_, err := b.R.Client().Call(ctx, map[string]any{"type": "set_session_name", "name": name})
	return err
}

func (b RunnerBackend) CanNavigate() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("tree.navigate")
}

func (b RunnerBackend) CanRenameOther() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("session.rename")
}

func (b RunnerBackend) CanControlSubagents() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("subagents.control")
}

func (b RunnerBackend) Subagents(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if !b.CanControlSubagents() {
		return nil, bridge.ErrNoBridge
	}
	return b.Bridge.Call(ctx, "subagents."+method, params)
}

func (b RunnerBackend) CanReload() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("reload")
}

func (b RunnerBackend) Reload(ctx context.Context) error {
	if !b.CanReload() {
		return bridge.ErrNoBridge
	}
	return b.Bridge.Reload(ctx, func(id string) error {
		_, err := b.R.Client().Call(ctx, map[string]any{"type": "prompt", "message": "/creampi-run " + id})
		return err
	})
}

func (b RunnerBackend) CanOverride() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("skills.session") && h.Has("memory.session")
}

func (b RunnerBackend) SetSessionOverrides(ctx context.Context, skillsOff []string, memoryOff bool) (MemoryState, error) {
	if !b.CanOverride() {
		return MemoryState{}, bridge.ErrNoBridge
	}
	if skillsOff == nil {
		skillsOff = []string{}
	}
	if _, err := b.Bridge.Call(ctx, "skills.session", map[string]any{"paths": skillsOff}); err != nil {
		return MemoryState{}, err
	}
	raw, err := b.Bridge.Call(ctx, "memory.session", map[string]any{"off": memoryOff})
	if err != nil {
		return MemoryState{}, err
	}
	var st MemoryState
	_ = json.Unmarshal(raw, &st)
	return st, nil
}

func (b RunnerBackend) CanSetTools() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("tools.set")
}

func (b RunnerBackend) SetTools(ctx context.Context, names []string) ([]string, error) {
	if !b.CanSetTools() {
		return nil, bridge.ErrNoBridge
	}
	if names == nil {
		names = []string{}
	}
	raw, err := b.Bridge.Call(ctx, "tools.set", map[string]any{"tools": names})
	if err != nil {
		return nil, err
	}
	var v struct {
		Active []string `json:"active"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.Active, nil
}

func (b RunnerBackend) Inventory(ctx context.Context) (Inventory, error) {
	if b.Bridge == nil {
		return Inventory{}, bridge.ErrNoBridge
	}
	raw, err := b.Bridge.Call(ctx, "inventory", nil)
	if err != nil {
		return Inventory{}, err
	}
	var v struct {
		Tools      []string   `json:"tools"`
		ToolInfo   []ToolInfo `json:"toolInfo"`
		McpServers []struct {
			Name          string          `json:"name"`
			Config        json.RawMessage `json:"config"`
			ExtensionPath string          `json:"extensionPath"`
		} `json:"mcpServers"`
	}
	_ = json.Unmarshal(raw, &v)
	inv := Inventory{Tools: v.Tools, ToolInfo: v.ToolInfo}
	for _, r := range v.McpServers {
		inv.MCP = append(inv.MCP, mcp.Registered{Name: r.Name, Config: string(r.Config), ExtensionPath: r.ExtensionPath})
	}
	return inv, nil
}

func (b RunnerBackend) MemoryInjected(ctx context.Context) (InjectedMemory, error) {
	if b.Bridge == nil {
		return InjectedMemory{}, bridge.ErrNoBridge
	}
	raw, err := b.Bridge.Call(ctx, "memory.injected", nil)
	if err != nil {
		return InjectedMemory{}, err
	}
	var im InjectedMemory
	_ = json.Unmarshal(raw, &im)
	return im, nil
}

func (b RunnerBackend) CanMove() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("worktree.move")
}

func (b RunnerBackend) MoveSession(ctx context.Context, target string) error {
	if !b.CanMove() {
		return bridge.ErrNoBridge
	}
	res, err := b.Bridge.WorktreeMove(ctx, target, func(id string) error {
		_, err := b.R.Client().Call(ctx, map[string]any{"type": "prompt", "message": "/creampi-run " + id})
		return err
	})
	if err != nil {
		return err
	}
	if res.Cancelled {
		return errors.New("an extension cancelled the move")
	}
	if err := b.R.Sync(ctx); err != nil {
		return err
	}
	if b.Locks != nil {
		return b.Locks.Switch(b.R.SessionFile())
	}
	return nil
}

func (b RunnerBackend) RenameFile(ctx context.Context, file, name string) error {
	if !b.CanRenameOther() {
		return bridge.ErrNoBridge
	}
	_, err := b.Bridge.Call(ctx, "session.rename", map[string]any{"path": file, "name": name})
	return err
}

func (b RunnerBackend) Navigate(ctx context.Context, entryID string, summarize bool) (bool, error) {
	if !b.CanNavigate() {
		return false, bridge.ErrNoBridge
	}
	cancelled, err := b.Bridge.Navigate(ctx, entryID, summarize, func(id string) error {
		_, err := b.R.Client().Call(ctx, map[string]any{"type": "prompt", "message": "/creampi-run " + id})
		return err
	})
	if err != nil {
		return false, err
	}
	return cancelled, b.R.Sync(ctx)
}

// MemoryState is the bridge's answer to a memory switch. Supported is nil until
// a request has been seen, and false for a request format creampi cannot adjust.
type MemoryState struct {
	Off       bool   `json:"off"`
	Supported *bool  `json:"supported"`
	Shape     string `json:"shape"`
}

// Inventory is what the bridge reports about tools and MCP servers.
type Inventory struct {
	Tools    []string
	ToolInfo []ToolInfo
	MCP      []mcp.Registered
}

// ToolInfo is one tool Pi has registered and whether the model is told about it.
type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Exposure    string `json:"exposure"`
	Namespace   string `json:"namespace"`
	Active      bool   `json:"active"`
}

// InjectedMemory is the memory block seen in the last model request.
type InjectedMemory struct {
	Block *struct {
		Text     string `json:"text"`
		Chars    int    `json:"chars"`
		Cut      bool   `json:"cut"`
		Stripped bool   `json:"stripped"`
	} `json:"block"`
	Shape string `json:"shape"`
}

func (b RunnerBackend) CanComplete() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("model.complete")
}

func (b RunnerBackend) Complete(ctx context.Context, call bridge.ModelCall, onText func(string)) (string, error) {
	if b.Bridge == nil {
		return "", bridge.ErrNoModelCalls
	}
	return b.Bridge.Complete(ctx, call, onText)
}

func (b RunnerBackend) CanLogin() bool {
	if b.Bridge == nil {
		return false
	}
	h, ok := b.Bridge.Hello()
	return ok && h.Has("auth.login")
}

func (b RunnerBackend) AuthProviders(ctx context.Context) ([]AuthProvider, error) {
	if !b.CanLogin() {
		return nil, bridge.ErrNoBridge
	}
	raw, err := b.Bridge.Call(ctx, "auth.providers", nil)
	if err != nil {
		return nil, err
	}
	var d struct {
		Providers []AuthProvider `json:"providers"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, errors.New("unreadable provider list")
	}
	return d.Providers, nil
}

func (b RunnerBackend) AuthLogin(ctx context.Context, provider, method string) (string, error) {
	if !b.CanLogin() {
		return "", bridge.ErrNoBridge
	}
	raw, err := b.Bridge.Call(ctx, "auth.login.start", map[string]any{"provider": provider, "method": method})
	if err != nil {
		return "", err
	}
	var d struct {
		LoginID string `json:"loginId"`
	}
	if json.Unmarshal(raw, &d) != nil || d.LoginID == "" {
		return "", errors.New("Pi did not start the sign-in")
	}
	return d.LoginID, nil
}

// AuthAnswer sends the user's answer to a prompt. The value travels in the request only; nothing
// here builds a message from it.
func (b RunnerBackend) AuthAnswer(ctx context.Context, loginID, promptID, value string) error {
	if !b.CanLogin() {
		return bridge.ErrNoBridge
	}
	_, err := b.Bridge.Call(ctx, "auth.login.answer", map[string]any{"loginId": loginID, "promptId": promptID, "value": value})
	return err
}

func (b RunnerBackend) AuthCancel(ctx context.Context, loginID string) error {
	if !b.CanLogin() {
		return bridge.ErrNoBridge
	}
	_, err := b.Bridge.Call(ctx, "auth.login.cancel", map[string]any{"loginId": loginID})
	return err
}

func (b RunnerBackend) AuthLogout(ctx context.Context, provider string) error {
	if !b.CanLogin() {
		return bridge.ErrNoBridge
	}
	_, err := b.Bridge.Call(ctx, "auth.logout", map[string]any{"provider": provider})
	return err
}

// ContextSupport is whether the companion can say what a request is built from.
type ContextSupport int

const (
	ContextNoBridge  ContextSupport = iota // no companion is connected
	ContextOldBridge                       // connected, but it does not announce context.sizes
	ContextReady
)

// Sized is a name (a file's path, a skill's, tool's or section's name) and its size in characters.
type Sized struct {
	Name  string `json:"name"`
	Chars int    `json:"chars"`
}

// ContextSizes is what the companion reports about the last model request. Nothing in it is text from
// the prompt, a context file or a tool's declaration.
type ContextSizes struct {
	Seen     bool    `json:"seen"`     // a model request has been made since this session started
	Shape    string  `json:"shape"`    // the request format, "" when unknown
	System   int     `json:"system"`   // the system prompt as sent, in characters
	Tools    []Sized `json:"tools"`    // each tool's declaration; nil when the format cannot be measured
	Memory   int     `json:"memory"`   // the injected memory block, inside System
	Files    []Sized `json:"files"`    // each context file, inside System
	Skills   []Sized `json:"skills"`   // each skill's entry, inside System
	Sections []Sized `json:"sections"` // each section an extension added, inside System
}

func (b RunnerBackend) ContextSupport() ContextSupport {
	if b.Bridge == nil {
		return ContextNoBridge
	}
	h, ok := b.Bridge.Hello()
	switch {
	case !ok:
		return ContextNoBridge
	case !h.Has("context.sizes"):
		return ContextOldBridge
	}
	return ContextReady
}

func (b RunnerBackend) ContextSizes(ctx context.Context) (ContextSizes, error) {
	if b.ContextSupport() != ContextReady {
		return ContextSizes{}, bridge.ErrNoBridge
	}
	raw, err := b.Bridge.Call(ctx, "context.sizes", nil)
	if err != nil {
		return ContextSizes{}, err
	}
	var cs ContextSizes
	if err := json.Unmarshal(raw, &cs); err != nil {
		return ContextSizes{}, err
	}
	return cs, nil
}

// typedMarker is an optional backend ability: tell the companion extension that the user typed a prompt,
// so a tracing extension in the Pi process can tell a person's prompt from another program's. Only a hash is sent.
type typedMarker interface {
	MarkTyped(ctx context.Context, text string) error
}

// MarkTyped marks text as typed by the user; bridge.ErrNoBridge without the companion's input.typed feature.
func (b RunnerBackend) MarkTyped(ctx context.Context, text string) error {
	if b.Bridge == nil {
		return bridge.ErrNoBridge
	}
	if h, ok := b.Bridge.Hello(); !ok || !h.Has("input.typed") {
		return bridge.ErrNoBridge
	}
	sum := sha256.Sum256([]byte(text))
	_, err := b.Bridge.Call(ctx, "input.typed", map[string]any{"sha256": hex.EncodeToString(sum[:])})
	return err
}
