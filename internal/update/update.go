// Package update replaces the running claudio binary with a newer one, from
// the channel it was built from: a GitHub release, verified against the
// release's SHA256SUMS, or the main branch, built from source with git and
// go the way `make dist` builds a release.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Channel is where new versions come from.
type Channel string

const (
	// Release: the latest GitHub release, as a prebuilt binary.
	Release Channel = "release"
	// Main: the main branch, built from source.
	Main Channel = "main"
)

// releaseTag is a version a release is tagged with: v2.1.0 or v2.1.0-rc.1.
var releaseTag = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(?:-rc\.(\d+))?$`)

// ChannelOf is the channel a build belongs to: a release tag is a
// release; anything else (git describe of a commit past a tag, a bare
// hash, "dev") was built from source.
func ChannelOf(version string) Channel {
	if releaseTag.MatchString(version) {
		return Release
	}
	return Main
}

// Newer reports whether release tag a is newer than release tag b. A final
// release is newer than its candidates. ok is false when either is not a
// release tag.
func Newer(a, b string) (newer, ok bool) {
	pa, oka := parseTag(a)
	pb, okb := parseTag(b)
	if !oka || !okb {
		return false, false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i], true
		}
	}
	return false, true
}

// parseTag gives major, minor, patch and a candidate rank: the rc number,
// or a value above any rc for a final release.
func parseTag(tag string) ([4]int, bool) {
	m := releaseTag.FindStringSubmatch(tag)
	if m == nil {
		return [4]int{}, false
	}
	var out [4]int
	for i := 1; i <= 3; i++ {
		out[i-1], _ = strconv.Atoi(m[i])
	}
	out[3] = 1 << 30
	if m[4] != "" {
		out[3], _ = strconv.Atoi(m[4])
	}
	return out, true
}

// describeBase is the release tag a git describe version starts from:
// v2.1.0 for v2.1.0-15-g4173019, "" when there is none.
func describeBase(version string) string {
	m := regexp.MustCompile(`^(v\d+\.\d+\.\d+(?:-rc\.\d+)?)-\d+-g[0-9a-f]+(?:-dirty)?$`).FindStringSubmatch(version)
	if m == nil {
		return ""
	}
	return m[1]
}

// describeHash is the commit of a git describe version: 4173019 for
// v2.1.0-15-g4173019 or for a bare 4173019, "" when it names none.
func describeHash(version string) string {
	version = strings.TrimSuffix(version, "-dirty")
	if m := regexp.MustCompile(`-g([0-9a-f]{7,40})$`).FindStringSubmatch(version); m != nil {
		return m[1]
	}
	if regexp.MustCompile(`^[0-9a-f]{7,40}$`).MatchString(version) {
		return version
	}
	return ""
}

// Updater replaces one claudio binary. Its fields are the outside world,
// replaced in tests.
type Updater struct {
	Current  string // version of the running binary
	Target   string // the binary to replace
	Repo     string // owner/name on GitHub
	API      string // GitHub API base URL
	GitURL   string // repository to clone for the main channel
	CacheDir string // where the source and the previous binary are kept
	Arch     string // GOARCH of the release binary to fetch
	HTTP     *http.Client
	Out      io.Writer
	// Run runs a command in dir with env added to the process
	// environment, and returns what it printed.
	Run func(ctx context.Context, dir string, env []string, name string, args ...string) (string, error)
	// LookPath finds a program, as exec.LookPath.
	LookPath func(string) (string, error)
}

// New is an Updater for the running binary.
func New(current, cacheDir string, out io.Writer) (*Updater, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return &Updater{
		Current:  current,
		Target:   exe,
		Repo:     "matiri132/claudio",
		API:      "https://api.github.com",
		GitURL:   "https://github.com/matiri132/claudio.git",
		CacheDir: cacheDir,
		Arch:     runtime.GOARCH,
		HTTP:     &http.Client{Timeout: 2 * time.Minute},
		Out:      out,
		Run:      runCommand,
		LookPath: exec.LookPath,
	}, nil
}

func runCommand(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 2000 {
			msg = "…" + msg[len(msg)-2000:]
		}
		return string(out), fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, msg)
	}
	return string(out), nil
}

// Options are the flags of `claudio update`.
type Options struct {
	Channel Channel // "" follows the running binary's channel
	Check   bool    // report what is available, change nothing
	Force   bool    // install even the same or an older version
}

// managedDirs hold binaries a package manager installed: they are updated
// with it, not over its head.
var managedDirs = []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}

// ErrManaged means the binary belongs to a package manager.
var ErrManaged = errors.New("installed by a package manager")

// Update runs `claudio update`.
func (u *Updater) Update(ctx context.Context, o Options) error {
	ch := o.Channel
	if ch == "" {
		ch = ChannelOf(u.Current)
	}
	if !o.Check {
		for _, d := range managedDirs {
			if filepath.Dir(u.Target) == d {
				return fmt.Errorf("%w (%s): update it with that package manager (pacman, apt, dnf), or install claudio in ~/.local/bin with make install", ErrManaged, u.Target)
			}
		}
	}
	if ch == Release {
		return u.fromRelease(ctx, o)
	}
	return u.fromMain(ctx, o)
}

// ----- release channel -----

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func (r release) asset(name string) string {
	for _, a := range r.Assets {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}

func (u *Updater) get(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "claudio-update")
	resp, err := u.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 200<<20))
}

func (u *Updater) fromRelease(ctx context.Context, o Options) error {
	body, err := u.get(ctx, u.API+"/repos/"+u.Repo+"/releases/latest")
	if err != nil {
		return fmt.Errorf("cannot read the latest release: %w", err)
	}
	var rel release
	if err := json.Unmarshal(body, &rel); err != nil || rel.Tag == "" {
		return fmt.Errorf("cannot read the latest release: unexpected answer from GitHub")
	}

	older := false
	switch {
	case u.Current == rel.Tag:
		older = true // the same: nothing to do
	case ChannelOf(u.Current) == Release:
		if newer, _ := Newer(u.Current, rel.Tag); newer {
			older = true
		}
	default:
		// A build from source past a tag at least as new as the release
		// holds everything in it.
		if base := describeBase(u.Current); base != "" {
			if newer, _ := Newer(rel.Tag, base); !newer {
				older = true
			}
		}
	}
	if o.Check {
		if older {
			fmt.Fprintf(u.Out, "claudio %s: up to date (latest release %s)\n", u.Current, rel.Tag)
		} else {
			fmt.Fprintf(u.Out, "claudio %s: release %s is available; run claudio update%s\n", u.Current, rel.Tag, flagFor(Release, u.Current))
		}
		return nil
	}
	if older && !o.Force {
		if u.Current == rel.Tag {
			fmt.Fprintf(u.Out, "claudio %s is the latest release\n", u.Current)
		} else {
			fmt.Fprintf(u.Out, "claudio %s is newer than the latest release %s; nothing to do (--force installs %s anyway)\n", u.Current, rel.Tag, rel.Tag)
		}
		return nil
	}

	name := "claudio-linux-" + u.Arch
	binURL, sumsURL := rel.asset(name), rel.asset("SHA256SUMS")
	if binURL == "" || sumsURL == "" {
		return fmt.Errorf("release %s has no %s or SHA256SUMS", rel.Tag, name)
	}
	fmt.Fprintf(u.Out, "downloading %s %s…\n", name, rel.Tag)
	sums, err := u.get(ctx, sumsURL)
	if err != nil {
		return err
	}
	want, err := sumFor(sums, name)
	if err != nil {
		return err
	}
	bin, err := u.get(ctx, binURL)
	if err != nil {
		return err
	}
	got := sha256.Sum256(bin)
	if hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("%s does not match its SHA256SUMS entry: download corrupted or tampered with; nothing was changed", name)
	}
	tmp, err := u.tempBinary()
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if err := os.WriteFile(tmp, bin, 0o755); err != nil {
		return err
	}
	return u.install(ctx, tmp, rel.Tag, Release)
}

// sumFor finds name's hash in a sha256sum listing.
func sumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS has no entry for %s", name)
}

// ----- main channel -----

func (u *Updater) fromMain(ctx context.Context, o Options) error {
	if _, err := u.LookPath("git"); err != nil {
		return fmt.Errorf("the main channel builds from source and needs git: %w (claudio update --release takes the latest release instead)", err)
	}
	if o.Check {
		out, err := u.Run(ctx, "", nil, "git", "ls-remote", u.GitURL, "refs/heads/main")
		if err != nil {
			return fmt.Errorf("cannot reach %s: %w", u.GitURL, err)
		}
		head := strings.Fields(out)
		if len(head) == 0 {
			return fmt.Errorf("%s has no main branch", u.GitURL)
		}
		if h := describeHash(u.Current); h != "" && strings.HasPrefix(head[0], h) {
			fmt.Fprintf(u.Out, "claudio %s: up to date with main\n", u.Current)
		} else {
			fmt.Fprintf(u.Out, "claudio %s: main is at %s; run claudio update%s\n", u.Current, head[0][:7], flagFor(Main, u.Current))
		}
		return nil
	}
	if _, err := u.LookPath("go"); err != nil {
		return fmt.Errorf("the main channel builds from source and needs go: %w (claudio update --release takes the latest release instead)", err)
	}

	src := filepath.Join(u.CacheDir, "src")
	if _, err := os.Stat(filepath.Join(src, ".git")); err != nil {
		fmt.Fprintf(u.Out, "cloning %s into %s…\n", u.GitURL, src)
		if err := os.MkdirAll(u.CacheDir, 0o755); err != nil {
			return err
		}
		_ = os.RemoveAll(src) // a half-made clone from an earlier attempt
		if _, err := u.Run(ctx, "", nil, "git", "clone", "--quiet", u.GitURL, src); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(u.Out, "fetching main…")
		if _, err := u.Run(ctx, src, nil, "git", "fetch", "--quiet", "--tags", "--force", "origin"); err != nil {
			return err
		}
	}
	// The copy is claudio's own: whatever is in it gives way to main.
	if _, err := u.Run(ctx, src, nil, "git", "checkout", "--quiet", "--force", "--detach", "origin/main"); err != nil {
		return err
	}
	out, err := u.Run(ctx, src, nil, "git", "describe", "--tags", "--always")
	if err != nil {
		return err
	}
	version := strings.TrimSpace(out)
	if version == u.Current && !o.Force {
		fmt.Fprintf(u.Out, "claudio %s is up to date with main\n", u.Current)
		return nil
	}

	tmp, err := u.tempBinary()
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	fmt.Fprintf(u.Out, "building %s…\n", version)
	if _, err := u.Run(ctx, src, []string{"CGO_ENABLED=0"}, "go", "build", "-trimpath",
		"-ldflags", "-s -w -X main.version="+version, "-o", tmp, "./cmd/claudio"); err != nil {
		return err
	}
	return u.install(ctx, tmp, version, Main)
}

// ----- install -----

// tempBinary is an empty file beside the target, so the final rename stays
// on one filesystem and replaces the binary in one step.
func (u *Updater) tempBinary() (string, error) {
	f, err := os.CreateTemp(filepath.Dir(u.Target), ".claudio-update-*")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", fmt.Errorf("cannot write %s: run claudio update with the rights to write there, or install claudio in ~/.local/bin with make install", filepath.Dir(u.Target))
		}
		return "", err
	}
	f.Close()
	return f.Name(), nil
}

// install checks that the new binary runs and reports the version it was
// built as, keeps a copy of the current one, puts the new one in its place
// and runs its `claudio init`, as make install does, so the scripts it
// installed for Claude Code match the new version.
func (u *Updater) install(ctx context.Context, tmp, version string, ch Channel) error {
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	out, err := u.Run(ctx, "", nil, tmp, "--version")
	if err != nil || !strings.HasPrefix(strings.TrimSpace(out), "claudio "+version) {
		return fmt.Errorf("the new binary does not run as expected (%q): nothing was changed", strings.TrimSpace(out))
	}
	prev := filepath.Join(u.CacheDir, "claudio.prev")
	if err := copyFile(u.Target, prev); err != nil {
		return fmt.Errorf("cannot keep a copy of the current binary: %w; nothing was changed", err)
	}
	if err := os.Rename(tmp, u.Target); err != nil {
		return err
	}
	fmt.Fprintf(u.Out, "updated %s: %s → %s (%s)\n", u.Target, u.Current, version, ch)
	if out, err := u.Run(ctx, "", nil, u.Target, "init"); err != nil {
		fmt.Fprintf(u.Out, "warning: claudio init failed, run it by hand: %v\n", err)
	} else if out = strings.TrimSpace(out); out != "" {
		fmt.Fprintln(u.Out, "  "+strings.ReplaceAll(out, "\n", "\n  "))
	}
	fmt.Fprintf(u.Out, "the previous binary is kept at %s; claudio windows already open run the old version until restarted\n", prev)
	return nil
}

func copyFile(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

// flagFor is the flag `claudio update` needs to take ch from a binary of
// version current: none when ch is the binary's own channel.
func flagFor(ch Channel, current string) string {
	if ChannelOf(current) == ch {
		return ""
	}
	return " --" + string(ch)
}
