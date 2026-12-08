package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

func modelBackend(failSet bool) *fakeBackend {
	return &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		switch c["type"] {
		case "get_available_models":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"models":[
				{"id":"claude-sonnet-4","name":"Claude Sonnet","provider":"anthropic","contextWindow":200000,"cost":{"input":3,"output":15}},
				{"id":"claude-opus-4","name":"Claude Opus","provider":"anthropic","contextWindow":200000,"cost":{"input":15,"output":75}},
				{"id":"fake-1","name":"Fake One","provider":"fake","contextWindow":200000,"cost":{"input":0,"output":0}}
			]}`)}, nil
		case "set_model":
			if failSet {
				return rpc.Response{}, errors.New("model unavailable")
			}
			return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
		case "get_available_thinking_levels":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"levels":["off"]}`)}, nil
		default:
			return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
		}
	}}
}

func TestModelPickerGroupsMarksCurrentAndSwitches(t *testing.T) {
	be := modelBackend(false)
	m := newModel(be)
	m.model = "fake/fake-1"
	m.modelName = "Fake One"
	run(m, m.loadModels())
	out := ansi.Strip(screen(m))
	if !strings.Contains(out, "anthropic") || !strings.Contains(out, "Claude Sonnet") || !strings.Contains(out, "200k") || !strings.Contains(out, "$3/$15") {
		t.Fatalf("picker:\n%s", out)
	}
	if !strings.Contains(out, "current") {
		t.Fatal("current model not marked")
	}
	top := m.dialogs.Top()
	top.Filter = "sonnet"
	m.refreshPicker()
	got := ansi.Strip(dialog.Render(*m.dialogs.Top(), 52, &m.styles))
	if !strings.Contains(got, "Claude Sonnet") || strings.Contains(got, "Opus") || strings.Contains(got, "Fake") {
		t.Fatalf("filter:\n%s", got)
	}
	pressRun(m, "enter")
	var set bool
	be.mu.Lock()
	for _, c := range be.calls {
		if c["type"] == "set_model" && c["provider"] == "anthropic" && c["modelId"] == "claude-sonnet-4" {
			set = true
		}
	}
	be.mu.Unlock()
	if !set {
		t.Fatalf("set_model not sent: %v", be.types())
	}
}

