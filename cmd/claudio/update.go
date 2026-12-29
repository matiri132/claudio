package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/update"
)

// errUsage marks a bad command line: claudio exits 2 for it.
var errUsage = errors.New("usage")

// runUpdate is `claudio update [--check] [--release | --main] [--force]`.
func runUpdate(args []string) error {
	var o update.Options
	for _, a := range args {
		switch a {
		case "--check":
			o.Check = true
		case "--force":
			o.Force = true
		case "--release", "--main":
			ch := update.Channel(a[2:])
			if o.Channel != "" && o.Channel != ch {
				return fmt.Errorf("%w: --release and --main exclude each other", errUsage)
			}
			o.Channel = ch
		default:
			return fmt.Errorf("%w: unknown argument %q; use [--check] [--release | --main] [--force]", errUsage, a)
		}
	}
	// make try runs a PR's binary in a sandbox: replacing it, or
	// reaching the network for it, is not what a try is for.
	if lvl := os.Getenv("CLAUDIO_TRY_LEVEL"); lvl != "" && !o.Check {
		return fmt.Errorf("off under make try (level %s): it would replace the binary being tried", lvl)
	}
	u, err := update.New(version, pathutil.CacheDir(), os.Stdout)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return u.Update(ctx, o)
}
