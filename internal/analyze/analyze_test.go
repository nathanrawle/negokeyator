package analyze

import (
	"negokeyator/internal/model"
	"testing"
)

func b(source, key, action string) model.Binding {
	return model.Binding{Source: source, Sequence: []string{key}, Action: action, Effect: "capture"}
}
func TestCaptureAndExclusiveProfiles(t *testing.T) {
	target := b("nvim", "ctrl+o", "jump back")
	target.Mode = "n"
	all := []model.Binding{target, b("herdr", "ctrl+o", "cycle pane"), b("tmux", "ctrl+j", "pane 1")}
	c := model.DefaultContext()
	c.Multiplexer = "herdr"
	if got := Evaluate(target, all, c).Status; got != "captured" {
		t.Fatal(got)
	}
	c.Multiplexer = "tmux"
	if got := Evaluate(target, all, c).Status; got != "available" {
		t.Fatal(got)
	}
	if got := Evaluate(all[1], all, c).Status; got != "inactive" {
		t.Fatal(got)
	}
}
func TestPrefixSuffixIntercept(t *testing.T) {
	target := b("herdr", "ctrl+\\", "rename")
	target.Sequence = append(target.Sequence, "alt+t")
	target.Scope = "sequence"
	c := model.DefaultContext()
	c.Multiplexer = "herdr"
	if got := Evaluate(target, []model.Binding{target, b("aerospace", "alt+t", "workspace T")}, c).Status; got != "captured" {
		t.Fatal(got)
	}
}
func TestTransformationAndUncertainty(t *testing.T) {
	target := b("tmux", "ctrl+\\", "resize")
	target.Sequence = append(target.Sequence, "alt+left")
	target.Scope = "sequence"
	transform := b("ghostty", "alt+left", "esc:b")
	transform.Effect = "transform"
	transform.Output = []string{"alt+b"}
	c := model.DefaultContext()
	c.Multiplexer = "tmux"
	if got := Evaluate(target, []model.Binding{target, transform}, c).Status; got != "transformed" {
		t.Fatal(got)
	}
	transform.Effect = "conditional"
	transform.Condition = "selection active"
	if got := Evaluate(target, []model.Binding{target, transform}, c).Status; got != "conditional/uncertain" {
		t.Fatal(got)
	}
}
func TestModesAndLocalOverride(t *testing.T) {
	target := b("nvim", "ctrl+k", "next error")
	target.Mode = "n"
	local := target
	local.Buffer = 4
	local.Action = "picker preview"
	c := model.DefaultContext()
	c.Buffer = 4
	if got := Evaluate(target, []model.Binding{target, local}, c).Status; got != "captured" {
		t.Fatal(got)
	}
	c.NvimMode = "i"
	if got := Evaluate(target, []model.Binding{target, local}, c).Status; got != "inactive" {
		t.Fatal(got)
	}
}
func TestGlobalAmbiguity(t *testing.T) {
	target := b("nvim", "alt+p", "harpoon")
	if got := Evaluate(target, []model.Binding{target, b("aerospace", "alt+p", "workspace"), b("macos", "alt+p", "system")}, model.DefaultContext()).Status; got != "conditional/uncertain" {
		t.Fatal(got)
	}
}

func TestNativeOverridesAndModalFocus(t *testing.T) {
	native := b("nvim", "ctrl+k", "native command")
	native.Mode = "n"
	native.Scope = "builtin"
	mapping := native
	mapping.Scope = "global"
	mapping.Action = "next quickfix error"
	c := model.DefaultContext()
	if got := Evaluate(native, []model.Binding{native, mapping}, c).Status; got != "captured" {
		t.Fatal(got)
	}
	c.Multiplexer = "herdr"
	c.HerdrMode = "navigate"
	if got := Evaluate(mapping, []model.Binding{mapping}, c).Status; got != "inactive" {
		t.Fatal(got)
	}
}

func TestLegacyAliasIsUncertain(t *testing.T) {
	target := b("nvim", "tab", "snippet next")
	target.Mode = "i"
	c := model.DefaultContext()
	c.NvimMode = "i"
	c.Multiplexer = "tmux"
	if got := Evaluate(target, []model.Binding{target, b("tmux", "ctrl+i", "outer action")}, c).Status; got != "conditional/uncertain" {
		t.Fatal(got)
	}
}

func TestSameSourceCollisionIsVisible(t *testing.T) {
	target := b("herdr", "ctrl+o", "next pane")
	other := b("herdr", "ctrl+o", "other action")
	c := model.DefaultContext()
	c.Multiplexer = "herdr"
	if got := Evaluate(target, []model.Binding{target, other}, c).Status; got != "conditional/uncertain" {
		t.Fatal(got)
	}
}