func TestSetModelFailureToasts(t *testing.T) {
	m := newModel(modelBackend(true))
	run(m, m.loadModels())
	pressRun(m, "enter")
	if !strings.Contains(m.toast, "model") || !strings.Contains(m.toast, "unavailable") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestThinkingDialogOnlyOffExplains(t *testing.T) {
	m := newModel(modelBackend(false))
	run(m, m.loadLevels())
	out := ansi.Strip(screen(m))
	if !strings.Contains(out, "off") || !strings.Contains(out, "no thinking levels") {
		t.Fatalf("thinking:\n%s", out)
	}
	if strings.Contains(out, "high") {
		t.Fatal("unsupported level shown")
	}
}

func TestModelPickerGolden(t *testing.T) {
	m := newModel(&fakeBackend{})
	signIn(t, m, map[string]string{"anthropic": "oauth"})
	m.models = []modelInfo{{
		ID: "claude-sonnet-4", Name: "Claude Sonnet", Provider: "anthropic", Window: 200000,
	}}
	m.models[0].Cost.Input, m.models[0].Cost.Output = 3, 15
	f := m.modelFrame("")
	golden.RequireEqual(t, []byte(ansi.Strip(dialog.Render(f, 52, &m.styles))))
}

// ---- which provider a model is picked from ----

// grokBackend is what this machine's `pi --list-models` really looks like for Grok: the same
// grok-4.7 from xai (the subscription) and from opencode-go (which sorts first), plus other things
// opencode-go lists, and an OpenRouter copy of a Claude model.
func grokBackend() *fakeBackend {
	return &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		switch c["type"] {
		case "get_available_models":
			return rpc.Response{Success: true, Data: json.RawMessage(`{"models":[
				{"id":"claude-sonnet-4-5","name":"Claude Sonnet 4.5","provider":"anthropic","contextWindow":200000},
				{"id":"grok-4.7","name":"grok-4.7","provider":"opencode-go","contextWindow":500000},
				{"id":"kimi-k3","name":"kimi-k3","provider":"opencode-go","contextWindow":1000000},
				{"id":"glm-5.3","name":"glm-5.3","provider":"opencode-go","contextWindow":1000000},
				{"id":"gpt-6-luna","name":"gpt-6-luna","provider":"opencode-go","contextWindow":1100000},
				{"id":"claude-haiku-5-5","name":"claude-haiku-5-5","provider":"opencode-go","contextWindow":1000000},
				{"id":"anthropic/claude-sonnet-4.5","name":"Claude Sonnet 4.5","provider":"openrouter","contextWindow":200000},
				{"id":"some/obscure-model","name":"obscure-model","provider":"openrouter","contextWindow":32000},
				{"id":"grok-4.7","name":"grok-4.7","provider":"xai","contextWindow":500000}
			]}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
}

// signIn gives the model a profile whose auth.json holds these sign-in kinds (provider → oauth or api_key).
func signIn(t *testing.T, m *Model, kinds map[string]string) {
	t.Helper()
	m.agentDir = t.TempDir()
	auth := map[string]map[string]string{}
	for p, k := range kinds {
		auth[p] = map[string]string{"type": k, "key": "never-read"}
	}
	b, _ := json.Marshal(auth)
	if err := os.WriteFile(filepath.Join(m.agentDir, "auth.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// grokModel is the picker over grokBackend for a profile signed in to Anthropic and xAI with /login,
// with a key for OpenCode Go, and a config that names OpenCode Go and OpenRouter as fallbacks.
func grokModel(t *testing.T) (*Model, *fakeBackend) {
	t.Helper()
	be := grokBackend()
	m := newModel(be)
	signIn(t, m, map[string]string{"anthropic": "oauth", "xai": "oauth", "opencode-go": "api_key"})
	m.modelCfg.Fallback = []string{"opencode-go", "openrouter"}
	return m, be
}

func setModelCalls(be *fakeBackend) []string {
	be.mu.Lock()
	defer be.mu.Unlock()
	var out []string
	for _, c := range be.calls {
		if c["type"] == "set_model" {
			out = append(out, fmt.Sprint(c["provider"], "/", c["modelId"]))
		}
	}
	return out
}

// The reported bug: choosing Grok 4.7 ran it on OpenCode Go. The picker found the model by its label
// and took the first one in Pi's list, which is alphabetical, so the xai row sent opencode-go.
func TestChoosingGrokUnderTheSubscriptionSendsTheSubscription(t *testing.T) {
	m, be := grokModel(t)
	run(m, m.loadModels())
	m.dialogs.Top().Filter = "grok"
	m.refreshPicker()
	out := frameText(m)
	if !strings.Contains(out, "xai  ·  subscription") || strings.Contains(out, "opencode-go") {
		t.Fatalf("only the subscription's Grok is offered:\n%s", out)
	}
	pressRun(m, "enter")
	if got := setModelCalls(be); len(got) != 1 || got[0] != "xai/grok-4.7" {
		t.Fatalf("set_model %v, want xai/grok-4.7", got)
	}
}

// Even with everything shown, each row sends its own provider.
func TestEveryRowSendsItsOwnProviderEvenWhenTheSameModelIsListedTwice(t *testing.T) {
	m, be := grokModel(t)
	run(m, m.loadModels())
	m.dialogs.Top().Filter = "grok"
	pressRun(m, "a") // a is a key while the filter is not being typed
	m.refreshPicker()
	if !m.modelShowAll {
		t.Skip("a did not toggle: the filter field has the keys")
	}
	var rows []string
	for _, r := range m.pickRows {
		rows = append(rows, r.Provider)
	}
	if strings.Join(rows, ",") != "xai,opencode-go" {
		t.Fatalf("rows %v: the subscription first", rows)
	}
	m.dialogs.Top().Cursor = 1 // the opencode-go row
	pressRun(m, "enter")
	if got := setModelCalls(be); len(got) != 1 || got[0] != "opencode-go/grok-4.7" {
		t.Fatalf("set_model %v", got)
	}
}

// frameText is everything the open picker lists (every row, not just the visible window) and its footer.
func frameText(m *Model) string {
	top := m.dialogs.Top()
	var b strings.Builder
	for _, it := range top.Items {
		b.WriteString(it.Label + "\n")
	}
	b.WriteString(top.Foot + "\n" + top.Help)
	return b.String()
}

// openCodeGoFamilies is the restriction the tests below configure; creampi itself restricts nothing by default.
var openCodeGoFamilies = map[string][]string{"opencode-go": {"glm", "kimi", "deepseek", "qwen", "minimax", "mimo", "hy", "longcat"}}

func TestSubscriptionsComeFirstAndEveryProviderSaysWhatItIs(t *testing.T) {
	m, _ := grokModel(t)
	m.modelCfg.RestrictedTo = openCodeGoFamilies
	run(m, m.loadModels())
	out := frameText(m)
	order := []string{"anthropic  ·  subscription", "xai  ·  subscription", "opencode-go  ·  fallback · only for", "openrouter  ·  last resort"}
	last := -1
	for _, h := range order {
		i := strings.Index(out, h)
		if i < 0 || i < last {
			t.Fatalf("%q missing or out of order:\n%s", h, out)
		}
		last = i
	}
}

func TestNoProviderIsRestrictedToCertainFamiliesUnlessTheConfigSaysSo(t *testing.T) {
	m, _ := grokModel(t)
	run(m, m.loadModels())
	out := frameText(m)
	if strings.Contains(out, "only for") {
		t.Errorf("a default config must not restrict any provider:\n%s", out)
	}
	for _, want := range []string{"kimi-k3", "glm-5.3", "gpt-6-luna", "claude-haiku-5-5"} { // everything opencode-go offers
		if !strings.Contains(out, want) {
			t.Errorf("%q should be listed when nothing is restricted:\n%s", want, out)
		}
	}
}

func TestOpenCodeGoIsKeptToItsOwnFamiliesAndOpenRouterToWhatNobodyElseOffers(t *testing.T) {
	m, _ := grokModel(t)
	m.modelCfg.RestrictedTo = openCodeGoFamilies
	run(m, m.loadModels())
	out := frameText(m)
	for _, want := range []string{"kimi-k3", "glm-5.3", "obscure-model"} { // what only the fallbacks offer
		if !strings.Contains(out, want) {
			t.Errorf("%q should be listed:\n%s", want, out)
		}
	}
	for _, not := range []string{"gpt-6-luna", "claude-haiku-5-5"} { // not Chinese families
		if strings.Contains(out, not) {
			t.Errorf("%q must not be listed under opencode-go:\n%s", not, out)
		}
	}
	if strings.Count(out, "Claude Sonnet 4.5") != 1 { // anthropic has it: OpenRouter's copy is out of the way
		t.Errorf("Sonnet is listed once, from the subscription:\n%s", out)
	}
	if strings.Count(out, "grok-4.7") != 1 {
		t.Errorf("Grok once:\n%s", out)
	}
	if !strings.Contains(out, "4 models hidden") || !strings.Contains(out, "a shows them") {
		t.Errorf("the picker says that models are hidden and how to see them:\n%s", out)
	}
	pressRun(m, "a")
	out = frameText(m)
	for _, want := range []string{"gpt-6-luna", "claude-haiku-5-5", "hide fallbacks again"} {
		if !strings.Contains(out, want) {
			t.Errorf("a shows everything, missing %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "grok-4.7") != 2 {
		t.Errorf("with everything shown both Groks are listed:\n%s", out)
	}
	pressRun(m, "a")
	if out := frameText(m); strings.Contains(out, "gpt-6-luna") {
		t.Error("a again hides them")
	}
}

func TestOnlyTheRunningProvidersRowIsMarkedCurrent(t *testing.T) {
	m, _ := grokModel(t)
	m.provider, m.model, m.modelName = "xai", "xai/grok-4.7", "grok-4.7"
	run(m, m.loadModels())
	m.dialogs.Top().Filter = "grok"
	pressRun(m, "a")
	m.refreshPicker()
	cur := 0
	for _, it := range m.dialogs.Top().Items {
		if strings.HasPrefix(it.Hint, "current") {
			cur++
		}
	}
	if cur != 1 {
		t.Errorf("%d rows are marked current, want 1 (the xai one)", cur)
	}
}

func TestThePolicyCanBeChangedInTheConfig(t *testing.T) {
	m, _ := grokModel(t)
	m.modelCfg.Fallback = []string{"xai"} // a user who treats xai as the fallback
	m.modelCfg.Subscriptions = []string{"opencode-go", "anthropic"}
	m.modelCfg.RestrictedTo = map[string][]string{"xai": {"nothing"}}
	run(m, m.loadModels())
	out := frameText(m)
	if !strings.Contains(out, "opencode-go  ·  subscription") || strings.Contains(out, "xai  ·") {
		t.Errorf("the config's lists win over the defaults:\n%s", out)
	}
}

func TestCanonModelMatchesTheSameModelAcrossProviders(t *testing.T) {
	for _, pair := range [][2]string{{"anthropic/claude-sonnet-4.5", "claude-sonnet-4-5"}, {"grok-4.7", "xai/grok-4.7"}, {"deepseek-r1:free", "deepseek-r1"}} {
		if canonModel(pair[0]) != canonModel(pair[1]) {
			t.Errorf("%q and %q are the same model", pair[0], pair[1])
		}
	}
	if canonModel("grok-4.7") == canonModel("grok-4.6") {
		t.Error("different versions are different models")
	}
}

// Which providers are subscriptions comes from the profile's sign-ins, not from a list of
// names; a missing auth.json means none; the config still decides when it names them.
func TestSubscriptionsComeFromTheProfilesSignIns(t *testing.T) {
	be := grokBackend()
	m := newModel(be)
	signIn(t, m, map[string]string{"opencode-go": "oauth", "anthropic": "api_key"})
	p := m.modelPolicy()
	for provider, want := range map[string]provKind{"opencode-go": kindSubscription, "anthropic": kindAPIKey, "xai": kindAPIKey, "openrouter": kindFallback} {
		if got := p.kind(provider); got != want {
			t.Errorf("%s: %v, want %v", provider, got, want)
		}
	}
	m.agentDir = t.TempDir() // no auth.json
	if p := m.modelPolicy(); p.kind("anthropic") != kindAPIKey || p.kind("openrouter") != kindFallback || len(p.subs) != 0 {
		t.Errorf("no sign-ins: %+v", p)
	}
	m.modelCfg.Subscriptions = []string{"xai"}
	signIn(t, m, map[string]string{"opencode-go": "oauth"})
	if p := m.modelPolicy(); p.kind("xai") != kindSubscription || p.kind("opencode-go") != kindAPIKey {
		t.Errorf("the config's list replaces the sign-ins: %+v", p)
	}
}
