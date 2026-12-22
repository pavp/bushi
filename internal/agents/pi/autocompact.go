package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/jsonedit"
)

// defaultKeep is Pi's compaction.keepRecentTokens when no setting gives one (docs/settings.md, Pi 1.10.0).
const defaultKeep = 20000

var sizeText = regexp.MustCompile(`^(\d+(?:\.\d+)?)([km]?)$`)

// Autocompact answers /bushi:autocompact: it shows the size at which Pi compacts the model in use, or saves the
// one the user typed in Pi's own settings, for that model alone.
func Autocompact(in io.Reader, out io.Writer, agentDir string) error {
	var w wireEvent
	if err := json.NewDecoder(in).Decode(&w); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(w.autocompact(filepath.Join(agentDir, "settings.json")))
}

func (w wireEvent) autocompact(settings string) reply {
	size, window := strings.ToLower(strings.TrimSpace(w.Size)), w.Usage.ContextWindow
	switch {
	case w.Model == "":
		return reply{Notice: "Choose a model first: Pi compacts at a size of its own for each"}
	case window <= 0:
		return reply{Notice: "Pi does not know the context window of " + w.Model + ", so no size can be set for it"}
	}
	off := w.Compaction.Enabled != nil && !*w.Compaction.Enabled
	at := func(reserve int) string {
		return fmt.Sprintf("%dK of %dK tokens", max(window-reserve, 0)/1000, window/1000)
	}
	if size == "" {
		state := "Pi compacts by itself at " + at(w.reserve()) + " with " + w.Model
		if off {
			state = "Automatic compaction is off, so Pi never compacts " + w.Model + "'s sessions by itself"
		}
		return reply{Notice: state + "\nSet another size with /bushi:autocompact 150k, or Pi's own with auto; turn automatic compaction on or off in Pi's /settings"}
	}

	path := []string{"compaction", "modelOverrides", w.Model, "reserveTokens"}
	reserve, op := w.ownReserve(), jsonedit.DeleteOp(path)
	if size != "auto" {
		least, most := (w.keep()+1000)/1000, (window-defaultReserve)/1000
		if least > most {
			return reply{Notice: fmt.Sprintf("The context window of %s, %dK tokens, is too small to set a size", w.Model, window/1000)}
		}
		tokens, ok := parseSize(size)
		if !ok || tokens < least*1000 || tokens > window-defaultReserve {
			return reply{Notice: fmt.Sprintf("%s is not a size Pi can use with %s: give one from %dK to %dK, such as 150k, or auto", size, w.Model, least, most)}
		}
		reserve = window - tokens
		op = jsonedit.SetOp(path, []byte(strconv.Itoa(reserve)))
	}
	if err := editSettings(settings, op); err != nil {
		return reply{Notice: "No size was saved: " + err.Error()}
	}

	project := filepath.Join(w.Cwd, ".pi", "settings.json")
	inUse := w.Compaction.ModelOverrides[w.Model].ReserveTokens
	// Pi reads a project's settings only once it trusts the project, so they count when the session shows their value.
	if own := reserveIn(project, w.Model); own != nil && inUse != nil && *own == *inUse {
		return reply{Notice: fmt.Sprintf("Saved, but %s sets its own size for %s, which wins in this project: Pi compacts at %s", project, w.Model, at(*own))}
	}
	compacts := "compacts at " + at(reserve) + " with " + w.Model
	if off {
		compacts += "\nAutomatic compaction is off, so this has no effect until you turn it on in Pi's /settings"
	}
	r := reply{Notice: "Pi now " + compacts, Later: "Saved: from the next /reload, Pi " + compacts, Reload: true}
	switch {
	case reserve == w.reserve():
		return reply{Notice: "Pi already " + compacts}
	case !w.Idle:
		return reply{Notice: r.Later}
	case w.RunningJobs == 1:
		r.Confirm = "Pi has to reload to use the new size, which stops the background command still running."
	case w.RunningJobs > 1:
		r.Confirm = fmt.Sprintf("Pi has to reload to use the new size, which stops the %d background commands still running.", w.RunningJobs)
	}
	return r
}

func parseSize(size string) (tokens int, ok bool) {
	m := sizeText.FindStringSubmatch(size)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	n *= map[string]float64{"": 1, "k": 1e3, "m": 1e6}[m[2]]
	return int(min(n, 1e12)), err == nil
}

// reserveIn is the reserve a Pi settings file gives one model, nil when it gives none.
func reserveIn(settings, model string) *int {
	var file struct {
		Compaction compaction `json:"compaction"`
	}
	data, err := os.ReadFile(settings)
	if err != nil || json.Unmarshal(data, &file) != nil {
		return nil
	}
	return file.Compaction.ModelOverrides[model].ReserveTokens
}

// editSettings changes Pi's settings file in place, as Pi does, and leaves an unchanged one alone.
func editSettings(path string, op jsonedit.Op) error {
	unlock, err := lockSettings(path)
	if err != nil {
		return err
	}
	defer unlock()
	doc, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(doc) > 0 && !json.Valid(doc) {
		return errors.New(path + " is not valid JSON")
	}
	edited, err := jsonedit.Apply(doc, []jsonedit.Op{op})
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if string(edited) == string(doc) {
		return nil
	}
	return os.WriteFile(path, edited, 0o644)
}

// lockSettings takes the lock Pi writes its settings under, proper-lockfile's: a directory beside the file, which
// is dead once 10 seconds pass without its owner touching it.
func lockSettings(path string) (unlock func(), err error) {
	lock := path + ".lock"
	for range 25 {
		if err = os.Mkdir(lock, 0o755); err == nil {
			return func() { _ = os.Remove(lock) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			_ = os.Remove(lock)
			continue
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil, errors.New("another process is writing " + path)
}
