package bridge

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

type shapeResult struct {
	Shape    string `json:"shape"`
	Recorded *struct {
		Chars    int  `json:"chars"`
		Cut      bool `json:"cut"`
		HasLemon bool `json:"hasLemon"`
	} `json:"recorded"`
	Gone      bool  `json:"gone"`
	BaseKept  bool  `json:"baseKept"`
	OtherKept *bool `json:"otherBlockKept"`
	Returned  bool  `json:"returned"`
}

// The real extension is driven by a fake Pi object, so the memory switch is
// checked against request formats no local provider produces (Anthropic system
// blocks, Responses instructions and input). Needs Node 22.6+ (type stripping).
func TestMemorySwitchHandlesEveryKnownRequestFormat(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	ext, _ := filepath.Abs("../../extension/creampi-bridge.ts")
	script, _ := filepath.Abs("../../testdata/node/bridge_shapes.mjs")
	out, err := exec.Command(node, "--no-warnings", script, ext).Output()
	if err != nil {
		t.Skipf("node could not run the extension (%v): needs Node 22.6+", err)
	}
	var got map[string]shapeResult
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for name, shape := range map[string]string{
		"chat": "chat-messages", "chatParts": "chat-messages", "developer": "chat-messages",
		"anthropicString": "anthropic-system", "anthropicBlocks": "anthropic-system",
		"instructions": "instructions", "responsesInput": "responses-input",
	} {
		r := got[name]
		if r.Shape != shape || !r.Gone || !r.BaseKept || !r.Returned || r.Recorded == nil || !r.Recorded.HasLemon {
			t.Errorf("%s: %+v", name, r)
		}
	}
	if r := got["anthropicBlocks"]; r.OtherKept == nil || !*r.OtherKept {
		t.Errorf("another system block was removed with the memory: %+v", r)
	}
	if r := got["noMemory"]; r.Returned || r.Recorded != nil || !r.BaseKept {
		t.Errorf("a request without memory must pass through untouched: %+v", r)
	}
	// a format creampi cannot adjust is reported, never changed
	if r := got["unknown"]; r.Shape != "unknown" || r.Returned || r.Gone {
		t.Errorf("unknown format: %+v", r)
	}
	if !got["chat"].Recorded.Cut {
		t.Error("the cut marker at the end of the block was not noticed")
	}
}
