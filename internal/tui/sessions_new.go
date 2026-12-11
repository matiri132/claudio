package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/mover"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/terminal"
)

// RequestNew opens the new-project name prompt. The default base directory
// is computed by walking up one level from the "shortest" project path
// under the cursor:
//   - Auto-group:  filepath.Dir(group.Path)
//   - User-group:  filepath.Dir(shortest member path)
//   - Detail view: filepath.Dir(selected group.Path)
//
// The intent is that new projects land alongside their siblings under the
// same parent directory rather than nested inside an existing project.
// Ctrl+D from the prompt opens the directory picker so the user can
// override.
//
// The cursor context also seeds user-group inheritance: the new project
// joins the same user-group(s) as the cursor's item, so launching :new
// from inside a group bucket keeps the new entry visually grouped without
// a separate `:group add` step.
func (v *SessionsView) RequestNew() error {
	var (
		base       string
		inherit    []string
		hostingPrj *domain.Group // non-nil when there's an existing project the user could drop a session into
	)
	// Remember where the user invoked `:new` from — the project-list
	// (modeGroups) is ambiguous (session-here vs new-project), but the
	// session-list of a project (modeDetail) is not (always a new
	// session). We branch on this after settling base/inherit below.
	origin := v.mode
	switch v.mode {
	case modeGroups:
		if g := v.CursorGroup(); g != nil {
			base = filepath.Dir(g.Path)
			if v.meta != nil {
				inherit = v.meta.ProjectGroups(g.Path)
			}
			hostingPrj = g
		} else if ug := v.CursorUserGroup(); ug != nil {
			shortest := shortestMemberPath(ug)
			if shortest != "" {
				base = filepath.Dir(shortest)
			} else {
				base = configuredDefaultBase(v.cfg)
			}
			inherit = []string{ug.Name}
		} else {
			// No cursor → fall back to the configured default base so
			// `:new` always works, even from an empty view.
			base = configuredDefaultBase(v.cfg)
		}
	case modeDetail:
		if v.selected != nil {
			base = filepath.Dir(v.selected.Path)
			if v.meta != nil {
				inherit = v.meta.ProjectGroups(v.selected.Path)
			}
			hostingPrj = v.selected
		} else {
			base = configuredDefaultBase(v.cfg)
		}
	default:
		return fmt.Errorf(":new only works from :sessions or detail view")
	}
	if fi, err := os.Stat(base); err != nil || !fi.IsDir() {
		base = pathutil.Home()
	}
	v.newBase = clampToHome(base)
	v.newName = newNameField()
	v.newText = newTextField()
	v.newAskingType = false
	v.newAskingLocation = false
	v.newAskingDescription = false
	v.newAskingTask = false
	v.newConfirmingOverwrite = false
	v.newInheritGroups = inherit
	v.newTargetProject = nil
	v.mode = modeNew
	// Branch on (origin, hostingPrj):
	//   - modeDetail with a host    → already inside a project, `:new`
	//     unambiguously means "new session here". Skip step 0 and
	//     drop straight into the task-typing prompt.
	//   - modeGroups with a host    → ambiguous; surface step 0 so
	//     the user picks session vs project.
	//   - no host (any origin)      → only project creation makes
	//     sense; skip step 0 entirely.
	if hostingPrj != nil {
		v.newTargetProject = hostingPrj
		if origin == modeDetail {
			v.newAskingTask = true
		} else {
			v.newAskingType = true
		}
	}
	v.layoutNewFields()
	return nil
}

// configuredDefaultBase resolves cfg.New.DefaultBase to an absolute path,
// expanding `~/` and falling back to $HOME on empty or invalid input.
// The wizard uses this when no cursor context provides a smarter
// starting base.
func configuredDefaultBase(cfg config.Config) string {
	raw := strings.TrimSpace(cfg.New.DefaultBase)
	if raw == "" {
		return pathutil.Home()
	}
	if raw == "~" {
		return pathutil.Home()
	}
	if strings.HasPrefix(raw, "~/") {
		return filepath.Join(pathutil.Home(), raw[2:])
	}
	if filepath.IsAbs(raw) {
		return raw
	}
	return filepath.Join(pathutil.Home(), raw)
}

