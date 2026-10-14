package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInvalidArgumentsNeverStartTerminalUI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, args := range [][]string{{"--profile", "both"}, {"probe", "--seconds", "NaN"}, {"probe", "--seconds", "0"}} {
		if err := run(context.Background(), args); err == nil {
			t.Fatal(args)
		}
	}
}
func TestInvalidSnapshotFailsBeforeLiveCollection(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	path := filepath.Join(tmp, "invalid.json")
	if err := os.WriteFile(path, []byte(`{"schema_version":99,"sources":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), []string{"collect", "--snapshot", path})
	if err == nil || !strings.Contains(err.Error(), "unsupported snapshot schema") {
		t.Fatal(err)
	}
}
