# claudio

A k9s-style terminal UI for [Claude Code](https://docs.anthropic.com/en/docs/claude-code).
Browse your local sessions, see live rate-limit / context gauges, group projects
the way you actually think about them, resume from anywhere, and never lose a
transcript again.

```
claudio  ▸  :sessions   ! 1 needs you  ◐ 1 working  ✓ 1 unseen  3 open · 5 sessions          5h —   7d —
╭─ Sessions ───────────────────────────────────────────────────────────────────────────────────── now ─╮
│  ▾ ★ PINNED                                                                                        1 │
│    ▌  OPS-7  ○ closed  globex-infra                                                               ★1 │
│    ▌ terraform state migration                                                                   30d │
│ ❯▾ ACME                                                                                        ! 2/3 │
│    ▾ api  ~/clientes/acme/api                                                            ! 2/3    1m │
│      ▣ acme-api · ws 3 · open · auto                                               ws 3 · 2 sessions │
│      ▌  ACME-130  ! needs you 40s                                                                    │
│      ▌ rotate TLS certificates                                                      18% · $0.42 · 2m │
│      ▌  ACME-118 +1  ◐ working 3m                                                                    │
│      ▌ nightly ETL retries                                                          62% · $3.10 · 1m │
│  ▾ initech-web  ~/git/initech-web                                                        ✓ 1/1    2m │
│    ▌  WEB-42  ✓ done 2m                                                                              │
│    ▌ landing page copy                                                              91% · $1.05 · 2m │
│  ▸ History · 2 left out                                                                          20d │
╰──────────────────────────────────────────────────────────────────────────────────────────────────────╯
[↵] open • [/] filter • [→←/lh] fold • [d] describe • [1..9] resume ★ • [⇧1..9] unstar • [?] help
```

## Why

Claude Code stores sessions as JSONL transcripts under `~/.claude/projects/`,
one directory per working dir (path-encoded). After a few weeks the directory
has dozens of sessions across many projects and the only ways to navigate are
`claude --resume` (which only sees the cwd you started it in) and `ls`.

`claudio` reads those transcripts directly and gives you a single live view: who's
running right now, what's been touched today, how close you are to a rate
limit, which sessions have grown to 80%+ of their context window, and a fast
way to resume any of them in a fresh terminal.

## Features

- **Session tree** — the home screen is one tree: client, project,
  session. Projects below a client root (`~/clientes/*`) hang from their
  client; the others are rows of their own. Each session shows its main
  ticket, its status and for how long (`! needs you 40s`, `◐ working 3m`),
  its title, its context use, its cost and its last activity. The most
  urgent come first, and a project row carries the most urgent status of
  its sessions, so a folded project still says someone waits. A session
  that needs you or finished its turn stays tinted until you look at it:
  Enter on it, or focus its window (i3, sway). Enter focuses the window of
  an open session or resumes a closed one.
- **Now and all** — by default the tree lists the open sessions and the
  ones used in the last three days (configurable); the rest waits in a
  folded History at the bottom. `:activity` lists every session, and the
  choice is kept. `/` filters by client, project, ticket or title, over
  every session.
- **Project table** — `Tab` switches from the tree to a table of every
  project (sessions, turns, tokens, last activity); Enter lists all the
  sessions of one, old ones included, with ticket, title, model and
  context use. `Tab` goes back to the tree, and claudio opens on the view
  used last.
- **User groups** — in the project table, your own cosmetic groups
  (`Clients`, `OSS`) gather projects under one row, folded until Enter
  opens it, with member counts and totals; a project can be in several.
  The table is drawn like the tree: each group in capitals and in a
  colour of its own, its projects marked with a bar of that colour, and
  the projects in no group last, under "Other projects".
  `:group create|add|rm|delete <name>` manages them, and a project made
  with `:new` from a group, or from a project in one, joins it.
- **Pinned** — starred sessions (`s`) sit on top whatever their age, in
  the order you starred them; the first nine carry the number key that
  resumes them.
- **Message a board** — `M` on the tree opens a box to write one
  message, over several lines if needed, and sends it to every open
  session of the board under the cursor (on a session: the board that
  holds the session, or that session alone). It goes through the inbox socket that
  [cross-session messaging](https://code.claude.com/docs/en/cross-session-messaging.md)
  opens in each session (claude 2.1.224 or later), so no window takes the
  focus. Each Claude reads it as a message from another session: it cannot
  approve a permission prompt and a `/command` in it arrives as text. A
  session busy on a turn queues it; one that skips permission prompts
  holds it until its user approves it.
- **Live detection** — sessions that are actively being written by a running
  `claude` process are flagged via `/proc/<pid>/comm` + `/proc/<pid>/cwd`.
  Resume / delete / move are refused on live transcripts to avoid corrupting
  in-flight writes.
- **Real rate-limit & context gauges** — a small bash hook (installed by
  `claudio init`) lets claudio read the same `rate_limits.{five_hour,seven_day}` and
  per-session `context_window.used_percentage` numbers your Claude statusline
  shows. Pro/Max subscriptions only — on API-key plans the fields are absent.
- **Session status** — with `claudio hooks install` (run by `claudio init`)
  each running session reports what it is doing: `◐` working, `!` waiting for
  a permission or an answer, `✓` finished its turn. Client and project rows
  show the most urgent status of their sessions and the header counts how
  many need you, are working, or finished a turn you have not looked at.
- **Desktop notifications** — while claudio is open, a notification tells
  you when a session starts waiting for your answer or finishes its turn.
  Turn them off with `[notify] enabled = false`. On i3 and sway the title
  starts with the workspace that holds the session's window
  (`(2) acme-api: finished`), and clicking the notification takes you to
  that window.
- **Your own titles and tickets** — a title you give a session (with
  `/rename` in Claude or `:title` in claudio) replaces the generated one.
  Leading issue keys become the session's tickets: `ACME-118 ACME-121
  nightly ETL retries` has two. `:title` writes the title the way `/rename`
  does, so `claude --resume` shows the same name. Each session row shows
  the main ticket (and `+N` for the rest), and
  `:ticket add | rm | main` edits them without retyping the title.
- **Titles that follow the ticket** — when you type an issue key the
  session's title does not have ("comment on ACME-118"), Claude asks
  whether to add it to the title, with a proposal you can accept, edit or
  decline. On yes it runs `claudio title`; each key is asked about once
  per session. See [Ticket in a prompt](#ticket-in-a-prompt).
- **Artifacts** — `a` (or `:artifacts`) on a session lists the files Claude
  created or edited in it, read from the transcript. Enter opens one with
  your desktop's default application, `e` in `$EDITOR`.
- **Conversation reader** — `v` (or `:view`) on a session shows its
  conversation without opening it: what you typed, Claude's replies, each
  tool call with the first lines of its result. `/` searches what was said,
  `t` expands Claude's reasoning. Read-only; to answer, resume the session.
- **Saved commands** — `:cmd` lists shell commands you saved, global or per
  project, and runs the chosen one in a new terminal in the project's
  directory. They live in `~/.config/claudio/commands.toml`.
- **Handoff** — `:handoff <focus>` continues one part of a session's work
  in a new session. The source session writes a note with only the context
  that part needs; the new session starts in the same directory with the
  note as its first message. Notes are kept in `~/.claude/handoffs/`.
- **Window labels and focus** — every session claudio opens gets a window
  title with the project, the session title and its tickets
  (`acme-api · ACME-118 nightly ETL retries [1a2b3c4d]`). Enter on a
  session that is already running takes you to that window instead of
  refusing. Focus works on i3, sway, Hyprland and, through `xdotool`, any
  X11 window manager.
- **Client headers** — every session window gets a header in its client's
  colour with the client, the tickets and the summary
  (`ACME  ACME-118  nightly ETL retries`), on i3 and sway. Claude Code's
  status line shows the same client badge in any terminal. The client is
  the folder under `~/clientes/`. Project names in claudio's tree carry
  the same colour, and `:color` picks it per project or per client.
- **Boards** — put two or more claudio sessions (`[boards] min_sessions`)
  on an i3 workspace of their own and claudio takes them as a board
  (`acme-api · ws 3`), with their layout, and follows them as sessions
  come and go. The tree lists it under each project it touches, before
  the project's sessions and set apart by a blank line; `w` there saves it, so it stays until you forget
  it, while an unsaved one is forgotten once closed for `[boards]
  auto_expire`. `S` on its row suspends a board: its windows close and its
  sessions end. Enter resumes it later on a new, empty workspace with the
  same layout, or takes you to it while it is open. `b` opens the list of
  every board. A
  board whose windows went away without a suspend (a reboot) resumes the
  same way. Needs i3.
- **Project rename** — override the auto-detected project name with anything,
  per-project, persisted in `~/.config/claudio/projects.toml`.
- **Resume in a new window** — Enter on a session launches it via
  `claude --resume <uuid>` in a terminal emulator picked up by autodetect
  (kitty / alacritty / wezterm / ghostty / foot / konsole / gnome-terminal /
  xfce4-terminal / terminator / tilix / urxvt / xterm / st) or overridden in
  `config.toml`.
- **Trash bin** — `:delete` gzip-archives a session to
  `~/.cache/claudio/trash/<uuid>/` with metadata sidecar; `:trash` lists the bin
  and `Enter` (with confirm modal) restores to the original path.
- **Move session cwd** — `:move` opens an interactive directory picker with
  `c` to create a new folder; on confirm, the JSONL is moved to the new
  encoded project dir and every embedded `cwd` field is rewritten.
- **Header** — one line on top of every screen: where you are, how many
  sessions need you, are working or finished a turn you have not seen
  (`✓ 2 unseen`), how many are open, today's
  tokens and the 5-hour and 7-day rate limits as bars with the time until
  they reset. On a narrow window it drops the reset times, today's tokens,
  the bars and the words, in that order.
- **Command mode** — k9s-style `:command` prompt with Tab completion (for
  `:consolidate`, the parent folder), color-coded toasts (red error / yellow
  warning / dim info) below the body.
- **Footer and help from one key list** — the footer shows the keys of what
  has the focus and drops the least useful ones when the window is narrow;
  keys that close windows or delete something are red. `?` lists every
  key by where it works, and every command, in as many columns as fit.
- **Vim keys** — `h j k l` mirror `←/↓/↑/→`. Arrows still work.
- **Responsive layout** — the body box stretches with the terminal and
  flexible columns (PROJECT, WORKING DIR, TITLE) absorb extra horizontal
  space.

## Installation

Requires a Linux host. Tested on Manjaro / Arch with Bash 5 and `jq` available
for the statusline hook.

### Arch / Manjaro (AUR)

```bash
yay -S claudio-git
```

This builds from the latest commit on `main`. `pacman -Rs claudio-git` to remove.

### Debian / Ubuntu and Fedora / RHEL

Download the package for your architecture from the
[latest release](https://github.com/matiri132/claudio/releases/latest):

```bash
sudo apt install ./claudio_<version>_amd64.deb      # Debian, Ubuntu
sudo dnf install ./claudio-<version>-1.x86_64.rpm   # Fedora, RHEL
claudio init
```

A static binary (`claudio-linux-amd64`, `claudio-linux-arm64`) is published
with each release for other distributions; `SHA256SUMS` lists the checksums.

### From source (any distro)

Requires Go 1.21+.

```bash
git clone https://github.com/matiri132/claudio.git
cd claudio
make install
```

`make install` builds the binary, copies it to `~/.local/bin/claudio`, and runs
`claudio init` to create `~/.config/claudio/config.toml` and wire claudio's statusline
hook into `~/.claude/settings.json` (with a backup).

To run without installing:

```bash
go build -o claudio ./cmd/claudio
./claudio init       # one-time setup
./claudio            # launch the TUI
```

### Updating

```bash
claudio update --check   # say whether a newer version is out, change nothing
claudio update           # install it
```

`claudio update` follows the channel the running binary comes from:

- **A release** (`claudio version` prints `v2.1.0`): it downloads
  `claudio-linux-<arch>` from the latest GitHub release and checks it
  against the release's `SHA256SUMS`. It never installs an older release
  than the one running unless given `--force`.
- **A build from source** (`v2.1.0-15-g4173019`, from `make install`): it
  keeps a copy of the repository in `~/.cache/claudio/src`, moves it to the
  latest `main` and builds it the way a release is built. Needs `git` and
  `go`.

`--release` and `--main` switch channel. Before replacing the binary it
runs the new one, keeps the current one as `~/.cache/claudio/claudio.prev`,
then runs `claudio init` to bring the installed scripts up to date, as
`make install` does. claudio windows already open keep the old version
until restarted. A binary under `/usr/bin` belongs to a package manager
(`pacman`, `apt`, `dnf`) and is updated with it: `claudio update` leaves
it alone.

## Quick start

After `claudio init` ran:

1. Start claudio with `claudio`.
2. The home screen is the session tree: clients, their projects and each
   project's sessions, the ones that need you first.
3. `j`/`k` move; `l`/`→` unfolds a row and `h`/`←` folds it or goes up to
   its parent. `↵` on a session takes you to its window, or resumes it in
   a new terminal when it is closed.
4. `/` filters the tree as you type; Esc clears the filter. `:activity`
   switches between the open and recent sessions and all of them.
5. `:` opens command mode. Try `:rename Yalo` on a project.
6. `?` opens a help card with every command and keybinding.

If the header shows `5h —` and `7d —` instead of the rate limits,
check `claudio statusline status` — it should report the hook as installed and
the most recent cached values. If not installed, run `claudio statusline install`.

## Commands

All start with `:` in command mode. Multi-word arguments are preserved
verbatim.

| Command | Action |
|---|---|
| `:q`, `:quit`, `:exit` | Quit claudio |
| `:sessions` / `:projects` | The session tree / the project table (also `Tab`); claudio opens on the one used last |
| `:group create <name>` | Create an empty user group of the project table |
| `:group add <name>` / `:group rm <name>` | Put the cursor's project in the group, or take it out (Tab completes the name) |
| `:group delete <name>` | Delete the user group, after confirming; its projects stay |
| `:rename <name>` | Cosmetic rename of the project under the cursor |
| `:rename ""` | Clear the override and revert to the auto-detected name |
| `:activity`, `:act` | Switch the tree between now (open and recent sessions) and all; the choice is kept |
| `:activity <time>` | Until claudio exits, list the closed sessions used in that time (`12h`, `3d`, `1w`; a number is days; `0`: none) |
| `:artifacts`, `:art` | Files Claude wrote or edited in the cursor's session (also `a`) |
| `:view`, `:v` | Read the conversation of the cursor's session (also `v`) |
| `:cmd` | Saved commands for the cursor's project; Enter runs one, `e` edits the file |
| `:cmd add [-g] <name> :: <command>` | Save a command for this project (`-g`: global) |
| `:handoff <focus>` | New session that continues `<focus>` from the cursor's session, with a focused note |
| `:handoff KEY.. :: <focus>` | Same, and the new session carries only those tickets (`:: <focus>` for none) |
| `:ticket` | Show the tickets of the cursor's session |
| `:ticket add KEY..` / `rm KEY..` / `main KEY` | Add or remove tickets, or make one the main ticket, keeping the summary |
| `:color [#rrggbb\|reset]` | Pick the colour of the project under the cursor (`:color client …` for its whole client) |
| `:board` | Every board: resume, suspend, save, forget (also `b`) |
| `:board suspend [name]` | Close the windows of the board under the cursor (or named) and end its sessions, after confirming |
| `:board resume [name]` | Reopen the sessions of a board on a new, empty workspace with the saved layout |
| `:board save [name]` / `:board unsave [name]` | Keep the board whatever its age, or make it auto again |
| `:board rename <name>` | Name the board under the cursor, and save it |
| `:board forget [name]` | Drop a board from the list; its sessions are not touched |
| `:board delete [name]` | Close the windows of the board's open sessions, end them and drop the board, after confirming |
| `:title <text>` | Set the title of the cursor's session; leading `KEY-123` words are its tickets |
| `:delete`, `:del`, `:rm` | Move the cursor's session to the trash (confirm modal) |
| `:trash` | Switch to the trash view |
| `:move`, `:mv` | Open the directory picker for the cursor's session |

## Keybindings

| Key | Action |
|---|---|
| `↵` | Tree: focus or resume the session, resume or focus the board, fold or unfold any other row. Project table: list the project's sessions, or open or fold a user group; session table: focus or resume |
| `Tab` | Switch between the tree and the project table (in command mode: complete) |
| `→` / `l`, `←` / `h` | Tree: unfold, fold; on a row without children `←` goes up to its parent |
| `↑↓` / `j k`, `g` / `G`, `Ctrl+D` / `Ctrl+U` | Move; first / last row; a quarter of the screen |
| `/` | Tree: filter by client, project, ticket or title; Esc clears it |
| `esc` / `h` / `backspace` | Back / cancel (session table, cards, trash, roadmap, move browser) |
| `d` | Describe the session or the project under the cursor |
| `b` | Boards (inside the list: `↵` resume or focus, `S` suspend, `w` save / unsave, `x` forget, `D` close and delete) |
| `M` | Tree: write one message to every open session of the board (or to the session); `Ctrl+S` sends it |
| `w` | Tree, on a board: save it so it stays listed, or make it auto again |
| `S` | Tree, on a board: close its windows and end its sessions, to resume them later, after confirming |
| `D` | Tree or session table: send the session to the trash; tree, on a board: close its windows, end its sessions and delete it; after confirming |
| `s` | Star or unstar the session |
| `1`…`9` | Home screen: resume the starred session with that number |
| `Shift+1`…`9` | Home screen: unstar the starred session with that number (US layout) |
| `r` | Refresh |
| `c` | Create folder (inside `:move` browser) |
| `:` | Enter command mode |
| `y` / `n` | Confirm / cancel (inside confirm modals) |
| `?` | Toggle help card |
| `Ctrl+C` | Quit (safety) |

## Configuration

### `~/.config/claudio/config.toml`

```toml
[terminal]
name = "alacritty"
# command = "alacritty -e bash -c {cmd}"   # optional override
# set_title = false                         # do not label session windows

[claude]
bin = "claude"
limit_5h = 220000000     # tokens, used for the rate-limit gauge fallback
limit_7d = 1000000000
remote_control = true    # optional: start every session with Remote Control
```

With `remote_control = true` every session claudio opens is started with
`--remote-control`, so it can be followed from claude.ai/code and the
mobile app. It needs a claude.ai login (not an API key); see
<https://code.claude.com/docs/en/remote-control>.

Notifications use `notify-send`. On i3 and sway, the title starts with the
workspace of the session's window, `(2) acme-api: needs your answer`, for
sessions opened from claudio. Clicking a notification focuses the session's
window and switches to its workspace (any window manager claudio can
focus). The click is the notification's default action: it needs
`notify-send` with `--action` (libnotify 0.7.10 or later) and a
notification daemon that invokes the default action on click; with dunst,
`mouse_left_click = do_action, close_current` in `dunstrc`. The click only
works while claudio is open.

claudio looks for boards and saves them every two minutes while it runs:

```toml
[boards]
autosave = "2m"       # how often: any Go duration of 30s or more; "off" turns it off
min_sessions = 2      # claudio sessions alone on a workspace that make a board; 1 or more
auto_expire = "3d"    # an auto board closed or suspended this long is forgotten; "0": never
```

To disable notifications or use another notifier (no click then):

```toml
[notify]
enabled = false
# command = ["/usr/bin/my-notifier", "--flag"]   # title and body are appended
```

In now mode the tree lists the open sessions, the starred ones and the
closed ones used recently; the rest waits in the History. Times count from a session's last message and
read like `90m`, `12h`, `3d`, `1w` or `1d12h`; a bare number is days.
`:activity <time>` changes `closed_idle` until claudio exits:

```toml
[activity]
closed_idle = "3d"     # closed sessions stay this long; "0": none (default "3d")
open_idle = "7d"       # open sessions with no message for this long leave; "0": never (default)
show_closed = true     # false: no closed sessions, whatever closed_idle says
show_starred = true    # false: starred sessions only when open or recent
```

The tree shows every board, whatever `closed_idle` says: an auto board
leaves it when `[boards] auto_expire` forgets it.

Run `claudio init` to generate it with sensible defaults. The terminal autodetect
walks `$CLAUDIO_TERMINAL → $TERM_PROGRAM → $PATH probe` in priority order.

### `~/.config/claudio/projects.toml`

```toml
[groups."Clients"]                 # user groups of the project table (:group)

[groups."OSS"]
notes = "open source projects"

[projects."/home/foo/git/yalo"]
name = "Yalo"
groups = ["Clients"]

[sessions."11111111-1111-4111-8111-111111111111"]
starred = true
starred_at = 1795000000000000000   # star order: the number keys follow it

[ui]
show_all = true                    # :activity, every session in the tree
view = "projects"                  # Tab: open on the project table ("" or absent: the tree)
```

claudio rewrites this file on every metadata change. Hand-editing works but only
fields documented above are read.

### Clients and colours

A session's client is the first folder below a client root; outside every
root it is the project name. Each client gets a colour from a fixed palette,
chosen by name, so it keeps it everywhere and across runs. A project uses
its client's colour until it is given its own.

The colour shows on the client and project names in the tree, on the
window header and on the status line badge. `:color` opens a picker for
the project under the cursor (or the project of the board or session
under it):
Enter sets it for that project, `c` for the whole client, `r` returns the
project to its client's colour. Any other colour: `:color #rrggbb`,
`:color client #rrggbb`, `:color reset`, `:color client reset`.

Order, first match wins: the project's own colour, the client's colour set
in claudio, `[clients.colors]`, the palette. The selected row is drawn in
the selection colours only, so the name stays readable.

```toml
[clients]
roots = ["~/clientes/*"]      # the default; ~/clientes/acme/api → client "acme"

[clients.colors]
acme = "#7aa2f7"              # optional; :color client #rrggbb in claudio does the same

[terminal]
# set_header = false          # no window headers (the status line badge stays)
```

The header is drawn by the window manager: i3 and sway with a Pango font
(`font pango:…` in their config). Window borders keep the colours of your
window manager config; only the title bar is per client. The status line
badge needs claudio's status line (`claudio init` installs or updates it).

### Migrating existing sessions

Sessions from before claudio 2.1 rarely have a title of their own, so their
window header and badge show only the client. `claudio migrate` estimates a
title with tickets from what each recent session contains:

```bash
claudio migrate                 # sessions active in the last 14 days (--days N); changes nothing
$EDITOR ~/.cache/claudio/migrate/plan.txt   # fix titles, delete lines to skip sessions
claudio migrate --apply         # write the titles, update the installed scripts
```

Tickets come from the issue keys you typed, keys passed to issue-tracker
tools, folders named after a ticket and the git branch. Keys that only
Claude mentioned, or that appear in file contents and commands, are not
used. The summary is the title Claude Code generated. Sessions where no
ticket was found keep their generated title unless you edit them in the
plan. A running session's title is written when it stops. Every apply
leaves a log with the previous titles next to the plan.

Afterwards, close each running session and reopen it from claudio so its
window gets the identity used for focus and headers.

### Window identity

Every session window claudio opens gets a `WM_WINDOW_ROLE` of
`claudio-<session id>` from the terminal emulator, so the window manager
can find it from the moment it appears. Supported emulators: terminator
(`-r`). With `[terminal] command = "..."`, put `{role}` where your emulator
takes a role or class option. Windows without a role are still found by the
marker in their title.

```bash
claudio wm                              # detected window manager and capabilities
claudio wm focus <session id>           # bring a session window to the front
claudio wm where <session id>           # workspace that holds it
claudio wm snapshot <id> <id> > l.json  # layout of the workspaces holding them
claudio wm restore l.json my-board      # new workspace "N: my-board" prepared with that layout
```

### Boards

A board is a set of claudio sessions and the layout of their workspace.
claudio looks at the screen on its own while it runs (`[boards] autosave`)
and keeps the boards in `~/.local/share/claudio/boards.json`.

- **Found:** an i3 workspace that holds two or more sessions opened from
  claudio (`[boards] min_sessions`, which can be 1) and no other window
  becomes an `auto` board, named after its
  main project and the workspace (`acme-api · ws 3`). claudio's own window
  does not count; a browser, a plain terminal or a `claude` started by
  hand does, and two sessions beside it are not a board.
- **Followed:** from then on the board follows its sessions. A session
  moved onto its workspace joins it, one moved away leaves it, and other
  windows are ignored. The board goes with its sessions when they all move
  to another workspace.
- **Saved:** `w` on its row in the tree (or in the list, or
  `:board save`) keeps the board whatever its age; `w` again (`:board
  unsave`) makes it auto again. `:board rename <name>` names the board
  under the cursor and saves it. A saved board keeps following its
  sessions while it is open.
- **Forgotten:** an auto board closed for longer than `[boards]
  auto_expire` (`"3d"` by default; `"0"`: never) is dropped from the tree
  and the list. A saved one stays until `x` in the list or `:board forget`.
- **Deleted:** `D` on its row in the tree (or in the list, or
  `:board delete`) asks, then closes the windows of the board's open
  sessions, wherever they are, waits for them to end and drops the board.
  The conversations are kept. `x` drops the board and leaves its windows
  open.

| State | Meaning | Automatic saves |
|---|---|---|
| `open` | Its windows were on screen at the last save | Follow its sessions |
| `suspended` | Put away with `:board suspend` | Leave it alone |
| `closed` | Its windows went away without a suspend: closed by hand, a crash, a reboot | Leave it alone |

- **Suspend** saves the layout, closes every window of the board and waits
  for the sessions to end. An auto board is saved as well, so it is not
  forgotten while it waits to be resumed; a session that outlives its window gets
  `SIGTERM`. The conversation is kept (Claude Code writes it as it goes),
  so `claude --resume` brings it back. A turn in progress is cut short and
  text typed but not sent is lost; the confirmation says how many sessions
  are working or waiting.
- **Resume** rebuilds the saved workspace on a new, empty one
  (`N: <name>`, lowest free number) and reopens the sessions that are not
  running; each window takes its old place and size as it appears.
  Sessions that are running already stay where they are.
- **A suspended or closed board is not overwritten** when some of its
  sessions are opened by hand: resume the board to bring the rest back.
  Sessions opened together on a workspace of their own make a new auto
  board.
- **Boards from earlier builds**, one per project, are split into one auto
  board per workspace the first time this version reads `boards.json`; the
  old file is kept as `boards.json.v1.bak`.

### `~/.config/claudio/commands.toml`

```toml
[[command]]
name = "sso login"
run = "aws sso login --profile $AWS_PROFILE"

[[command]]
name = "plan"
run = "terraform plan"
project = "/home/foo/git/acme-infra"   # offered there and below
```

Commands run through your login shell in a new terminal, with claudio's
environment. Refer to secrets by variable name; never write them here.

### Statusline hook

`claudio init` writes a shell script to `~/.local/share/claudio/statusline.sh` and
points `statusLine.command` in `~/.claude/settings.json` at it. The script:

1. Tees Claude's status-line JSON to `~/.cache/claudio/sessions/<session_id>.json`
   for claudio to read.
2. Renders the usual `folder (branch) [model] ctx:NN% [5h:N% 7d:N%]` line so
   Claude's UI is unchanged.

`claudio statusline uninstall` restores the previous `statusLine` value (saved
to `~/.config/claudio/statusline-backup.json` during install).

### Status hooks

`claudio init` (or `claudio hooks install`) writes
`~/.local/share/claudio/status-hook.sh` and registers it in
`~/.claude/settings.json` for six Claude Code hook events: `SessionStart`,
`UserPromptSubmit`, `PostToolUse`, `Notification`, `Stop` and `SessionEnd`.
The script writes one word per session to `~/.cache/claudio/status/<id>`
and always exits 0, so it cannot block or slow a session in any visible
way. It prints nothing, except for the offer described below. Only claudio's own entries are added and removed: hooks
you already have, on those events or others, are left as they are.

Sessions started before the hooks were installed report nothing until they
are restarted. A session whose process is gone never shows a status, even
if its last word was "working". `claudio hooks status` shows what is
installed; `claudio hooks uninstall` removes it.

### Ticket in a prompt

On `UserPromptSubmit`, when the prompt holds something shaped like an issue
key, the status hook runs `claudio hook ticket`. claudio looks for keys the
session's title does not have yet and, if there are any, prints a short
request that Claude Code adds to Claude's context for that turn: ask the
user, before working on the request, whether to set the title to the
proposal (`ACME-118` plus the current summary; Claude writes a summary when
there is none). If the user accepts, Claude runs:

```bash
claudio title --session <id> 'ACME-118 nightly ETL retries'
```

`claudio title` sets the title like `:title` does. In a running session it
is shown at once by claudio, the window header and the status line, and
written to the transcript when the session ends; `claude --resume` lists it
from then on.

What counts as a key: upper-case `PROJ-123` typed by you. Lower-case
words (`web-01`), one-letter prefixes (`S3-2026`), standards and time zones
(`UTF-8`, `ISO-8601`, `UTC-3`) and versions (`EKS-1.29`) do not. A prompt
with more than three new keys is taken for a list and ignored. A title
holds at most three keys. Each key is brought up once per session, whatever
the answer (`~/.cache/claudio/ticket-asked/<id>`).

Claude asks through its own question tool, so the answer is yours, but
running `claudio title` still goes through Claude Code's permissions. To
skip that second prompt, allow it in `~/.claude/settings.json`:
`"permissions": {"allow": ["Bash(claudio title:*)"]}`.

Turn it off with:

```toml
[titles]
ask_on_ticket = false
```

Installed scripts are updated by `claudio init`; an older claudio on the
`PATH` simply prints nothing.

## Architecture

```
┌──────────────────────────────────────────────────────────────────┐
│                          cmd/claudio (main)                          │
│  Subcommand router: init, statusline install/uninstall/status     │
└──────────────────────────────────────────────────────────────────┘
                                  │
        ┌──────────┬──────────────┼──────────────┬──────────────┐
        ▼          ▼              ▼              ▼              ▼
┌────────────┐ ┌─────────┐ ┌─────────────┐ ┌─────────┐ ┌─────────────┐
│   config   │ │ metadata│ │  statusline │ │  trash  │ │     tui     │
│ (settings) │ │ (groups,│ │  (hook +    │ │ (gzip + │ │ (Bubble Tea │
│            │ │ renames)│ │   cache)    │ │  meta)  │ │  views)     │
└────────────┘ └─────────┘ └─────────────┘ └─────────┘ └─────────────┘
        │          │              │              │              │
        └──────────┴──────────────┼──────────────┴──────────────┘
                                  ▼
                          ┌───────────────┐
                          │    domain     │
                          │  (Session,    │
                          │   Group)      │
                          └───────────────┘
                                  ▲
                ┌─────────────────┼─────────────────┐
                │                 │                 │
        ┌───────────────┐ ┌────────────┐  ┌────────────────┐
        │   claudefs    │ │   procs    │  │     mover      │
        │ (JSONL parse, │ │ (/proc live│  │ (move + cwd    │
        │  discover)    │ │  detect)   │  │  rewrite)      │
        └───────────────┘ └────────────┘  └────────────────┘
```

- **claudefs** streams JSONL transcripts and produces a `domain.SessionSummary`
  per file (id, title, model, cwd, token totals, timestamps).
- **procs** identifies live `claude` processes via `/proc/<pid>/comm` and reads
  their cwd to flag matching sessions as live.
- **domain.BuildGroups** clusters sessions by their shallowest ancestor that is
  itself a session path (so `~/git/yalo/assesment` sessions roll into the
  `~/git/yalo` group).
- **statusline** owns a bash script installed into `~/.claude/settings.json`
  that persists Claude's status-line JSON to a per-session cache file. claudio
  reads it to display real rate-limit and context percentages.
- **mover** moves a JSONL between project dirs and rewrites every `cwd` field
  in every entry so the relocated session sees the new path.
- **trash** gzip-archives sessions to `~/.cache/claudio/trash/<uuid>/` with a
  metadata sidecar so they can be restored cleanly.
- **tui** is the Bubble Tea program: a single `SessionsView` with multiple
  modes (groups / detail / describe / confirm / trash / move / help) routed
  through one `App` that owns command mode and Tab completion.

## Caveats

- **Linux only.** Live detection uses `/proc`; the terminal launcher targets
  X11 / Wayland desktops. macOS and Windows aren't supported.
- **Real rate-limit numbers require a Claude.ai Pro / Max subscription.**
  On API-key plans the `rate_limits` field is absent from Claude's
  status-line JSON and the header shows `5h —` and `7d —`. Values older
  than five minutes are drawn in grey.
- **The cap defaults (`220M`, `1B`) are guesses.** Anthropic doesn't publish
  exact per-plan caps. Tune `limit_5h` and `limit_7d` in `config.toml` to
  match what you observe.
- **`claudio statusline install` modifies `~/.claude/settings.json`.** It backs
  up the previous `statusLine` value to `statusline-backup.json` and the
  uninstall command restores it. If you manage Claude settings via a
  dotfile manager, watch for conflicts.
- **`jq` is required by the statusline script.** Most modern Linux distros
  have it; the script fails silently if it's missing (Claude's statusline
  just won't render).
- **Window managers.** Focusing and arranging session windows goes through
  `internal/wm`. i3 can focus, save / restore layouts and list session
  windows, so boards work on i3 only; sway, Hyprland and other X11 window
  managers (through `xdotool`) can focus. `claudio wm` shows what was
  detected on your desktop.
- **Boards hold only sessions opened from claudio** in an emulator that
  sets the window role (terminator). A session started by hand, or a new
  session with no message yet, is not part of any board, and on a
  workspace it counts as another window. claudio tells its own window by
  its title, `claudio`, which it sets when it starts. A session
  switched inside its window with `/resume` or `/clear` keeps the board
  entry of the session the window was opened for.
- **Live sessions are never resumed, deleted or moved.** Two `claude`
  processes writing the same JSONL would corrupt the transcript. Enter on a
  live session focuses its window; to delete or move it, close it first.
- **Focusing needs a session opened from claudio.** The window is found by
  a marker in its title. A session started by hand, a desktop without a
  supported tool (GNOME on Wayland), or `set_title = false` fall back to a
  message saying the session is running.
- **Project path encoding is lossy.** A directory like
  `~/git/yalo/client-context-yalo` (literal hyphens) encodes to the same
  string format as a slash-separated path. claudio reads the real `cwd` from
  inside the JSONL when available — but legacy sessions or sessions whose
  encoded dir was renamed may show the lossy decoded version.

## Development

```bash
go build ./...           # all packages
go build -o claudio ./cmd/claudio
go test ./...            # short tests
make test                # same
```

Tests never touch the real `~/.claude`, `~/.config/claudio` or `~/.cache`:
they run against the fictional transcripts in `testdata/claude/` with a
temporary `HOME` (`internal/testkit`). Golden files are regenerated with
`go test ./... -update`; review the diff before committing it.

### Trying a binary before merging

```bash
make smoke                  # build + binary-level checks in a throwaway HOME
make try PR=12              # run PR #12 against fictional fixtures (level 1)
make try PR=12 LEVEL=2      # ... against a copy of your real data
make try PR=12 LEVEL=3      # ... against real data and the real claude (backs up first)
make try PR=some/branch     # a branch on origin, before its PR exists
make try PR=local           # same, for the current working tree
```

To see session status and notifications without the real `claude`, keep
`make try` open and, from a second terminal, simulate a running session in
its sandbox:

```bash
make sim E=start      # a fake claude starts in initech-web
make sim E=working    # ◐
make sim E=waiting    # !  and a desktop notification
make sim E=done       # ✓  and a desktop notification
make sim E=stop
make sim E=where      # where the sandbox of the last make try is
```

`make try` stores the binary under `~/.cache/claudio/pr/<PR>/` and never
replaces the installed `claudio`. Levels 1 and 2 use a fake `claude`
(`scripts/fake-claude.sh`) that records how it was invoked instead of
calling a model. `claudio version` prints the build and the level in use.

The TUI is a single Bubble Tea program. New commands plug into
`internal/tui/app.go::execCommand` (one switch case + a `cmd<Name>` helper).
New view modes go into `internal/tui/sessions.go` as another `viewMode`
constant + handler branches.

## License

MIT — see [LICENSE](LICENSE).
