package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/mxchxdx/ctui/internal/config"
	"github.com/mxchxdx/ctui/internal/metadata"
	"github.com/mxchxdx/ctui/internal/terminal"
	"github.com/mxchxdx/ctui/internal/tui"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "init":
			if err := runInit(); err != nil {
				fmt.Fprintln(os.Stderr, "ctui init:", err)
				os.Exit(1)
			}
			return
		case "-h", "--help", "help":
			printHelp()
			return
		case "version", "-v", "--version":
			fmt.Println("ctui 0.1.0")
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
			printHelp()
			os.Exit(2)
		}
	}

	cfg, err := config.Load()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "ctui: warning loading config:", err)
	}
	meta, err := metadata.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ctui: warning loading project metadata:", err)
	}

	p := tea.NewProgram(tui.New(cfg, meta), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "ctui:", err)
		os.Exit(1)
	}
}

func runInit() error {
	path := config.Path()
	if config.Exists() {
		fmt.Printf("config already exists at %s\n", path)
		fmt.Println("delete it first if you want to recreate.")
		return nil
	}

	cfg := config.Default()
	cfg.Terminal.Name = terminal.Detect()
	if err := config.Save(cfg); err != nil {
		return err
	}

	fmt.Printf("wrote config to %s\n", path)
	if cfg.Terminal.Name == "" {
		fmt.Println("warning: no terminal detected — edit [terminal].name or [terminal].command")
	} else {
		fmt.Printf("detected terminal: %s\n", cfg.Terminal.Name)
	}
	return nil
}

func printHelp() {
	fmt.Println(`ctui — TUI for Claude Code sessions

Usage:
  ctui            launch interactive TUI
  ctui init       create ~/.config/ctui/config.toml with detected terminal
  ctui version    print version
  ctui help       show this message

Config: ~/.config/ctui/config.toml (override with $CTUI_CONFIG)
Override terminal at runtime with $CTUI_TERMINAL.`)
}
