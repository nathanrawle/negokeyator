package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"negokeyator/integrations"
	"negokeyator/internal/collect"
	"negokeyator/internal/model"
	"negokeyator/internal/probe"
	"negokeyator/internal/tui"
)

const version = "0.1.0"

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, collect.Expand(v)); return nil }
func writeSnapshot(path string, s model.Snapshot) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".negokeyator-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	if _, err = file.Write(append(raw, '\n')); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func offline(files []string) (model.Snapshot, error) {
	result := model.Snapshot{SchemaVersion: 1, CollectedAt: time.Now().UTC()}
	sources := map[string]model.Source{}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			return result, err
		}
		var snapshot model.Snapshot
		if err = json.Unmarshal(raw, &snapshot); err != nil {
			return result, err
		}
		if snapshot.SchemaVersion != 1 {
			return result, fmt.Errorf("unsupported snapshot schema %d in %s", snapshot.SchemaVersion, path)
		}
		for _, s := range snapshot.Sources {
			old, ok := sources[s.Name]
			if !ok || s.CollectedAt.After(old.CollectedAt) {
				s.Status = "saved"
				sources[s.Name] = s
			}
		}
	}
	for _, name := range []string{"aerospace", "ghostty", "tmux", "herdr", "nvim", "zsh", "macos"} {
		if s, ok := sources[name]; ok {
			if name == "nvim" {
				raw, _ := json.Marshal(s)
				parsed, err := collect.ParseNvim(raw)
				if err != nil {
					return result, err
				}
				s = parsed
			}
			result.Sources = append(result.Sources, s)
		} else {
			result.Sources = append(result.Sources, model.Source{Name: name, Status: "unavailable", Coverage: "Not supplied in offline snapshots.", CollectedAt: result.CollectedAt})
		}
	}
	return result, nil
}
func run(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("negokeyator " + version)
		return nil
	}
	command := "view"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command = args[0]
		args = args[1:]
	}
	if command == "version" {
		fmt.Println("negokeyator " + version)
		return nil
	}
	if command == "init" {
		if len(args) != 1 {
			return errors.New("usage: negokeyator init zsh|nvim")
		}
		switch args[0] {
		case "zsh":
			fmt.Print(integrations.Zsh)
		case "nvim":
			fmt.Print(integrations.Neovim)
		default:
			return errors.New("integration must be zsh or nvim")
		}
		return nil
	}
	if !slices.Contains([]string{"view", "collect", "probe", "import-zsh"}, command) {
		return fmt.Errorf("unknown command %q", command)
	}
	flags := flag.NewFlagSet("negokeyator "+command, flag.ContinueOnError)
	configPath := flags.String("config", "", "settings TOML path")
	socket := flags.String("nvim-socket", "", "query a running Neovim Unix socket")
	profile := flags.String("profile", "none", "none, tmux, or herdr")
	app := flags.String("app", "nvim", "nvim or zsh")
	mode := flags.String("mode", "n", "Neovim mode: n/i/x/s/o/c/t")
	target := flags.String("tmux-target", "", "tmux session or pane to inspect")
	off := flags.Bool("offline", false, "use supplied snapshots without live queries")
	output := flags.String("output", "", "write JSON snapshot to this path")
	flags.Bool("json", false, "emit JSON (collect always emits JSON)")
	seconds := flags.Float64("seconds", 10, "probe duration, 0.1–60 seconds")
	enhanced := flags.Bool("enhanced", false, "request enhanced reporting during probe")
	expected := flags.String("expected", "", "selected binding/prediction for probe display")
	var snapshots list
	flags.Var(&snapshots, "snapshot", "snapshot import path; repeat for multiple sources")
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), "negokeyator — inspect keybindings and predicted captures\n\nCommands: view (default), collect, probe, import-zsh, init zsh|nvim, version\n\nTUI: / search, f conflicts, n multiplexer, a app, m mode, Enter details, ? help\n\n")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if !slices.Contains([]string{"none", "tmux", "herdr"}, *profile) || !slices.Contains([]string{"nvim", "zsh"}, *app) || !slices.Contains([]string{"n", "i", "x", "s", "o", "c", "t"}, *mode) {
		return errors.New("invalid profile, app, or Neovim mode")
	}
	if *configPath != "" {
		if _, err := os.Stat(collect.Expand(*configPath)); err != nil {
			return err
		}
	}
	cfg, err := collect.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *socket != "" {
		cfg.NvimSocket = *socket
	}
	if *target != "" {
		cfg.TmuxTarget = *target
	}
	cfg.Snapshots = append(cfg.Snapshots, snapshots...)
	if len(cfg.Snapshots) > 0 {
		if _, err := offline(cfg.Snapshots); err != nil {
			return fmt.Errorf("snapshot import: %w", err)
		}
	}
	switch command {
	case "import-zsh":
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 8<<20+1))
		if err != nil {
			return err
		}
		if len(raw) > 8<<20 {
			return errors.New("shell export exceeds 8 MiB")
		}
		source := collect.ParseZsh(string(raw))
		if len(source.Bindings) == 0 {
			return errors.New("no bindings found in Zsh export")
		}
		path := *output
		if path == "" {
			path = filepath.Join(cfg.StateDir, "zsh.json")
		}
		return writeSnapshot(collect.Expand(path), model.Snapshot{SchemaVersion: 1, CollectedAt: source.CollectedAt, Sources: []model.Source{source}})
	case "probe":
		if math.IsNaN(*seconds) || math.IsInf(*seconds, 0) || *seconds < 0.1 || *seconds > 60 {
			return errors.New("probe duration must be between 0.1 and 60 seconds")
		}
		_, err := probe.Open(ctx, os.Stdout, probe.Options{Duration: time.Duration(*seconds * float64(time.Second)), Enhanced: *enhanced, Expected: *expected})
		return err
	}
	collector := collect.New(cfg)
	var load tui.Load = collector.Collect
	if *off {
		if len(cfg.Snapshots) == 0 {
			return errors.New("--offline requires at least one --snapshot")
		}
		snapshot, err := offline(cfg.Snapshots)
		if err != nil {
			return err
		}
		load = func(context.Context) model.Snapshot { return snapshot }
	}
	if command == "collect" {
		snapshot := load(ctx)
		if *output != "" {
			return writeSnapshot(collect.Expand(*output), snapshot)
		}
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(snapshot)
	}
	context := model.DefaultContext()
	context.Multiplexer = *profile
	context.App = *app
	context.NvimMode = *mode
	_, err = tea.NewProgram(tui.New(ctx, load, context), tea.WithContext(ctx)).Run()
	return err
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "negokeyator:", err)
		os.Exit(1)
	}
}
