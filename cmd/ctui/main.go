package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/ctui/internal/config"
	"github.com/matiri132/ctui/internal/metadata"
	"github.com/matiri132/ctui/internal/statusline"
	"github.com/matiri132/ctui/internal/terminal"
	"github.com/matiri132/ctui/internal/tui"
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
		case "statusline":
			sub := ""
			if len(os.Args) > 2 {
				sub = os.Args[2]
			}
			if err := runStatusline(sub); err != nil {
				fmt.Fprintln(os.Stderr, "ctui statusline:", err)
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
		fmt.Printf("config already exists at %s (kept as-is)\n", path)
	} else {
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
	}

	// Statusline hook is idempotent: Install() skips the settings.json backup
	// when the current statusLine already points to our script. Surface its
	// status either way so the user sees the wiring as part of init output.
	if statusline.IsInstalled() {
		fmt.Println("statusline already wired (ctui)")
	} else {
		if err := statusline.Install(); err != nil {
			// Don't fail init on this — the user may not have claude installed
			// yet, or may not have an existing settings.json. Warn and continue.
			fmt.Fprintf(os.Stderr, "warning: statusline install skipped: %v\n", err)
			fmt.Fprintln(os.Stderr, "         run `ctui statusline install` later to enable real rate-limit gauges in the banner.")
		} else {
			fmt.Printf("wired statusline at %s\n", statusline.ScriptPath())
			fmt.Println("real rate-limit % will appear in the banner once claude renders its statusline next.")
		}
	}
	return nil
}

func runStatusline(sub string) error {
	switch sub {
	case "install":
		if err := statusline.Install(); err != nil {
			return err
		}
		fmt.Printf("installed ctui statusline at %s\n", statusline.ScriptPath())
		fmt.Println("wired into ~/.claude/settings.json (previous statusLine, if any, backed up).")
		fmt.Println("the next time claude renders its statusline, ctui will see the live rate-limit data.")
		return nil
	case "uninstall":
		if err := statusline.Uninstall(); err != nil {
			return err
		}
		fmt.Println("restored previous statusLine in ~/.claude/settings.json (or removed it if no backup).")
		fmt.Printf("script left at %s — delete manually if you want it gone.\n", statusline.ScriptPath())
		return nil
	case "status", "":
		if statusline.IsInstalled() {
			fmt.Printf("installed: %s\n", statusline.ScriptPath())
		} else {
			fmt.Println("not installed. run `ctui statusline install` to wire ctui into Claude's statusline.")
		}
		if d, mtime, err := statusline.ReadData(); err == nil {
			fmt.Printf("last cached: %s (mtime: %s)\n", statusline.CachePath(), mtime.Format("2006-01-02 15:04:05"))
			fmt.Printf("  5h: %.0f%%  7d: %.0f%%  ctx: %.0f%%  model: %s\n",
				d.RateLimits.FiveHour.UsedPercentage,
				d.RateLimits.SevenDay.UsedPercentage,
				d.ContextWindow.UsedPercentage,
				d.Model.DisplayName)
		} else {
			fmt.Printf("no cached data at %s yet (run claude with the statusline configured).\n", statusline.CachePath())
		}
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q; use install / uninstall / status", sub)
	}
}

func printHelp() {
	fmt.Println(`ctui — TUI for Claude Code sessions

Usage:
  ctui                     launch interactive TUI
  ctui init                create ~/.config/ctui/config.toml with detected terminal
  ctui statusline install  wire ctui's statusline into Claude (real rate-limit %)
  ctui statusline uninstall  restore the previous statusline
  ctui statusline status   show install state + last cached data
  ctui version             print version
  ctui help                show this message

Config: ~/.config/ctui/config.toml (override with $CTUI_CONFIG)
Override terminal at runtime with $CTUI_TERMINAL.`)
}
