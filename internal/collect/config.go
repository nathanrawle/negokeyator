package collect

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type Config struct {
	AeroSpace     string   `toml:"aerospace_config"`
	Ghostty       string   `toml:"ghostty_config"`
	GhosttyBinary string   `toml:"ghostty_binary"`
	Herdr         string   `toml:"herdr_config"`
	NvimSocket    string   `toml:"nvim_socket"`
	TmuxTarget    string   `toml:"tmux_target"`
	Snapshots     []string `toml:"snapshots"`
	StateDir      string   `toml:"state_dir"`
}

func Expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		h, _ := os.UserHomeDir()
		p = filepath.Join(h, p[2:])
	}
	return p
}
func XDG(variable, fallback string) string {
	if p := os.Getenv(variable); p != "" {
		return p
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, fallback)
}
func DefaultConfig() Config {
	base := XDG("XDG_CONFIG_HOME", ".config")
	h := filepath.Join(base, "herdr/config.toml")
	if v := os.Getenv("HERDR_CONFIG_PATH"); v != "" {
		h = v
	}
	return Config{AeroSpace: filepath.Join(base, "aerospace/aerospace.toml"), Ghostty: filepath.Join(base, "ghostty/config"), Herdr: h, NvimSocket: os.Getenv("NVIM"), TmuxTarget: os.Getenv("TMUX_PANE"), StateDir: filepath.Join(XDG("XDG_STATE_HOME", ".local/state"), "negokeyator")}
}
func LoadConfig(path string) (Config, error) {
	c := DefaultConfig()
	if path == "" {
		path = filepath.Join(XDG("XDG_CONFIG_HOME", ".config"), "negokeyator/config.toml")
	}
	data, err := os.ReadFile(Expand(path))
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err = toml.Unmarshal(data, &c); err != nil {
		return c, err
	}
	c.AeroSpace = Expand(c.AeroSpace)
	c.Ghostty = Expand(c.Ghostty)
	c.Herdr = Expand(c.Herdr)
	c.StateDir = Expand(c.StateDir)
	for i := range c.Snapshots {
		c.Snapshots[i] = Expand(c.Snapshots[i])
	}
	return c, nil
}
