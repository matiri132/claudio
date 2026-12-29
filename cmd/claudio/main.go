package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/backend"
	"github.com/matiri132/claudio/internal/backend/claude"
	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/migrate"
	"github.com/matiri132/claudio/internal/sessionlabel"
	"github.com/matiri132/claudio/internal/status"
	"github.com/matiri132/claudio/internal/statusline"
	"github.com/matiri132/claudio/internal/terminal"
	"github.com/matiri132/claudio/internal/titles"
	"github.com/matiri132/claudio/internal/tui"
	"github.com/matiri132/claudio/internal/wm"
)

// buildRegistry assembles the multi-backend registry. Today only the
// Claude backend is registered; new backends plug in here. The TUI
// does not yet consume the registry — that's R3 in the refactor plan
// — so the wiring sits next to the legacy code paths and is exercised
// via the `claudio backend` subcommand.
func buildRegistry() *backend.Registry {
	r := backend.NewRegistry()
	r.Register(claude.New())
	return r
}

// version is injected at build time with
// -ldflags "-X main.version=<value>" (see Makefile). A plain `go build`
// reports "dev" so an unstamped binary is never mistaken for a release.
var version = "dev"

// versionLine reports the build version and, when the binary runs under
// scripts/try.sh, the isolation level it was started with.
func versionLine() string {
	line := "claudio " + version
	if lvl := os.Getenv("CLAUDIO_TRY_LEVEL"); lvl != "" {
		line += " (try level " + lvl + ")"
	}
	return line
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "init":
			if err := runInit(); err != nil {
				fmt.Fprintln(os.Stderr, "claudio init:", err)
				os.Exit(1)
			}
			return
		case "statusline":
			sub := ""
			if len(os.Args) > 2 {
				sub = os.Args[2]
			}
			if err := runStatusline(sub); err != nil {
				fmt.Fprintln(os.Stderr, "claudio statusline:", err)
				os.Exit(1)
			}
			return
		case "migrate":
			if err := runMigrate(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "claudio migrate:", err)
				os.Exit(1)
			}
			return
		case "title":
			if err := runTitle(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "claudio title:", err)
				os.Exit(1)
			}
			return
		case "hook":
			// Called by claudio's own Claude Code hooks; it never fails
			// loudly, so it cannot get in the way of a session.
			_ = runHook(os.Args[2:])
			return
		case "wm":
			if err := runWM(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "claudio wm:", err)
				os.Exit(1)
			}
			return
		case "hooks":
			sub := ""
			if len(os.Args) > 2 {
				sub = os.Args[2]
			}
			if err := runHooks(sub); err != nil {
				fmt.Fprintln(os.Stderr, "claudio hooks:", err)
				os.Exit(1)
			}
			return
		case "run":
			if err := runRun(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "claudio run:", err)
				os.Exit(1)
			}
			return
		case "backend":
			sub := ""
			if len(os.Args) > 2 {
				sub = os.Args[2]
			}
			if err := runBackend(sub, os.Args[3:]); err != nil {
				fmt.Fprintln(os.Stderr, "claudio backend:", err)
				os.Exit(1)
			}
			return
		case "update":
			if err := runUpdate(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "claudio update:", err)
				if errors.Is(err, errUsage) {
					os.Exit(2)
				}
				os.Exit(1)
			}
			return
		case "-h", "--help", "help":
			printHelp()
			return
		case "version", "-v", "--version":
			fmt.Println(versionLine())
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
			printHelp()
			os.Exit(2)
		}
	}

	cfg, err := config.Load()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "claudio: warning loading config:", err)
	}
	meta, err := metadata.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "claudio: warning loading project metadata:", err)
	}

	p := tea.NewProgram(tui.New(cfg, meta), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "claudio:", err)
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
		if err := statusline.RefreshScript(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not update the statusline script: %v\n", err)
		}
		fmt.Println("statusline already wired (claudio); script updated")
	} else {
		if err := statusline.Install(); err != nil {
			// Don't fail init on this — the user may not have claude installed
			// yet, or may not have an existing settings.json. Warn and continue.
			fmt.Fprintf(os.Stderr, "warning: statusline install skipped: %v\n", err)
			fmt.Fprintln(os.Stderr, "         run `claudio statusline install` later to enable real rate-limit gauges in the banner.")
		} else {
			fmt.Printf("wired statusline at %s\n", statusline.ScriptPath())
			fmt.Println("real rate-limit % will appear in the banner once claude renders its statusline next.")
		}
	}

	// Status hooks: same idempotent treatment. They only add claudio's own
	// entries; hooks the user already has are left as they are.
	if _, missing := status.Installed(); len(missing) == 0 {
		if err := status.RefreshScript(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not update the status hook script: %v\n", err)
		}
		fmt.Println("status hooks already wired (claudio); script updated")
	} else if err := status.Install(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: status hooks install skipped: %v\n", err)
		fmt.Fprintln(os.Stderr, "         run `claudio hooks install` later to see working / waiting / done per session.")
	} else {
		fmt.Printf("wired status hooks at %s\n", status.ScriptPath())
	}
	return nil
}

