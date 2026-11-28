package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pavp/bushi/internal/backstop"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/taskdoc"
)

// tailSize bounds the transcript read; the last assistant entry sits near the end.
const tailSize = 256 << 10

// PostToolBatch warns once when the main thread's context usage crosses the backstop threshold.
// A transcript it cannot read returns an error, which the hook log records, so a format change
// shows in bushi doctor instead of silencing the backstop.
func PostToolBatch(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.AgentType != "" {
		return nil
	}
	tokens, ok, err := lastUsage(input.TranscriptPath)
	if err != nil || !ok {
		return err
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	threshold := cfg.Resolve(nil).ContextBackstopTokensK
	warn, err := backstop.Observe(dir, input.SessionID, tokens, threshold, time.Now())
	if err != nil || !warn {
		return err
	}
	msg := fmt.Sprintf("Context usage reached about %dK tokens, past the context backstop of %dK.", tokens/1000, threshold)
	return json.NewEncoder(out).Encode(hookOutput{HookSpecificOutput: &hookSpecific{HookEventName: "PostToolBatch", AdditionalContext: msg}})
}

type transcriptEntry struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		Usage *struct {
			Input    *int `json:"input_tokens"`
			Creation *int `json:"cache_creation_input_tokens"`
			Read     *int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// lastUsage sums the context tokens of the last main-thread assistant entry. A short transcript with
// no assistant entry yet is not an error: the transcript is written asynchronously.
func lastUsage(path string) (int, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, false, err
	}
	start := max(info.Size()-tailSize, 0)
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
		return 0, false, err
	}
	var last *transcriptEntry
	sc := bufio.NewScanner(bytes.NewReader(buf))
	sc.Buffer(make([]byte, 0, 64<<10), tailSize)
	for sc.Scan() {
		var e transcriptEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Type == "assistant" && !e.IsSidechain {
			last = &e
		}
	}
	switch {
	case last == nil && start > 0:
		return 0, false, fmt.Errorf("no assistant entry in the last %d KiB of %s", tailSize>>10, path)
	case last == nil:
		return 0, false, nil
	}
	u := last.Message.Usage
	if u == nil || u.Input == nil || u.Creation == nil || u.Read == nil {
		return 0, false, fmt.Errorf("the last assistant entry of %s has no input, cache creation and cache read token counts", path)
	}
	return *u.Input + *u.Creation + *u.Read, true, nil
}

// docLimits are the task-document size limits from the Bushi config, else the defaults.
func docLimits() taskdoc.Limits {
	dir, err := configDir()
	if err != nil {
		return taskdoc.DefaultLimits()
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return taskdoc.DefaultLimits()
	}
	return taskdoc.LimitsFrom(cfg.Resolve(nil))
}

func configDir() (string, error) {
	home, _ := os.UserHomeDir()
	root, err := ResolveRoot(os.Getenv, home)
	return root.Dir, err
}