// RequestNewNamed is like RequestNew but skips the name-typing prompt and
// jumps straight to the location confirmation. Used when the user invokes
// `:new <name>` or `:n <name>` with the name baked into the command line.
func (v *SessionsView) RequestNewNamed(name string) error {
	if err := v.RequestNew(); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil // fall through to the normal typing flow
	}
	if strings.ContainsAny(name, "/\x00") {
		v.exitNew()
		return fmt.Errorf("project name contains invalid characters (no slashes)")
	}
	// Inline name means the user explicitly typed a project name → skip
	// the session-vs-project disambiguation and land on the location
	// confirm step. The session flow has its own verbs/UX (no name).
	v.newAskingType = false
	v.newTargetProject = nil
	v.newName.SetValue(name)
	v.newAskingLocation = true
	return nil
}

// shortestMemberPath returns the member path of a user-group with the
// fewest path components. Ties resolved by alphabetic order so the result
// is deterministic. Empty string when the group has no members.
func shortestMemberPath(ug *userGroupAgg) string {
	if ug == nil || len(ug.Members) == 0 {
		return ""
	}
	best := ug.Members[0].Path
	for _, m := range ug.Members[1:] {
		if c := strings.Count(m.Path, "/"); c < strings.Count(best, "/") {
			best = m.Path
		} else if c == strings.Count(best, "/") && m.Path < best {
			best = m.Path
		}
	}
	return best
}

func (v *SessionsView) handleNewKey(k tea.KeyMsg) tea.Cmd {
	// Step 0: cursor on an existing project — `:new` is ambiguous, the
	// user picks session-in-this-project vs new-project.
	if v.newAskingType {
		switch k.String() {
		case "s", "S":
			v.newAskingType = false
			v.newAskingTask = true
			return nil
		case "p", "P":
			v.newAskingType = false
			v.newTargetProject = nil // taking the project-creation path; drop the host
			return nil
		case "esc":
			v.exitNew()
		}
		return nil
	}

	// Session-flow step 1: typing the optional initial task for a new
	// session in an existing project. Enter launches with the typed
	// task (or nothing if empty — claude opens without an initial
	// prompt). No /init here: that's project-creation territory.
	if v.newAskingTask {
		switch k.String() {
		case "enter":
			return v.spawnSessionInProject()
		case "esc":
			v.exitNew()
			return nil
		case "backspace":
			if v.newText.Value() == "" {
				// Pop back to step 0 instead of exiting so the user can
				// re-pick session vs project without losing their place.
				v.newAskingTask = false
				v.newAskingType = true
				return nil
			}
		}
		return v.updateNewText(k)
	}

	// Step 4 (conditional): dir exists with no Claude sessions and the
	// user has to say y/n before we adopt it. Set by commitDescription.
	if v.newConfirmingOverwrite {
		switch k.String() {
		case "y", "Y":
			v.newConfirmingOverwrite = false
			name := strings.TrimSpace(v.newName.Value())
			target := filepath.Join(v.newBase, name)
			return v.createAndSpawn(target, name, v.newText.Value())
		case "n", "N", "esc":
			v.exitNew()
		}
		return nil
	}

	// Step 3: typing the project description. Sent to claude as the
	// argument of /init (so /init never runs empty). Refuses to advance
	// on blank input — the whole point of this step is forcing a
	// non-empty seed for the analysis.
	if v.newAskingDescription {
		switch k.String() {
		case "enter":
			if strings.TrimSpace(v.newText.Value()) == "" {
				v.Warn("description is empty — claudio refuses to launch /init blank")
				return nil
			}
			v.newAskingDescription = false
			return v.commitDescription()
		case "esc":
			v.exitNew()
			return nil
		case "backspace":
			if v.newText.Value() == "" {
				// Pop back to the location-confirm step instead of
				// exiting entirely so the user can adjust without
				// re-typing name + base from scratch.
				v.newAskingDescription = false
				v.newAskingLocation = true
				return nil
			}
		}
		return v.updateNewText(k)
	}

	// Step 2: name is set, asking y/n on the suggested base. Reached
	// after Enter on the name prompt (or directly when invoked as
	// `:new <name>`).
	if v.newAskingLocation {
		switch k.String() {
		case "y", "Y", "enter":
			v.newAskingLocation = false
			v.newAskingDescription = true
			return nil
		case "n", "N":
			v.newAskingLocation = false
			v.moveSelectingNewBase = true
			v.moveBrowserDir = v.newBase
			v.cursorMoveName = ""
			v.mode = modeMove
			v.refreshing = true
			return tea.Batch(loadMoveDirCmd(v.newBase), spinnerTickCmd())
		case "esc":
			v.exitNew()
		}
		return nil
	}

	// Step 1 (default): typing the project name.
	switch k.String() {
	case "esc":
		v.exitNew()
		return nil
	case "enter":
		if strings.TrimSpace(v.newName.Value()) == "" {
			v.Warn("project name is empty")
			return nil
		}
		if strings.ContainsAny(v.newName.Value(), "/\x00") {
			v.Warn("project name contains invalid characters (no slashes)")
			return nil
		}
		v.newAskingLocation = true
		return nil
	case "ctrl+d":
		v.moveSelectingNewBase = true
		v.moveBrowserDir = v.newBase
		v.cursorMoveName = ""
		v.mode = modeMove
		v.refreshing = true
		return tea.Batch(loadMoveDirCmd(v.newBase), spinnerTickCmd())
	case "backspace":
		if v.newName.Value() == "" {
			v.exitNew()
			return nil
		}
	}
	v.layoutNewFields()
	var cmd tea.Cmd
	v.newName, cmd = v.newName.Update(k)
	return cmd
}