// labelSession gives the window claudio run is running in its client
// header and writes the session's status line badge. It is best effort:
// nothing here may stop the session from starting.
func labelSession(cfg config.Config, o launch.Options) {
	id := o.SessionID
	if id == "" {
		id = o.NewSessionID
	}
	if id == "" {
		return
	}
	meta, _ := metadata.Load()
	title := o.Title
	if title == "" {
		title = o.Name
	}
	project := meta.DisplayName(o.Cwd, filepath.Base(o.Cwd))
	label := sessionlabel.Build(cfg.Clients, meta.ColorChoices(), o.Cwd, project, title)
	_ = sessionlabel.WriteStatus(id, label)
	if cfg.Terminal.Headers() {
		_ = sessionlabel.Decorate(wm.Detect(wm.SystemEnv()), id, label)
	}
}

// runRun is what the terminal emulator executes for every session claudio
// opens. It resolves the claude invocation and replaces itself with it, so
// on success it never returns.
func runRun(args []string) error {
	o, dryRun, err := launch.ParseRunArgs(args)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "claudio run: warning loading config:", err)
	}
	plan, err := launch.NewPlan(cfg, o, os.Environ())
	if err != nil {
		return err
	}
	if dryRun {
		fmt.Print(plan.Describe())
		return nil
	}
	labelSession(cfg, o)
	return plan.Exec()
}

