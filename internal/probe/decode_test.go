package probe

import "testing"

func TestDecodeProtocolsAndAliases(t *testing.T) {
	for _, test := range []struct{ raw, key, eventType string }{{"\x1b[58;7u", "ctrl+alt+:", "press"}, {"\x1b[1;7D", "ctrl+alt+left", "press"}, {"\x1bb", "alt+b", "press"}, {"\x1b[57364;1u", "f1", "press"}, {"\x1bOP", "f1", "press"}, {"\x1c", "ctrl+\\", "press"}, {"\x1b[97;5:3u", "ctrl+a", "release"}} {
		events := Decode([]byte(test.raw))
		if len(events) != 1 || events[0].Key != test.key || events[0].Type != test.eventType {
			t.Errorf("%q: %#v", test.raw, events)
		}
	}
	e := Decode([]byte("\t"))[0]
	if len(e.Aliases) != 2 || e.Aliases[0] != "tab" || e.Aliases[1] != "ctrl+i" {
		t.Fatal(e)
	}
	if got := Decode([]byte("j\x1b[A\x1b[107;7u")); len(got) != 3 {
		t.Fatal(got)
	}
}