// updateNewText hands a key of a free-text step to its field: letters,
// pastes, cursor movement, deletions and line breaks.
func (v *SessionsView) updateNewText(k tea.KeyMsg) tea.Cmd {
	v.layoutNewFields()
	var cmd tea.Cmd
	v.newText, cmd = v.newText.Update(k)
	return cmd
}

func (v *SessionsView) exitNew() {
	v.mode = modeGroups
	v.newBase = ""
	v.newName.Reset()
	v.newText.Reset()
	v.newInheritGroups = nil
	v.newTargetProject = nil
	v.moveSelectingNewBase = false
	v.newAskingType = false
	v.newAskingLocation = false
	v.newAskingDescription = false
	v.newAskingTask = false
	v.newConfirmingOverwrite = false
}

// spawnSessionInProject launches a fresh claude run inside the cursor
// project's cwd. No --resume (it's a new session), no /init (the
// project already has its CLAUDE.md). The typed task, if any, becomes
// claude's first user message; empty means claude opens blank and the
// user takes it from there.
func (v *SessionsView) spawnSessionInProject() tea.Cmd {
	if v.newTargetProject == nil {
		v.Error("internal: no target project recorded for new session")
		v.exitNew()
		return nil
	}
	cwd := v.newTargetProject.Path
	task := strings.TrimSpace(v.newText.Value())
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		v.Error("project cwd no longer exists: " + pathutil.Display(cwd))
		v.exitNew()
		return nil
	}
	v.Info("launching new session in " + pathutil.Display(cwd))
	v.exitNew()
	v.refreshing = true
	return tea.Batch(spawnNewSessionCmd(v.cfg, cwd, task), spinnerTickCmd())
}

// spawnNewSessionCmd is the session-flow analogue of spawnNewCmd:
// fresh session in an existing project. Critically does NOT inject
// /init (which is project-creation specific). The task is passed
// verbatim as the initial prompt; empty task means claude opens blank.
func spawnNewSessionCmd(cfg config.Config, cwd, task string) tea.Cmd {
	return func() tea.Msg {
		return newProjectMsg{path: cwd, err: spawnFresh(cfg, cwd, task)}
	}
}

// newSpawn opens the terminal of a new session. Replaced in tests.
var newSpawn = terminal.Spawn

// spawnFresh opens a new session in cwd with prompt as its first message,
// if any.
func spawnFresh(cfg config.Config, cwd, prompt string) error {
	id := launch.NewSessionID()
	o := launch.Options{Cwd: cwd, NewSessionID: id, WindowTitle: newWindowTitle(cfg, cwd, "", id)}
	file, err := setFirstPrompt(&o, prompt)
	if err != nil {
		return err
	}
	if err := newSpawn(cfg, o); err != nil {
		if file != "" {
			_ = os.Remove(file)
		}
		return err
	}
	return nil
}

