package settings

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPathEscapesADotInsideASegmentAndSegmentsGivesItBack(t *testing.T) {
	for _, tc := range []struct {
		parts []string
		want  string
	}{
		{[]string{"compaction", "enabled"}, "compaction.enabled"},
		{[]string{"compaction", "modelOverrides", "anthropic/claude-opus-5-5", "reserveTokens"}, `compaction.modelOverrides.anthropic/claude-opus-5-5.reserveTokens`},
		{[]string{"compaction", "modelOverrides", "openai-codex/gpt-5.6-luna", "reserveTokens"}, `compaction.modelOverrides.openai-codex/gpt-5\.6-luna.reserveTokens`},
		{[]string{"subagents", "agentOverrides", "code-analysis.scout", "model"}, `subagents.agentOverrides.code-analysis\.scout.model`},
		{[]string{"a", `we*ird?|#@`}, `a.we\*ird\?\|\#\@`},
		{[]string{"back\\slash"}, `back\\slash`},
	} {
		got := Path(tc.parts...)
		if got != tc.want {
			t.Errorf("Path(%q) = %q, want %q", tc.parts, got, tc.want)
		}
		if back := Segments(got); !reflect.DeepEqual(back, tc.parts) {
			t.Errorf("Segments(%q) = %q, want %q", got, back, tc.parts)
		}
	}
}

// A model with a dot in its name is one key in the file, and the file is otherwise untouched.
func TestWritingAPerModelCompactionOverrideAndAnAgentOverrideWithDotsInTheirNames(t *testing.T) {
	const doc = "{\n  \"defaultThinkingLevel\": \"low\",\n  \"compaction\": {\"enabled\": true}\n}\n"
	e, s := newEnv(t, doc, ``)
	model := Path("compaction", "modelOverrides", "openai-codex/gpt-5.6-luna", "reserveTokens")
	agent := Path("subagents", "agentOverrides", "code-analysis.scout", "model")
	if err := s.Save([]Edit{
		{Layer: User, Key: model, Value: 400000},
		{Layer: User, Key: agent, Value: "openai/gpt-5.6-luna"},
	}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	got := readStr(t, filepath.Join(e.agent, "settings.json"))
	for _, want := range []string{
		`"openai-codex/gpt-5.6-luna":{"reserveTokens":400000}`,
		`"code-analysis.scout":{"model":"openai/gpt-5.6-luna"}`,
		`"defaultThinkingLevel": "low"`,
		`"enabled": true`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if strings.Contains(got, `"gpt-5"`) || strings.Contains(got, `"code-analysis":`) {
		t.Errorf("a dot split the name into levels:\n%s", got)
	}
	// and it reads back through the same path, with its provenance
	if v := s.Get(model); !v.Found || v.Raw.Int() != 400000 || v.Source.Layer != User {
		t.Errorf("read back %+v", v)
	}
	if v := s.Get(agent); !v.Found || v.String() != "openai/gpt-5.6-luna" {
		t.Errorf("read back %+v", v)
	}
	// reset removes just that one key
	if err := s.Save([]Edit{{Layer: User, Key: model, Delete: true}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	after := readStr(t, filepath.Join(e.agent, "settings.json"))
	if strings.Contains(after, "reserveTokens") || !strings.Contains(after, "code-analysis.scout") {
		t.Errorf("reset removed the wrong thing:\n%s", after)
	}
}

// compaction.reserveTokens is a count, not a token: its value is shown.
func TestATokenCountIsNotHiddenAsASecretButAKeyStillIs(t *testing.T) {
	_, s := newEnv(t, `{"compaction":{"reserveTokens":32768,"keepRecentTokens":1000},"apiKey":"sk-123","httpProxy":"http://proxy.local:3128","tokenCounter":true}`, ``)
	if got := DisplayValue("compaction.reserveTokens", s.Get("compaction.reserveTokens").Raw); got != "32768" {
		t.Errorf("reserveTokens shows %q", got)
	}
	if got := DisplayValue("compaction.keepRecentTokens", s.Get("compaction.keepRecentTokens").Raw); got != "1000" {
		t.Errorf("keepRecentTokens shows %q", got)
	}
	if got := DisplayValue("tokenCounter", s.Get("tokenCounter").Raw); got != "true" {
		t.Errorf("a switch shows %q", got)
	}
	if got := DisplayValue("apiKey", s.Get("apiKey").Raw); got != Hidden {
		t.Errorf("a key shows %q", got)
	}
	// the schema marks the proxy as secret, whatever its value looks like
	if got := DisplayValue("httpProxy", s.Get("httpProxy").Raw); got != Hidden {
		t.Errorf("httpProxy shows %q", got)
	}
}

// A base key is already a path: only the segments added to it are escaped.
func TestJoinEscapesTheNewSegmentsButNotTheBaseKey(t *testing.T) {
	got := Join("compaction.modelOverrides", "openai-codex/gpt-5.6-luna", "reserveTokens")
	if want := `compaction.modelOverrides.openai-codex/gpt-5\.6-luna.reserveTokens`; got != want {
		t.Fatalf("Join = %q, want %q", got, want)
	}
	if got != Path("compaction", "modelOverrides", "openai-codex/gpt-5.6-luna", "reserveTokens") {
		t.Fatal("Join and Path must agree")
	}
	// and the file gets nested objects, not a key with a dot in it
	const doc = "{\n  \"compaction\": {\"enabled\": true}\n}\n"
	e, s := newEnv(t, doc, ``)
	if err := s.Save([]Edit{{Layer: User, Key: got, Value: 1}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if file := readStr(t, filepath.Join(e.agent, "settings.json")); strings.Contains(file, `"compaction.modelOverrides"`) || !strings.Contains(file, `"modelOverrides":{"openai-codex/gpt-5.6-luna":{"reserveTokens":1}}`) {
		t.Fatalf("file:\n%s", file)
	}
}
