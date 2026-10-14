package probe

import "testing"

func TestDecodeProtocolsAndAliases(t *testing.T) {
	for _, test := range []struct{ raw, key string }{{"\x1b[58;7u", "ctrl+alt+:"}, {"\x1b[1;7D", "ctrl+alt+left"}, {"\x1bb", "alt+b"}, {"\x1b[57364;1u", "f1"}, {"\x1bOP", "f1"}, {"\x1c", "ctrl+\\"}, {"\x1b[97;5:3u", "ctrl+a"}} {
		events := Decode([]byte(test.raw))
		if len(events) != 1 || events[0].Key != test.key {
			t.Errorf("%q: %#v", test.raw, events)
		}
	}
	e := Decode([]byte("\t"))[0]
	if len(e.Aliases) != 2 {
		t.Fatal(e)
	}
	if got := Decode([]byte("j\x1b[A\x1b[107;7u")); len(got) != 3 {
		t.Fatal(got)
	}
}
