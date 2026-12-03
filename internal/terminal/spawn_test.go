package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/launch"
)

func TestBuildScriptInvokesClaudioRun(t *testing.T) {
	o := launch.Options{Cwd: "/w/acme api", SessionID: "abc-123"}
	got := buildScript("/opt/claudio", o, "/tmp/log")
	want := `'/opt/claudio' 'run' '--cwd' '/w/acme api' '--session' 'abc-123'`
	if !strings.Contains(got, "\n"+want+"\n") {
		t.Errorf("script does not contain the run line %q:\n%s", want, got)
	}
	if strings.Contains(got, "--resume") {
		t.Error("the claude flags must be decided by `claudio run`, not written in the script")
	}
}

// The script is executed by a real shell: quoting must survive spaces,
// single quotes and text that looks like flags or expansions.
func TestBuildScriptQuotingSurvivesTheShell(t *testing.T) {
	dir := t.TempDir()
	cwd := filepath.Join(dir, "it's a dir")
	if err := os.Mkdir(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	// A stand-in for the claudio binary that records its arguments.
	rec := filepath.Join(dir, "rec.txt")
	self := filepath.Join(dir, "fake claudio")
	stub := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + rec + "'\n"
	if err := os.WriteFile(self, []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	o := launch.Options{
		Cwd:           cwd,
		NewSessionID:  "11111111-2222-4333-8444-555555555555",
		Name:          `ACME-1 it's "quoted" $HOME`,
		InitialPrompt: "/init --not-a-flag `id` $(id)",
	}
	script := buildScript(self, o, filepath.Join(dir, "spawn.log"))
	if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	data, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	want := launch.RunArgs(o)
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("arguments reaching `claudio run`:\n got %q\nwant %q", got, want)
	}
	logData, _ := os.ReadFile(filepath.Join(dir, "spawn.log"))
	if !strings.Contains(string(logData), "exit=0") {
		t.Errorf("spawn log missing exit code: %q", logData)
	}
}

func TestResolveArgvRole(t *testing.T) {
	cfg := config.Default()
	cfg.Terminal.Name = "terminator"
	argv, err := resolveArgv(cfg, "echo hi", "claudio-abc")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"terminator", "-r", "claudio-abc", "-x", "bash", "--noprofile", "--norc", "-c", "echo hi"}
	if strings.Join(argv, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("terminator with role: %q", argv)
	}
	// No role, or an emulator without a verified role option: unchanged.
	if argv, _ := resolveArgv(cfg, "echo hi", ""); argv[1] != "-x" {
		t.Errorf("terminator without role: %q", argv)
	}
	cfg.Terminal.Name = "alacritty"
	if argv, _ := resolveArgv(cfg, "echo hi", "claudio-abc"); strings.Contains(strings.Join(argv, " "), "claudio-abc") {
		t.Errorf("alacritty got a role argument it was never verified with: %q", argv)
	}
	// A custom command can take the role through {role}.
	cfg.Terminal.Command = "myterm --role={role} -e {cmd}"
	argv, _ = resolveArgv(cfg, "echo hi", "claudio-abc")
	if argv[2] != "myterm --role=claudio-abc -e echo hi" {
		t.Errorf("custom command: %q", argv)
	}
	argv, _ = resolveArgv(cfg, "echo hi", "")
	if argv[2] != "myterm --role= -e echo hi" {
		t.Errorf("custom command without role: %q", argv)
	}
}
