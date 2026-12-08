package subagents

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// The fixtures are pi-subagents 0.73.1's real completion texts, with paths and ids made neutral.
func notice(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/notices/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseNoticeReadsTheRealFailureTexts(t *testing.T) {
	cases := map[string][]Failure{
		"background-failed.txt": {{Key: "eeee1111-0000-0000-0000-000000000000", Agent: "reviewer",
			Err: `400 {"type":"error","error":{"type":"invalid_request_error","message":"Claude Code 2.1.280 does not support this model; version 2.1.290 or newer is required. Run 'claude update', or update the Claude desktop app, then try again.","details":{"error_code":"claude_code_version_too_old"}},"request_id":"req_0001"}`}},
		"foreground-failed.txt": {{Key: "/home/user/.pi/agent/sessions/--home-user-project--/s1/run-0/session.jsonl", Agent: "worker",
			Err: "Acceptance rejected: Required criterion 'criterion-1' was reported as not-satisfied."}},
		"workflow-child-failed.txt":       {{Key: "ffff2222-0000-0000-0000-000000000000", Agent: "writer", Err: "Subagent timed out after 1800000ms."}},
		"completed-with-failed-child.txt": {{Key: "cccc3333-0000-0000-0000-000000000000", Agent: "review"}},
		"completed.txt":                   nil,
	}
	for name, want := range cases {
		got := ParseNotice(notice(t, name))
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %#v\nwant %#v", name, got, want)
		}
		if Failed(notice(t, name)) != (want != nil) {
			t.Errorf("%s: Failed = %v", name, !(want != nil))
		}
	}
}

func TestParseNoticeEdgeCases(t *testing.T) {
	// no run id and no session: no key, so the caller does not merge it with anything
	got := ParseNotice("Workflow child failed: **repair**\nWorkflow run: w1\nError: lane.key 'writer' does not match workflow key 'repair'.\nStatus: workflow still running")
	if len(got) != 1 || got[0].Key != "" || got[0].Err != "lane.key 'writer' does not match workflow key 'repair'." {
		t.Fatalf("%#v", got)
	}
	// "unavailable" is not a run id
	got = ParseNotice("Background tasks completed (1): **workflow**\n\nChild runs: x=unavailable (failed)")
	if len(got) != 1 || got[0].Key != "" || got[0].Agent != "x" {
		t.Fatalf("%#v", got)
	}
	// a failed run with no output
	got = ParseNotice("Background task failed: **scout**\n\n(no output)\n\nRetention-managed async directory: /x/r1")
	if len(got) != 1 || got[0].Err != "" || got[0].Key != "r1" {
		t.Fatalf("%#v", got)
	}
	// a failed head that also lists itself in Child runs is one failure
	got = ParseNotice("Background task failed: **workflow**\n\nError: boom\n\nRetention-managed async directory: /x/r1\nChild runs: a=r2 (failed)")
	if len(got) != 2 || got[0].Err != "boom" || got[1].Key != "r2" {
		t.Fatalf("%#v", got)
	}
	for _, s := range []string{"", "Background task paused: **x**", "worker failed: tests did not pass", "text mentioning Background task failed: **x**"} {
		if Failed(s) {
			t.Errorf("%q read as a failure", s)
		}
	}
	if !strings.HasPrefix(ParseNotice(notice(t, "background-failed.txt"))[0].Err, "400 ") {
		t.Fatal("the error is the summary's first line")
	}
}
