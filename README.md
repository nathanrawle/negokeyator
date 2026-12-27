# negokeyator

A terminal viewer for keybindings, predicted conflicts, and the layers that capture
or transform keyboard input. It uses Go and Bubble Tea, with separate tmux and
Herdr profiles.

## Build and run

Requires Go 1.26 to build. With Go's default `GOTOOLCHAIN=auto`, an older Go
installation downloads the project toolchain without replacing the system Go.
The compiled executable does not require a Go runtime.

```bash
go build -o bin/negokeyator ./cmd/negokeyator
./bin/negokeyator
./bin/negokeyator --profile herdr --app nvim
./bin/negokeyator --profile tmux --tmux-target '%1'
```

For convenient shell access, explicitly install the executable:

```bash
mkdir -p "$HOME/.local/bin"
install -m 755 bin/negokeyator "$HOME/.local/bin/negokeyator"
```

The application does not edit source configurations, install integrations,
start a tmux server, or launch configured Neovim/Zsh instances to collect maps.
It invokes known read-only tool commands with bounded output and timeouts.

## Navigation

The initial view contains all bindings; inactive applications/modes are muted.
Selecting a binding shows its capture chain and source evidence. Press Enter for
full details and scroll with j/k. Small terminals show a resize prompt.

| Key | Action |
| --- | --- |
| j/k, arrows, Page Up/Down | Select a binding |
| / | Search keys, source, action, mode, or status |
| Esc | Leave search; clear the query when not editing |
| f | Toggle conflicts-only filtering |
| s | Cycle source filter |
| n | Select no multiplexer, tmux, or Herdr |
| a | Select Neovim or Zsh |
| m | Cycle editor mode or shell keymap |
| b | Cycle Neovim buffer; 0 shows global mappings only |
| t | Cycle multiplexer key table/mode |
| w | Cycle AeroSpace mode |
| d | Source coverage, timestamps, and diagnostics |
| r | Refresh collection |
| p | Key tester preview |
| ? | Help |
| q | Quit |

Context controls describe a scenario; they do not switch the actual applications
or modes. The app intentionally never treats tmux and Herdr as concurrently
active in these profiles. A prefix sequence can still be blocked by a global
shortcut on its second or later key.

Statuses use both labels and colors (`NO_COLOR=1` disables color):

- **Captured:** an earlier active layer claims the input, or a runtime map
  overrides a native/global map.
- **Transformed:** an earlier layer rewrites the event.
- **Conditional/uncertain:** runtime conditions, global precedence, or missing
  upstream coverage prevent a definitive prediction.
- **Available:** no known capture in the collected coverage; delivery is untested.
- **Inactive:** the application, mode, or buffer is outside the selected context.

## Sources and coverage

| Source | Evidence and limits |
| --- | --- |
| AeroSpace | Loaded JSON configuration, with file fallback when the API is unavailable. Mode is selected in the UI. |
| Ghostty | Config-resolved defaults/overrides and explicit flags/includes. Reload, search, and selection state are unverified. |
| tmux | Effective session prefixes and all live key tables. Inspect a specific pane/session with `--tmux-target`. Shell/format conditions remain conditional. |
| Herdr | Resolved config plus defaults from the installed executable. Current client reload state and hard-coded modal keys are unverified. |
| Neovim | Global and loaded-buffer maps from a selected live socket or saved export, plus native modifier/navigation defaults. Unloaded plugin contexts and the entire Vim command grammar are not enumerated. |
| Zsh | Explicit export from the current configured shell, including main-map aliases, widgets, and string bindings; range definitions are not expanded. |
| macOS | Explicit enabled symbolic shortcuts from the preference plist. Missing implicit system defaults, app-menu shortcuts, and global precedence are not enumerated. |

A configured, saved, partial, or unavailable source is labeled accordingly. Saved
exports are snapshots, not ongoing monitoring. The source panel shows the scope
and limitations of each collector. Bindings are never executed to learn what
an arbitrary callback or conditional shell command does.

### Neovim

Query a running editor directly using its Unix socket:

```bash
negokeyator --nvim-socket /path/from/nvim/servername --profile herdr
```

