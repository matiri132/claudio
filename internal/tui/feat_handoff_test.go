package tui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/handoff"
	"github.com/matiri132/claudio/internal/launch"
)

func stubHandoff(t *testing.T, reply string, runErr error) (args *[]string, spawned *launch.Options, spawnErr *error) {
	t.Helper()
	savedR, savedS := handoffRunner, handoffSpawn
	t.Cleanup(func() { handoffRunner, handoffSpawn = savedR, savedS })
	var gotArgs []string
	var gotOpts launch.Options
	var sErr error
	handoffRunner = func(_ context.Context, _ string, a []string, _ string, _ []string) (string, error) {
		gotArgs = a
		return reply, runErr
	}
	handoffSpawn = func(_ config.Config, o launch.Options) error {
		gotOpts = o
		return sErr
	}
	return &gotArgs, &gotOpts, &sErr
}

func TestHandoffCommand(t *testing.T) {
	args, spawned, _ := stubHandoff(t, "Title: retry tests\n\n## State\nRetries are in place; tests are missing.\n", nil)
	app := newTestApp(t)

	if exec1(t, app, "handoff write the tests"); !strings.Contains(app.View(), "needs a session under the cursor") {
		t.Error("project list: must ask for a session")
	}
	selectSessionPrefix(t, app, "1111") // session 1111, tickets ACME-118 ACME-121
	if exec1(t, app, "handoff"); !strings.Contains(app.View(), "<what the new session will work on>") {
		t.Error("no focus: must show the usage")
	}

	msg := exec1(t, app, "handoff write the tests for the retry wrapper")
	res, ok := msg.(ResultMsg)
	if !ok || res.Err != "" || !res.Reload || !strings.Contains(res.Info, "ACME-118 ACME-121 retry tests") {
		t.Fatalf("result = %#v", msg)
	}

	// The source session was asked without touching its transcript.
	want := handoff.Args("11111111-1111-4111-8111-111111111111", "write the tests for the retry wrapper")
	if strings.Join(*args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("claude args = %q", *args)
	}
	for _, flag := range []string{"--fork-session", "--no-session-persistence"} {
		if !strings.Contains(strings.Join(*args, " "), flag) {
			t.Errorf("missing %s", flag)
		}
	}

	// The new session: same directory, known id, titled, first message in a file.
	if spawned.Cwd != "/home/u/acme-api" || spawned.NewSessionID == "" || spawned.SessionID != "" ||
		spawned.Name != "ACME-118 ACME-121 retry tests" || spawned.InitialPrompt != "" {
		t.Errorf("spawn options = %+v", *spawned)
	}
	prompt, err := os.ReadFile(spawned.PromptFile)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(spawned.PromptFile); fi.Mode().Perm() != 0o600 {
		t.Errorf("prompt file mode = %v", fi.Mode().Perm())
	}
	note, err := os.ReadFile(handoff.Path(spawned.NewSessionID))
	if err != nil {
		t.Fatalf("note not saved: %v", err)
	}
	for _, want := range []string{"Retries are in place; tests are missing."} {
		if !strings.Contains(string(prompt), want) || !strings.Contains(string(note), want) {
			t.Errorf("%q missing from the prompt or the note", want)
		}
	}
	if strings.Contains(string(note), "Title: retry tests") {
		t.Error("the title line leaked into the note")
	}
}

func TestHandoffFailures(t *testing.T) {
	_, spawned, spawnErr := stubHandoff(t, "", errors.New("claude exited 1: not logged in"))
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111")

	res, _ := exec1(t, app, "handoff anything").(ResultMsg)
	if !strings.Contains(res.Err, "not logged in") || spawned.Cwd != "" {
		t.Errorf("runner failure: %+v, spawned=%+v", res, *spawned)
	}

	// Note written but the terminal fails: say where the note is.
	handoffRunner = func(context.Context, string, []string, string, []string) (string, error) {
		return "Title: x y\n\nbody", nil
	}
	*spawnErr = errors.New("no terminal configured")
	res, _ = exec1(t, app, "handoff anything").(ResultMsg)
	if !strings.Contains(res.Err, "note saved at") || !strings.Contains(res.Err, "no terminal configured") {
		t.Errorf("spawn failure: %+v", res)
	}
	if left, _ := os.ReadDir(handoffPromptDir()); len(left) != 0 {
		t.Errorf("prompt file left behind after a failed spawn: %v", left)
	}
}

func TestHandoffRefusesLiveSession(t *testing.T) {
	args, _, _ := stubHandoff(t, "Title: a b\n\nbody", nil)
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111")
	app.Sessions().CursorSession().Live = true
	if msg := exec1(t, app, "handoff something"); msg != nil || len(*args) != 0 {
		t.Errorf("a running session must be refused before anything runs: %#v", msg)
	}
	if !strings.Contains(app.View(), "session is running") {
		t.Error("refusal not explained")
	}
}
