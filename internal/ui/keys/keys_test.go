package keys

import (
	"strings"
	"testing"
)

func place(f Focus, s State) string {
	var p []string
	for _, r := range ForPlace(f, s) {
		p = append(p, r.Key+" "+r.Desc)
	}
	return strings.Join(p, " • ")
}

func TestEachPlaceListsItsOwnKeysAndJKOnlyWhereTheyMove(t *testing.T) {
	ed := place(Editor, State{})
	if !strings.Contains(ed, "ctrl+j newline") || !strings.Contains(ed, "enter send") {
		t.Errorf("editor: %s", ed)
	}
	if strings.Contains(ed, "j/k") {
		t.Errorf("the prompt does not move with j/k: %s", ed)
	}
	chat := place(Chat, State{})
	if !strings.Contains(chat, "h j k l move the cursor") || !strings.Contains(chat, "yy a line") || strings.Contains(chat, "newline") {
		t.Errorf("chat: %s", chat)
	}
	dlg := place(Dialog, State{})
	for _, want := range []string{"j/k move", "h/l switch tab", "/ search", "enter choose", "esc close", "ctrl+d/u half a page"} {
		if !strings.Contains(dlg, want) {
			t.Errorf("panel misses %q: %s", want, dlg)
		}
	}
	if kitty := place(Editor, State{KeyboardEnh: true}); !strings.Contains(kitty, "shift+enter newline") || strings.Contains(kitty, "ctrl+j newline") {
		t.Errorf("kitty: %s", kitty)
	}
}

func TestOverlayKeyIsBoundEverywhereUnderAllThreeNames(t *testing.T) {
	var found Action
	for _, a := range Table() {
		if a.ID == "help.more" {
			found = a
		}
	}
	if len(found.Focus) != 0 || found.Key != "ctrl+/" {
		t.Fatalf("%+v", found)
	}
	got := strings.Join(found.Keys, " ")
	for _, k := range []string{"ctrl+/", "ctrl+_", "ctrl+7"} {
		if !strings.Contains(got, k) {
			t.Errorf("missing %s", k)
		}
	}
	for _, a := range Table() {
		for _, k := range a.Keys {
			if k == "ctrl+g" && a.ID == "help.more" {
				t.Error("ctrl+g must not open help any more")
			}
		}
	}
}

func TestNoDuplicateKeysWithinAFocus(t *testing.T) {
	// A key may appear for several actions only if their focuses do not overlap.
	seen := map[string]string{}
	for _, a := range Table() {
		foci := a.Focus
		if len(foci) == 0 {
			foci = []Focus{Editor, Chat, Sidebar, Dialog}
		}
		for _, f := range foci {
			for _, k := range a.Keys {
				id := f.String() + "/" + k
				if prev, dup := seen[id]; dup && prev != a.ID {
					// the Esc priority list (design D7) resolves these
					if k == "esc" || k == "enter" {
						continue
					}
					// ctrl+g forks while the session changed outside creampi and opens the full
					// help otherwise: app.key() checks the outside-change state first
					if k == "ctrl+g" && (prev == "session.fork" && a.ID == "help.more" || prev == "help.more" && a.ID == "session.fork") {
						continue
					}
					// ctrl+r re-opens the session while it changed outside creampi and searches the prompt
					// history otherwise: app.key() checks the outside-change state first here too
					if k == "ctrl+r" && (prev == "session.reopen" && a.ID == "prompt.history" || prev == "prompt.history" && a.ID == "session.reopen") {
						continue
					}
					t.Errorf("%s bound to both %s and %s", id, prev, a.ID)
				}
				seen[id] = a.ID
			}
		}
	}
}

func TestFullHelpListsEverything(t *testing.T) {
	var all []string
	for _, g := range Full() {
		for _, b := range g {
			all = append(all, b.Help().Key)
		}
	}
	joined := strings.Join(all, " ")
	for _, want := range []string{"ctrl+p", "ctrl+l", "f1", "f2", "tab", "h j k l", "y", "ctrl+v", "ctrl+/"} {
		if !strings.Contains(joined, want) {
			t.Errorf("full help misses %s", want)
		}
	}
}

func TestQuestionMarkOnlyWhereTheKeyboardIsNotTyping(t *testing.T) {
	// a prompt can start with ?, so it opens the overlay only in the chat and the sidebar
	for _, a := range Table() {
		for _, k := range a.Keys {
			if k != "?" {
				continue
			}
			for _, f := range a.Focus {
				if f == Editor || f == Dialog {
					t.Errorf("%s binds ? where text is typed (%s)", a.ID, f)
				}
			}
			if len(a.Focus) == 0 {
				t.Errorf("%s binds ? everywhere", a.ID)
			}
		}
	}
}

func TestTheVisualGroupListsTheKeysOfASelection(t *testing.T) {
	var all []string
	for _, r := range VisualRows() {
		all = append(all, r.Key+" "+r.Desc)
	}
	joined := strings.Join(all, " | ")
	for _, want := range []string{"y copy the selection", "esc cancel without copying", "v/V switch", "h j k l extend"} {
		if !strings.Contains(joined, want) {
			t.Errorf("the visual group misses %q: %s", want, joined)
		}
	}
	for _, not := range []string{"expand", "open the picture", "sidebar"} {
		if strings.Contains(joined, not) {
			t.Errorf("%q does not work while selecting: %s", not, joined)
		}
	}
}

func TestAPlacesOwnKeysComeBeforeTheSharedOnes(t *testing.T) {
	rows := ForPlace(Chat, State{})
	idx := func(key string) int {
		for i, r := range rows {
			if r.Key == key {
				return i
			}
		}
		return -1
	}
	if idx("h j k l") < 0 || idx("ctrl+l") < 0 {
		t.Fatalf("rows: %+v", rows)
	}
	if idx("h j k l") > idx("ctrl+l") {
		t.Fatalf("the chat's own h j k l must come before the shared ctrl+l: %+v", rows)
	}
}

func TestTheOverlayShowsEachKeyPairOnce(t *testing.T) {
	for _, r := range ForPlace(Chat, State{}) {
		switch r.Key {
		case "k", "u", "b", "G", "K":
			t.Errorf("%q repeats a pair already shown on the row before", r.Key)
		}
	}
	found := false
	for _, r := range ForPlace(Chat, State{}) {
		found = found || r.Key == "h j k l"
	}
	if !found {
		t.Fatal("h j k l must be listed in the chat")
	}
}
