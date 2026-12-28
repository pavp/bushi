package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shellSession is a session in a fresh repository whose Bash commands the test stands in for.
type shellSession struct {
	t    *testing.T
	id   string
	repo string
}

func newShellSession(t *testing.T) shellSession {
	withBushiConfig(t)
	s := shellSession{t, "s1", repoOnBranch(t, "feat/x")}
	runSessionStart(t, map[string]any{"session_id": s.id, "cwd": s.repo, "source": "startup"})
	return s
}

func (s shellSession) call(id string) map[string]any {
	return map[string]any{"session_id": s.id, "cwd": s.repo, "tool_name": "Bash", "tool_use_id": id, "tool_input": map[string]any{"command": "make gen"}}
}

func (s shellSession) write(name, body string) {
	s.t.Helper()
	path := filepath.Join(s.repo, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// bash runs work between the hooks of one command that succeeds.
func (s shellSession) bash(id string, work func()) {
	s.t.Helper()
	runHook(s.t, PreToolUseBash, s.call(id))
	work()
	runHook(s.t, PostToolUseBash, s.call(id))
}

// batch ends the tool batch that held calls.
func (s shellSession) batch(calls ...string) {
	s.t.Helper()
	transcript := filepath.Join(s.t.TempDir(), "t.jsonl")
	if err := os.WriteFile(transcript, nil, 0o644); err != nil {
		s.t.Fatal(err)
	}
	var ended []map[string]any
	for _, id := range calls {
		ended = append(ended, map[string]any{"tool_name": "Bash", "tool_use_id": id})
	}
	runHook(s.t, PostToolBatch, map[string]any{"session_id": s.id, "cwd": s.repo, "transcript_path": transcript, "tool_calls": ended})
}

func (s shellSession) edit(tool, key, name string) {
	s.t.Helper()
	runHook(s.t, PostToolUse, map[string]any{"session_id": s.id, "cwd": s.repo, "tool_name": tool, "tool_input": map[string]any{key: filepath.Join(s.repo, name)}})
}

func (s shellSession) stop() hookOutput {
	s.t.Helper()
	return runStopAlone(s.t, map[string]any{"session_id": s.id, "cwd": s.repo, "last_assistant_message": "Done.\n\nRisk: none"})
}

func (s shellSession) wantBlock(name string) {
	s.t.Helper()
	if got := s.stop(); got.Decision != "block" || !strings.Contains(got.Reason, name) {
		s.t.Errorf("want a block that names %s, got %+v", name, got)
	}
}

func (s shellSession) wantSilence() {
	s.t.Helper()
	if got := s.stop(); got.Decision != "" || got.SystemMessage != "" {
		s.t.Errorf("want nothing said, got %+v", got)
	}
}

// apart leaves a gap wider than the slack a command's start is given.
func apart() { time.Sleep(3 * clockSlack) }

func TestStopChecksAFileAShellCommandWrote(t *testing.T) {
	s := newShellSession(t)
	s.bash("b1", func() { s.write("go.mod", "module x\n") })
	s.wantBlock("go.mod")
}

func TestStopChecksAFileAFailedShellCommandWrote(t *testing.T) {
	s := newShellSession(t)
	runHook(t, PreToolUseBash, s.call("b1"))
	s.write("go.mod", "module x\n")
	s.batch("b1")
	s.wantBlock("go.mod")
}

func TestStopChecksAnOldFileAShellCommandMovedIn(t *testing.T) {
	s := newShellSession(t)
	from := filepath.Join(s.repo, ".git", "go.mod")
	if err := os.WriteFile(from, []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(from, old, old); err != nil {
		t.Fatal(err)
	}
	apart()
	s.bash("b1", func() {
		if err := os.Rename(from, filepath.Join(s.repo, "go.mod")); err != nil {
			t.Fatal(err)
		}
	})
	s.wantBlock("go.mod")
}

func TestStopIgnoresAFileChangedOutsideTheSessionsCommands(t *testing.T) {
	s := newShellSession(t)
	s.write("go.mod", "module x\n")
	apart()
	s.bash("b1", func() {})
	s.write("go.sum", "x\n")
	apart()
	s.bash("b2", func() {})
	s.wantSilence()
}

func TestStopTellsAnotherSessionsEditFromItsOwnCommand(t *testing.T) {
	s := newShellSession(t)
	other := s
	other.id = "s2"
	runSessionStart(t, map[string]any{"session_id": other.id, "cwd": s.repo, "source": "startup"})
	s.bash("b1", func() {
		s.write("go.mod", "module x\n")
		other.edit("Write", "file_path", "go.mod")
	})
	s.wantSilence()
	other.wantBlock("go.mod")

	apart()
	s.bash("b2", func() { s.write("go.mod", "module y\n") })
	s.wantBlock("go.mod")
}

func TestStopChecksAnEditedNotebook(t *testing.T) {
	s := newShellSession(t)
	s.write("internal/auth/a.ipynb", "{}\n")
	s.edit("NotebookEdit", "notebook_path", "internal/auth/a.ipynb")
	s.wantBlock("internal/auth/a.ipynb")
}

func TestStopIgnoresWhatChangedAfterAnInterruptedCommand(t *testing.T) {
	s := newShellSession(t)
	runHook(t, PreToolUseBash, s.call("b1"))
	apart()
	s.write("go.mod", "module x\n")
	apart()
	s.bash("b2", func() {})
	s.batch("b2")
	s.wantSilence()
}
