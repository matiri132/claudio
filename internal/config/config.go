package config

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Terminal TerminalConfig `toml:"terminal"`
	Claude   ClaudeConfig   `toml:"claude"`
}

type TerminalConfig struct {
	Name    string `toml:"name"`
	Command string `toml:"command,omitempty"`
}

type ClaudeConfig struct {
	Bin string `toml:"bin"`
}

func Default() Config {
	return Config{
		Terminal: TerminalConfig{Name: ""},
		Claude:   ClaudeConfig{Bin: "claude"},
	}
}

func Path() string {
	if v := os.Getenv("CTUI_CONFIG"); v != "" {
		return v
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "ctui", "config.toml")
}

// Load reads the config file. Returns Default() and os.ErrNotExist if missing.
func Load() (Config, error) {
	c := Default()
	p := Path()
	data, err := os.ReadFile(p)
	if err != nil {
		return c, err
	}
	if _, err := toml.Decode(string(data), &c); err != nil {
		return c, err
	}
	if c.Claude.Bin == "" {
		c.Claude.Bin = "claude"
	}
	return c, nil
}

func Save(c Config) error {
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := toml.NewEncoder(f)
	return enc.Encode(c)
}

// Exists reports whether a config file is present at Path().
func Exists() bool {
	_, err := os.Stat(Path())
	return err == nil
}

var ErrNoTerminal = errors.New("no terminal configured and none could be detected")
