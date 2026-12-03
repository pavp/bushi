package claude

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/threads"
)

// recordedThread finds the thread cwd's task document runs: a document with thread: whose state file
// bushi thread start recorded. A session that is no thread, or one nobody recorded, is never written.
func recordedThread(cwd string) (common string, st threads.State, src []byte, ok bool) {
	doc := gateDocument(cwd)
	if doc == "" {
		return "", st, nil, false
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return "", st, nil, false
	}
	k, err := strconv.Atoi(taskdoc.FrontmatterValue(src, "thread"))
	if err != nil {
		return "", st, nil, false
	}
	if common, err = threads.CommonDir(cwd); err != nil {
		return "", st, nil, false
	}
	st, err = threads.Read(common, taskdoc.FrontmatterValue(src, "task"), k)
	return common, st, src, err == nil
}

// markThread records state and reason, with the worktree's HEAD, for the thread cwd runs, if any.
func markThread(cwd, state, reason string) {
	common, st, _, ok := recordedThread(cwd)
	if !ok {
		return
	}
	head, _ := gitOutput(cwd, "rev-parse", "HEAD")
	if err := threads.Update(common, st.Task, st.Thread, func(s *threads.State) { s.State, s.Reason, s.Head = state, reason, head }); err != nil {
		logGate("thread-state", err)
	}
}

// threadStop records a thread's turn as ready when its work can be integrated, else as waiting with why.
func threadStop(cwd string) {
	common, st, src, ok := recordedThread(cwd)
	if !ok {
		return
	}
	if why := notReady(cwd, common, src, st.Branches); len(why) > 0 {
		markThread(cwd, threads.Waiting, strings.Join(why, "; "))
		return
	}
	markThread(cwd, threads.Ready, "")
}

// notReady names each condition a thread's work misses: every task done, an evidence folder for the head of
// each of its slice branches, no high-risk commit unverified or blocked, and nothing uncommitted.
func notReady(root, common string, src []byte, branches []string) []string {
	var why, left []string
	for _, t := range taskdoc.Tasks(src) {
		if !t.Done {
			left = append(left, t.ID)
		}
	}
	if len(left) > 0 {
		why = append(why, "tasks left: "+strings.Join(left, ", "))
	}
	for _, b := range branches {
		head, err := gitOutput(root, "rev-parse", "--verify", "--quiet", b+"^{commit}")
		if err != nil {
			why = append(why, "no branch "+b)
		} else if !hasEvidence(common, b, head) {
			why = append(why, "no evidence for "+b+" at "+head[:7])
		}
	}
	if unverifiedProblem(root, "HEAD") != "" {
		why = append(why, "high-risk commits unverified or blocked")
	}
	if out, err := gitOutput(root, "status", "--porcelain"); err != nil || out != "" {
		why = append(why, "uncommitted changes")
	}
	return why
}

// hasEvidence reports whether branch has an evidence folder for head, named by its short sha.
func hasEvidence(common, branch, head string) bool {
	dir := filepath.Join(common, "bushi", "evidence", strings.ReplaceAll(branch, "/", "-"))
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if len(e.Name()) >= 7 && strings.HasPrefix(head, e.Name()) {
			if _, err := os.Stat(filepath.Join(dir, e.Name(), "pr-block.md")); err == nil {
				return true
			}
		}
	}
	return false
}

// Notification records the thread as blocked when Claude Code shows a prompt only the user can answer: a
// permission request or a question dialog. Its message is the reason; an idle reminder changes nothing.
func Notification(in io.Reader, out io.Writer) error {
	var input struct {
		hookInput
		Type    string `json:"notification_type"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.Type == "permission_prompt" || input.Type == "elicitation_dialog" {
		markThread(input.Cwd, threads.Blocked, input.Message)
	}
	return nil
}
