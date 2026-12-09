// Package ticketask notices issue keys the user types in a Claude Code
// session whose title does not have them yet, and asks Claude to offer the
// user a title with them.
//
// claudio's status hook passes every prompt that looks like it holds a key
// to `claudio hook ticket`, which calls Ask. Whatever Ask returns is printed
// on the hook's stdout, which Claude Code adds to Claude's context for that
// turn. Claude then asks the user and, if they accept, runs
// `claudio title`. Ask never changes a title itself.
package ticketask

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/titles"
)

// Input is the part of Claude Code's UserPromptSubmit hook payload Ask
// uses.
type Input struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	Prompt         string `json:"prompt"`
}

// MaxTickets keeps a title readable: Ask proposes at most this many keys
// in all, the ones the title already has included.
const MaxTickets = 3

// maxNewInOnePrompt: a prompt with more new keys than this is a list (a
// pasted board, a sprint), not the session's ticket, and Ask stays quiet.
const maxNewInOnePrompt = 3

var keyRe = regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,9}-[0-9]{1,7}\b`)

// notTrackers are prefixes of identifiers shaped like issue keys that are
// standards, time zones or versions, not tickets.
var notTrackers = map[string]bool{
	"AES": true, "CVE": true, "ECMA": true, "GMT": true, "HTTP": true,
	"IEC": true, "IEEE": true, "ISO": true, "PEP": true, "RFC": true,
	"RSA": true, "SHA": true, "SSL": true, "TLS": true, "UTC": true,
	"UTF": true, "COVID": true,
}

// Keys returns the issue keys in a prompt, in order of appearance and
// without repeats. Only upper-case keys count, as trackers write them:
// "web-01" or "python-3" are not tickets. It skips one-letter prefixes
// (sprint names like "S3-2026"), known non-tracker prefixes ("UTF-8") and
// versions ("EKS-1.29").
func Keys(prompt string) []string {
	var out []string
	seen := map[string]bool{}
	for _, loc := range keyRe.FindAllStringIndex(prompt, -1) {
		k := prompt[loc[0]:loc[1]]
		if rest := prompt[loc[1]:]; len(rest) > 1 && rest[0] == '.' && rest[1] >= '0' && rest[1] <= '9' {
			continue
		}
		prefix, _, _ := strings.Cut(k, "-")
		if notTrackers[prefix] || letters(prefix) < 2 || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

func letters(s string) int {
	n := 0
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			n++
		}
	}
	return n
}

// AskedDir holds, per session, the keys Ask already brought up, so it
// never asks twice about the same key in a session, whatever the answer.
func AskedDir() string { return filepath.Join(pathutil.CacheDir(), "ticket-asked") }

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func asked(sessionID string) map[string]bool {
	out := map[string]bool{}
	data, err := os.ReadFile(filepath.Join(AskedDir(), sessionID))
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out[l] = true
		}
	}
	return out
}

func remember(sessionID string, keys []string) error {
	if err := os.MkdirAll(AskedDir(), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(AskedDir(), sessionID), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(strings.Join(keys, "\n") + "\n")
	return err
}

// CurrentTitle returns the title a session shows: the one the user gave it
// (pending, tab-titles file or transcript), else the one Claude generated.
// own tells which of the two it is.
func CurrentTitle(sessionID, transcriptPath string) (title string, own bool) {
	custom, generated := transcriptTitles(transcriptPath)
	if t := titles.Effective(sessionID, custom); t != "" {
		return t, true
	}
	return generated, false
}

// transcriptTitles returns the last custom-title and the last ai-title of
// a transcript. Only lines that mention a title are decoded.
func transcriptTitles(path string) (custom, generated string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, []byte(`-title"`)) {
			continue
		}
		var e struct {
			Type        string `json:"type"`
			CustomTitle string `json:"customTitle"`
			AITitle     string `json:"aiTitle"`
		}
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		switch e.Type {
		case "custom-title":
			custom = e.CustomTitle
		case "ai-title":
			generated = e.AITitle
		}
	}
	return custom, generated
}

// Ask returns the text to add to Claude's context when the prompt brings
// up issue keys the session's title lacks and that were not brought up
// before in this session, or "" when there is nothing to ask. The keys it
// asks about are remembered before it returns.
func Ask(in Input) (string, error) {
	if !idRe.MatchString(in.SessionID) {
		return "", nil
	}
	keys := Keys(in.Prompt)
	if len(keys) == 0 {
		return "", nil
	}
	current, own := CurrentTitle(in.SessionID, in.TranscriptPath)
	have, summary := titles.Parse(current)
	if !own {
		// Keys at the start of a generated title are not the session's
		// tickets: only a title the user sets gives it tickets.
		have = nil
	}
	done := asked(in.SessionID)
	var fresh []string
	for _, k := range keys {
		if !done[k] && !contains(have, k) {
			fresh = append(fresh, k)
		}
	}
	if len(fresh) == 0 || len(fresh) > maxNewInOnePrompt {
		return "", nil
	}
	room := MaxTickets - len(have)
	if room <= 0 {
		return "", nil
	}
	if len(fresh) > room {
		fresh = fresh[:room]
	}
	if err := remember(in.SessionID, fresh); err != nil {
		return "", err
	}
	return message(in.SessionID, current, own, titles.Format(append(append([]string{}, have...), fresh...), summary), fresh, summary == ""), nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// message is what Claude reads. It starts with "claudio:", which the status
// hook checks before passing anything on.
func message(sessionID, current string, own bool, proposal string, keys []string, noSummary bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "claudio: the user's message mentions %s, which this session's title does not include.\n", strings.Join(keys, ", "))
	switch {
	case current == "":
		b.WriteString("Current title: none yet.\n")
	case own:
		fmt.Fprintf(&b, "Current title: %q (set by the user).\n", current)
	default:
		fmt.Fprintf(&b, "Current title: %q (generated by Claude Code).\n", current)
	}
	fmt.Fprintf(&b, "Proposed title: %q. Format: issue keys first, then a short summary.\n", proposal)
	if noSummary {
		b.WriteString("The proposal has no summary yet: add one of 3 to 8 words describing this session's task.\n")
	}
	b.WriteString("Before working on the request, ask the user once, in their language (with the AskUserQuestion tool if you have it), whether to set this session's title to the proposal. Offer to set it or leave the title as it is; they may also write their own.\n")
	fmt.Fprintf(&b, "If they accept, run this with the final title: claudio title --session %s %s\n", sessionID, shellQuote(proposal))
	b.WriteString("If they decline, do not ask again: claudio will not bring these keys up again in this session. Then continue with their request.")
	return b.String()
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