// runMigrate brings existing sessions into the identity scheme: scripts,
// estimated titles with tickets, and which open sessions to reopen.
func runMigrate(args []string) error {
	days, apply, planPath := 14, false, ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--apply":
			apply = true
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
				planPath = args[i]
			}
		case a == "--days" && i+1 < len(args):
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return fmt.Errorf("--days needs a positive number")
			}
			days = n
		case a == "--plan" && i+1 < len(args):
			i++
			planPath = args[i]
		default:
			return fmt.Errorf("unknown argument %q; use [--days N] [--plan FILE] or --apply [FILE]", a)
		}
	}
	if planPath == "" {
		planPath = migrate.DefaultPlan()
	}
	cfg, err := config.Load()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if apply {
		return migrateApply(planPath)
	}

	now := time.Now()
	since := now.AddDate(0, 0, -days)
	cands, err := migrate.Estimate(migrate.Options{Root: claudefs.ProjectsRoot(), Since: since, Clients: cfg.Clients})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(planPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(planPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := migrate.WritePlan(f, cands, since, now); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	count := map[string]int{}
	for _, c := range cands {
		count[c.Status]++
		if c.Status == migrate.StatusPropose {
			count[c.Confidence]++
		}
	}
	fmt.Printf("claudio migrate: dry run, nothing was changed.\n\n")
	fmt.Println("1. Scripts")
	fmt.Printf("   status line: %s\n", installedWord(statusline.IsInstalled()))
	_, missing := status.Installed()
	fmt.Printf("   status hooks: %s\n", installedWord(len(missing) == 0))
	fmt.Println("   --apply updates the installed ones; run `claudio init` first for any that is missing.")
	fmt.Printf("\n2. Titles: %d sessions active in the last %d days\n", len(cands), days)
	fmt.Printf("   proposed:       %d with tickets (%d high, %d medium confidence)\n",
		count[migrate.StatusPropose], count[migrate.ConfidenceHigh], count[migrate.ConfidenceMedium])
	fmt.Printf("   no ticket:      %d (keep their generated title unless you edit them in the plan)\n", count[migrate.StatusSummary])
	fmt.Printf("   already titled: %d (left as they are)\n", count[migrate.StatusKeep])
	fmt.Printf("   nothing to use: %d\n", count[migrate.StatusEmpty])
	fmt.Printf("   plan: %s\n", planPath)
	fmt.Println("   Review and edit the plan, then: claudio migrate --apply")
	fmt.Println("\n3. Open sessions")
	fmt.Println("   After applying, close each running session and reopen it from claudio: its window gets")
	fmt.Println("   the identity that window focus and layouts use, and its client header from the start.")
	return nil
}

func installedWord(ok bool) string {
	if ok {
		return "installed"
	}
	return "NOT installed"
}

func migrateApply(planPath string) error {
	f, err := os.Open(planPath)
	if err != nil {
		return fmt.Errorf("%w (run `claudio migrate` first to write a plan)", err)
	}
	plan, err := migrate.ParsePlan(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("%s: %w", planPath, err)
	}

	fmt.Println("1. Scripts")
	if statusline.IsInstalled() {
		if err := statusline.RefreshScript(); err != nil {
			return err
		}
		fmt.Println("   status line script updated")
	} else {
		fmt.Println("   status line not installed: run `claudio init` for the client badge")
	}
	if _, missing := status.Installed(); len(missing) == 0 {
		if err := status.RefreshScript(); err != nil {
			return err
		}
		fmt.Println("   status hook script updated")
	} else {
		fmt.Println("   status hooks not installed: run `claudio init` for session status")
	}

	results, err := migrate.Apply(claudefs.ProjectsRoot(), plan)
	if err != nil {
		return err
	}
	logPath, err := migrate.WriteLog(results, time.Now())
	if err != nil {
		return err
	}
	written, deferred, failed := 0, 0, 0
	for _, r := range results {
		switch {
		case r.Err != nil:
			failed++
			fmt.Fprintf(os.Stderr, "   %s: %v\n", r.SessionID, r.Err)
		case r.Outcome == titles.Deferred:
			deferred++
		default:
			written++
		}
	}
	fmt.Printf("\n2. Titles: %d written, %d pending until their session stops, %d failed\n", written, deferred, failed)
	fmt.Printf("   log with the previous titles: %s\n", logPath)
	fmt.Println("\n3. Open sessions")
	fmt.Println("   Close each running session and reopen it from claudio to give its window the new identity.")
	if failed > 0 {
		return fmt.Errorf("%d sessions failed", failed)
	}
	return nil
}

// runWM exposes the window manager layer, to check what claudio can do on
// this desktop and to try focus and layouts without the TUI.
func runWM(args []string) error {
	m := wm.Detect(wm.SystemEnv())
	sub := "status"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	windows := func() ([]wm.WindowID, error) {
		if len(args) == 0 {
			return nil, errors.New("give one or more session ids or window roles")
		}
		var ids []wm.WindowID
		for _, a := range args {
			ids = append(ids, wm.ParseWindowArg(a))
		}
		return ids, nil
	}
	switch sub {
	case "status":
		fmt.Printf("window manager: %s\n", m.Name())
		if caps := wm.Capabilities(m); len(caps) > 0 {
			fmt.Printf("capabilities: %s\n", strings.Join(caps, ", "))
		} else {
			fmt.Println("capabilities: none (session windows cannot be focused or arranged)")
		}
		return nil
	case "focus":
		ids, err := windows()
		if err != nil {
			return err
		}
		return m.Focus(ids[0])
	case "where":
		loc, ok := m.(wm.Locator)
		if !ok {
			return fmt.Errorf("%s cannot tell which workspace holds a window", m.Name())
		}
		ids, err := windows()
		if err != nil {
			return err
		}
		ws, err := loc.Workspace(ids[0])
		if err != nil {
			return err
		}
		if ws == "" {
			ws = "(scratchpad)"
		}
		fmt.Println(ws)
		return nil
	case "snapshot":
		lm, ok := m.(wm.LayoutManager)
		if !ok {
			return fmt.Errorf("%s cannot save layouts", m.Name())
		}
		ids, err := windows()
		if err != nil {
			return err
		}
		layouts, err := lm.Snapshot(ids)
		if err != nil {
			return err
		}
		if len(layouts) == 0 {
			fmt.Fprintln(os.Stderr, "no tiled window found with those ids or roles")
			layouts = []wm.Layout{}
		}
		out, err := json.MarshalIndent(layouts, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	case "restore":
		lm, ok := m.(wm.LayoutManager)
		if !ok {
			return fmt.Errorf("%s cannot restore layouts", m.Name())
		}
		if len(args) == 0 {
			return errors.New("restore <layout file> [workspace name]")
		}
		data, err := os.ReadFile(args[0])
		if err != nil {
			return err
		}
		var layouts []wm.Layout
		if err := json.Unmarshal(data, &layouts); err != nil {
			return fmt.Errorf("%s: %w", args[0], err)
		}
		for _, l := range layouts {
			// Each layout gets a workspace of its own with the next free
			// number; without a name it keeps the label it was saved with.
			name := ""
			if len(args) > 1 {
				name = args[1]
			}
			ws, err := lm.Restore(l, name)
			if err != nil {
				return err
			}
			fmt.Printf("workspace %q ready for: %s\n", ws, strings.Join(l.Windows(), " "))
		}
		return nil
	}
	return fmt.Errorf("unknown subcommand %q; use status / focus / snapshot / restore", sub)
}

// runHooks manages the session-status hooks in Claude's settings.
func runHooks(sub string) error {
	switch sub {
	case "install":
		if err := status.Install(); err != nil {
			return err
		}
		fmt.Printf("installed status hooks (%s)\n", strings.Join(status.Events, ", "))
		fmt.Printf("script: %s\n", status.ScriptPath())
		fmt.Println("sessions started from now on report working / waiting / done to claudio.")
		return nil
	case "uninstall":
		if err := status.Uninstall(); err != nil {
			return err
		}
		fmt.Println("removed claudio's status hooks from Claude's settings (other hooks untouched).")
		return nil
	case "status", "":
		present, missing := status.Installed()
		switch {
		case len(missing) == 0:
			fmt.Printf("installed: %s\n", strings.Join(present, ", "))
		case len(present) == 0:
			fmt.Println("not installed. run `claudio hooks install` to see working / waiting / done per session.")
		default:
			fmt.Printf("partially installed: %s\nmissing: %s\nrun `claudio hooks install` to repair.\n",
				strings.Join(present, ", "), strings.Join(missing, ", "))
		}
		states := status.ReadAll()
		fmt.Printf("sessions reporting: %d (%s)\n", len(states), status.Dir())
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q; use install / uninstall / status", sub)
	}
}

func runStatusline(sub string) error {
	switch sub {
	case "install":
		if err := statusline.Install(); err != nil {
			return err
		}
		fmt.Printf("installed claudio statusline at %s\n", statusline.ScriptPath())
		fmt.Println("wired into ~/.claude/settings.json (previous statusLine, if any, backed up).")
		fmt.Println("the next time claude renders its statusline, claudio will see the live rate-limit data.")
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
			fmt.Println("not installed. run `claudio statusline install` to wire claudio into Claude's statusline.")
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
	fmt.Println(`claudio — TUI for Claude Code sessions

Usage:
  claudio                     launch interactive TUI
  claudio init                create ~/.config/claudio/config.toml with detected terminal
  claudio statusline install  wire claudio's statusline into Claude (real rate-limit %)
  claudio statusline uninstall  restore the previous statusline
  claudio statusline status   show install state + last cached data
  claudio migrate [--days N] [--plan FILE]  estimate titles with tickets for recent sessions; writes an editable plan, changes nothing
  claudio migrate --apply [FILE]           apply the plan, update the installed scripts, log the previous titles
  claudio title [--session <id>] <title>   set a session's title; from inside a Claude session, that session
  claudio hook ticket         (run by claudio's status hook) offer a title when a prompt names a new issue key
  claudio wm [status]          window manager claudio detected and what it can do
  claudio wm focus <id|role>   bring a session window to the front
  claudio wm where <id|role>   print the workspace that holds a session window
  claudio wm snapshot <id|role>...      print the layout of the workspaces holding those windows (JSON)
  claudio wm restore <file> [workspace] switch to an empty workspace prepared with a saved layout
  claudio hooks install       report working / waiting / done per session (adds hooks to Claude's settings)
  claudio hooks uninstall     remove those hooks
  claudio hooks status        show install state and how many sessions are reporting
  claudio run --cwd <dir> [--session <id> | --new-session <uuid>] [--name <n>] [--prompt <p>] [--dry-run]
                              start claude for a session (used by the terminal claudio opens);
                              --dry-run prints the invocation instead of running it
  claudio backend list        list registered backends and install state (debug)
  claudio backend sessions    print session counts per backend (debug)
  claudio update [--check] [--release | --main] [--force]
                              replace this binary with the latest one of its channel: a release
                              build takes the latest GitHub release, a build from source rebuilds
                              main (needs git and go); --check only reports
  claudio version             print version
  claudio help                show this message

Config: ~/.config/claudio/config.toml (override with $CLAUDIO_CONFIG)
Override terminal at runtime with $CLAUDIO_TERMINAL.`)
}

// runBackend is the introspection entrypoint for the multi-backend
// registry. It's intentionally separate from the user-facing path so
// the abstraction can be smoke-tested without touching the TUI.
func runBackend(sub string, args []string) error {
	r := buildRegistry()
	switch sub {
	case "list", "":
		fmt.Printf("%-10s  %-9s  %-8s  %s\n", "NAME", "INSTALLED", "BIN", "ROOT")
		for _, b := range r.All() {
			inst := b.Detect()
			yn := "no"
			if inst.Installed {
				yn = "yes"
			}
			bin := inst.Bin
			if bin == "" {
				bin = "-"
			}
			fmt.Printf("%-10s  %-9s  %-8s  %s\n", b.Name(), yn, bin, inst.Root)
		}
		return nil
	case "sessions":
		ctx := context.Background()
		for _, b := range r.Enabled() {
			sessions, err := b.ListSessions(ctx)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", b.Name(), err)
				continue
			}
			fmt.Printf("%s: %d sessions\n", b.Name(), len(sessions))
		}
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q; use list / sessions", sub)
	}
}