// commitDescription is the tail of the wizard: name + base + description
// are all set, now decide whether the target dir is adoptable (existing
// dir with no Claude sessions → ask y/n) or fresh (proceed immediately).
func (v *SessionsView) commitDescription() tea.Cmd {
	name := strings.TrimSpace(v.newName.Value())
	target := filepath.Join(v.newBase, name)

	// If the dir exists, branch on whether Claude already has
	// transcripts there. With sessions → refuse (active project, the
	// user should :sessions into it). Without sessions → ask y/N so
	// the user can adopt an empty or CLAUDE.md-only directory.
	if _, err := os.Stat(target); err == nil {
		if hasClaudeSessionsAt(target) {
			v.Warn(fmt.Sprintf("%s already has Claude sessions — open it via :sessions", pathutil.Display(target)))
			v.exitNew()
			return nil
		}
		v.newConfirmingOverwrite = true
		return nil
	}
	return v.createAndSpawn(target, name, v.newText.Value())
}

// createAndSpawn is the common tail of :new: mkdir (idempotent), seed
// CLAUDE.md only when it's missing (never overwrite a pre-existing one),
// register the new project under any inherited user-groups, and launch
// claude in the target dir. `desc` is the project description the user
// typed in step 3 — it becomes the argument of `/init` so claude's
// auto-analyzer gets non-empty seed text.
func (v *SessionsView) createAndSpawn(target, name, desc string) tea.Cmd {
	if err := os.MkdirAll(target, 0o755); err != nil {
		v.Error("create dir failed: " + err.Error())
		return nil
	}
	claudePath := filepath.Join(target, "CLAUDE.md")
	if _, err := os.Stat(claudePath); os.IsNotExist(err) {
		seed := fmt.Sprintf("# %s\n\n<!-- claudio-initialized project. Edit this file to describe the project for Claude. -->\n", name)
		if err := os.WriteFile(claudePath, []byte(seed), 0o644); err != nil {
			v.Warn("CLAUDE.md seed failed: " + err.Error())
		}
	}
	// Inherit user-group membership from the cursor context. Metadata
	// accepts paths without sessions, so the new project joins each group
	// immediately — once claude registers the first transcript there,
	// buildDisplayRows nests it under those user-groups automatically.
	var addedGroups []string
	if v.meta != nil {
		for _, gname := range v.newInheritGroups {
			if err := v.meta.AddToGroup(target, gname); err != nil {
				v.Warn(fmt.Sprintf("could not add to group %q: %v", gname, err))
				continue
			}
			addedGroups = append(addedGroups, gname)
		}
	}
	msg := "ready " + pathutil.Display(target)
	if len(addedGroups) > 0 {
		msg += " (added to: " + strings.Join(addedGroups, ", ") + ")"
	}
	msg += " — launching claude…"
	v.Info(msg)
	v.exitNew()
	v.refreshing = true
	return tea.Batch(spawnNewCmd(v.cfg, target, desc), spinnerTickCmd())
}

// hasClaudeSessionsAt reports whether Claude has at least one transcript
// JSONL for the given cwd. Uses the same path-encoding (/ -> -) Claude
// uses to find ~/.claude/projects/<encoded>/.
func hasClaudeSessionsAt(cwd string) bool {
	dir := filepath.Join(claudefs.ProjectsRoot(), mover.EncodeCwd(cwd))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".jsonl" {
			return true
		}
	}
	return false
}

// newProjectMsg flows back from spawnNewCmd so the result handler can use
// project-creation phrasing instead of the resume-failure copy.
type newProjectMsg struct {
	path string
	err  error
}

func spawnNewCmd(cfg config.Config, cwd, desc string) tea.Cmd {
	return func() tea.Msg {
		// Compose `/init <description>` as the first prompt so claude's
		// auto-analyzer has user-provided context (it never runs blank).
		// The description is required by the wizard so trimmed-empty
		// shouldn't reach here, but the guard keeps the contract local
		// to spawn rather than relying on caller hygiene.
		prompt := "/init"
		if d := strings.TrimSpace(desc); d != "" {
			prompt = "/init " + d
		}
		return newProjectMsg{path: cwd, err: spawnFresh(cfg, cwd, prompt)}
	}
}