Inside Neovim, `:echo v:servername` shows the socket. The repository provides a
Lua helper that exports loaded mappings and the socket for later refreshes:

```vim
:lua dofile("/Users/nathan/Code/negokeyator/integrations/negokeyator.lua").export()
```

For installation independent of the checkout path, obtain the helper with
`negokeyator init nvim` and save/source it explicitly. It does not change maps,
load plugins, or read buffer contents. It records loaded-buffer IDs so local
Telescope/LSP mappings can be inspected in the correct context.

### Zsh

Load the integration and explicitly export from your current shell:

```zsh
source <(negokeyator init zsh)
negokeyator-export-zsh
negokeyator --app zsh
```

Run the export again after shell maps change. It writes only binding/widget
records to `${XDG_STATE_HOME:-$HOME/.local/state}/negokeyator/zsh.json` with private
permissions. Neovim's helper uses `nvim.json` in the same directory.

## Key tester

Press p to preview the selected prediction, then Enter to open a ten-second raw
capture window. Toggle enhanced keyboard reporting with e before starting.
The viewer releases its own input handling while the tester runs.

```bash
negokeyator probe --seconds 10
negokeyator probe --enhanced --seconds 10 --expected 'Ctrl+Alt+;'
```

The tester displays raw bytes, decoded keys, protocol, and the actual terminal
environment. It handles common legacy, CSI, SS3, CSI-u, and Kitty reports; unknown
sequences retain their raw bytes. Legacy aliases such as Tab/Ctrl+I are shown as
ambiguous rather than collapsed into one identity. Baseline requests no new
reporting mode; an outer multiplexer may already use an enhanced protocol.

OS/terminal/multiplexer shortcuts remain active during testing. The app never
synthesizes keystrokes. Missing input cannot identify which upstream layer
captured it, and testing this app's terminal does not execute Neovim mappings.
The window ends automatically so no key needs to be reserved for exiting the
tester. Terminal settings and requested reporting modes are restored on return,
including errors and handled interrupts. SIGKILL cannot perform cleanup.

## Settings and snapshots

Optional settings are read from
`${XDG_CONFIG_HOME:-$HOME/.config}/negokeyator/config.toml`:

```toml
# Override only paths that differ from platform defaults.
herdr_config = "~/.config/herdr/config.toml"
aerospace_config = "~/.config/aerospace/aerospace.toml"
ghostty_config = "~/.config/ghostty/config"
# ghostty_binary = "/Applications/Ghostty.app/Contents/MacOS/ghostty"
# nvim_socket = "/absolute/path/to/socket"
# tmux_target = "%1"
# snapshots = ["~/bindings.json"]
# state_dir = "~/.local/state/negokeyator"
```

`HERDR_CONFIG_PATH` and `XDG_CONFIG_HOME` are respected. Explicit CLI socket and
tmux target flags override settings. Use `--config PATH` for another settings file.

```bash
negokeyator collect --json
negokeyator collect --output /tmp/bindings.json
negokeyator --offline --snapshot /tmp/bindings.json
negokeyator --offline --snapshot testdata/demo.json --profile herdr
```

Snapshots use schema version 1: a collection timestamp and sources containing
bindings, provenance, coverage, version, diagnostics, and their own timestamps.
Imports can be repeated. Live queries take priority; snapshots supply unavailable
sources. Imported sources are labeled saved, except that partial and unavailable
sources keep those labels and carry a saved-export diagnostic. `--offline` performs no live queries. Source actions may contain local
paths or command text, so review exports before sharing them.

## Development

```bash
go test ./...
go test -race ./...
go vet ./...
python3 tests/pty_check.py bin/negokeyator
python3 tests/runtime_check.py
go build -o bin/negokeyator ./cmd/negokeyator
```

The PTY check uses Python's standard library for test orchestration only; Python
is not an application dependency. Core analysis and parser fixtures run through
Go's test runner. Develop on a working branch and commit meaningful units.

macOS is the first supported platform. The Go app and terminal tester also build
on Linux; macOS-only collectors report their absence there. No network service,
database, or background daemon is required.
