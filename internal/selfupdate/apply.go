package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

type Outcome struct {
	Code     int
	Replaced bool
	From, To string
	// Installed says how bushi was installed: for ExitManual, why it cannot be replaced and the command that can.
	Installed Installed
}

// Apply replaces the running bushi with the latest release when one is newer, with brew or from the
// release download. It never converges: the caller does, in the new binary when Replaced.
func Apply(ctx context.Context, d Deps, w io.Writer) Outcome {
	r, err := Check(ctx, d)
	o := Outcome{From: d.Version, Installed: r.Installed}
	if code, done := writeHead(w, r, err); done {
		o.Code = code
		return o
	}
	if r.Installed.Method == Manual {
		o.Code = ExitManual
		return o
	}
	if r.Newer() {
		fmt.Fprintln(w, newerLine(r))
		return o
	}
	if !r.Available() {
		fmt.Fprintf(w, "bushi %s is the latest release\n", r.Version)
		return o
	}
	prev, _ := ParseVersion(d.Version)
	if r.Installed.Method == Brew && r.BrewTarget != nil && !prev.Less(*r.BrewTarget) {
		fresh, err := brewRefresh(ctx, streamTo(d, w), d.Run, r.Installed.Brew, Formula)
		if err != nil {
			fmt.Fprintf(w, "bushi upgrade failed: %v; bushi stays at %s\n", err, d.Version)
			o.Code = ExitFailed
			return o
		}
		r.BrewTarget = &fresh
		if prev.Less(fresh) {
			fmt.Fprintf(w, "brew update refreshed the formula; brew now offers %s\n", fresh)
		}
		if !prev.Less(*r.BrewTarget) {
			fmt.Fprintf(w, "brew offers %s, not newer than bushi %s; nothing to upgrade with brew yet\n", r.BrewTarget, d.Version)
			return o
		}
	}
	var to Version
	if r.Installed.Method == Brew {
		to, err = upgradeWithBrew(ctx, d, w, r.Installed.Brew, prev)
	} else {
		to, err = r.Latest, replaceFromRelease(ctx, d, r.Latest)
	}
	if err != nil {
		fmt.Fprintf(w, "bushi upgrade failed: %v\n", err)
		o.Code = ExitFailed
		return o
	}
	o.Replaced, o.To = true, to.String()
	fmt.Fprintf(w, "replaced bushi %s with %s\n", d.Version, o.To)
	return o
}

// streamTo runs a command through d.Stream with its output going to w.
func streamTo(d Deps, w io.Writer) execrun.Runner {
	return func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		return d.Stream(ctx, argv, timeout, w)
	}
}

func upgradeWithBrew(ctx context.Context, d Deps, w io.Writer, brew string, prev Version) (Version, error) {
	if err := BrewUpgrade(ctx, streamTo(d, w), brew); err != nil {
		return Version{}, err
	}
	got, err := VersionOf(ctx, d.Run, d.Stable)
	if err != nil {
		return Version{}, err
	}
	if !prev.Less(got) {
		return Version{}, fmt.Errorf("brew upgrade left bushi at %s (still %s); the formula may lag the release or be pinned", d.Stable, got)
	}
	return got, nil
}

func replaceFromRelease(ctx context.Context, d Deps, latest Version) error {
	bin, err := Download(ctx, d.HTTP, d.Repo, "v"+latest.String(), d.GOOS, d.GOARCH)
	if err != nil {
		return err
	}
	return Replace(d.Resolved, bin, func(staged string) error {
		got, err := VersionOf(ctx, d.Run, staged)
		if err != nil {
			return err
		}
		if got != latest {
			return errors.New("it reports version " + got.String() + ", not " + latest.String())
		}
		return nil
	})
}
