package model

import (
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	for raw, want := range map[string]string{"C-M-h": "ctrl+alt+h", "ctrl+alt+semicolon": "ctrl+alt+;", "<M-N>": "alt+shift+n", "C--": "ctrl+-", "<C-\\>": "ctrl+\\", "super+arrow_left": "cmd+left", "BTab": "shift+tab", "ctrl+alt+colon": "ctrl+alt+:", "alt++": "alt++", "+": "+", " ": "space", "digit_1": "1", "ctrl+digit_1": "ctrl+1"} {
		if got := Normalize(raw); got != want {
			t.Errorf("%q: %q != %q", raw, got, want)
		}
	}
	if Normalize("<C-I>") == Normalize("<Tab>") {
		t.Fatal("protocol-dependent identities collapsed")
	}
}
func TestVimSequence(t *testing.T) {
	if got := VimSequence("<C-w><C-l>"); !reflect.DeepEqual(got, []string{"ctrl+w", "ctrl+l"}) {
		t.Fatal(got)
	}
}
