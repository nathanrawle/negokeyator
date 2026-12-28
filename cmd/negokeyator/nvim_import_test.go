package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"negokeyator/internal/collect"
	"negokeyator/internal/model"
)

func TestNvimImportsNormalizeLHS(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nvim.json")
	raw := `{"schema_version":1,"sources":[{"name":"nvim","status":"live","coverage":"Fixture","bindings":[
		{"source":"nvim","lhs":"<M-N>","action":"from lhs","mode":"n","buffer":7,"effect":"capture"},
		{"source":"nvim","lhs":"<C-x>","sequence":["ctrl+y"],"action":"from sequence","mode":"n","effect":"capture"},
		{"source":"nvim","action":"no keys","mode":"n","effect":"capture"}]}]}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := offline([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	collector := &collect.Collector{Config: collect.Config{StateDir: dir}}
	for name, s := range map[string]model.Source{"offline": snapshot.Sources[4], "saved": collector.Nvim(context.Background())} {
		if s.Name != "nvim" || s.Status != "saved" || s.Coverage != "Fixture" {
			t.Fatalf("%s: provenance lost: %+v", name, s)
		}
		if len(s.Bindings) != 2+len(collect.NvimDefaults()) {
			t.Fatalf("%s: got %d bindings", name, len(s.Bindings))
		}
		if b := s.Bindings[0]; b.Keys() != "alt+shift+n" || b.Buffer != 7 {
			t.Errorf("%s: lhs not converted: %+v", name, b)
		}
		if b := s.Bindings[1]; b.Keys() != "ctrl+y" {
			t.Errorf("%s: lhs overrode sequence: %+v", name, b)
		}
		for _, b := range s.Bindings {
			if b.LHS != "" {
				t.Errorf("%s: lhs retained: %+v", name, b)
			}
		}
	}
}
