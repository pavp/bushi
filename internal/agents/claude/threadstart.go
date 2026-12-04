package claude

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/threads"
	"github.com/pavp/bushi/internal/threads/adapter"
)

// ThreadStart is what StartThread did.
type ThreadStart struct {
	Thread                     int
	Branch, Worktree, Document string
	Handle, Blocked            string
	Copied, Notes              []string
}

// StartThread starts the k-th set of threads: of the plan cwd's branch owns as thread k, when the start rule
// allows it (threads.StartRule, under the cap config.json sets): a worktree on its first slice
// branch, its own task document approved from the coordinator's, the ignored local files, its state file,
// and a session launched through a with its brief. Nothing is pressed or answered for the user: a dialog at
// start-up leaves the thread blocked and its tab focused.
func StartThread(cwd string, k int, a adapter.Adapter) (ThreadStart, error) {
	res := ThreadStart{Thread: k}
	if !a.Detect() {
		return res, errors.New("bushi thread start runs only inside a Herdr terminal with hc on PATH")
	}
	c, err := findCoordinator(cwd)
	if err != nil {
		return res, err
	}
	root, parent, src, common, task := c.root, c.parent, c.src, c.common, c.task
	if taskdoc.FrontmatterValue(src, "thread") != "" {
		return res, errors.New("a thread cannot start threads of its own; start threads from the coordinator's session")
	}
	all, err := threads.List(common)
	if err != nil {
		return res, err
	}
	for _, s := range all {
		if s.Task == task && s.Version < threads.StateVersion {
			return res, fmt.Errorf("thread %d of %s was recorded when a thread was a substack, and is not read as a thread set; let it finish and run bushi thread clean %d, then start again", s.Thread, task, s.Thread)
		}
	}
	if s, err := threads.Read(common, task, k); err == nil && s.State == threads.Blocked && s.Reason == "trust" {
		return resumeThread(common, s, a)
	}
	for _, s := range all {
		if s.Task == task && s.Thread == k {
			return res, fmt.Errorf("thread %d of %s is already recorded (%s); run bushi thread clean first", k, task, s.State)
		}
	}
	if err := threads.StartRule(src, k, all, threadCap()); err != nil {
		return res, err
	}
	feature := taskdoc.FrontmatterValue(src, "branch")
	start, err := gitOutput(root, "rev-parse", "--short", feature)
	if err != nil {
		return res, fmt.Errorf("branch %s: %w", feature, err)
	}
	doc, rows, err := threads.WorkerDocument(src, k, start)
	if err != nil {
		return res, err
	}
	var branches []string
	var nums []int
	for _, r := range rows {
		branches = append(branches, fmt.Sprintf("%s-%d-%s", feature, r.Number, r.Name))
		nums = append(nums, r.Number)
	}
	res.Branch = branches[0]
	if res.Worktree, err = a.WorktreeDir(root, res.Branch); err != nil {
		return res, err
	}
	if out, err := exec.Command("git", "-C", root, "worktree", "add", "-b", res.Branch, res.Worktree, feature).CombinedOutput(); err != nil {
		return res, fmt.Errorf("git worktree add: %v: %s", err, strings.TrimSpace(string(out)))
	}
	res.Document = filepath.Join(res.Worktree, taskdoc.Dir, task+".md")
	approved := false
	undo := func(err error) (ThreadStart, error) {
		// Only the entry this run wrote goes; through a linked .bushi the path can name the coordinator's own.
		if approved && realPath(res.Document) != realPath(parent) {
			dropPlanEntry(root, res.Document)
		}
		exec.Command("git", "-C", root, "worktree", "remove", "--force", res.Worktree).Run()
		exec.Command("git", "-C", root, "branch", "-D", res.Branch).Run()
		return res, err
	}
	rel := filepath.Join(taskdoc.Dir, task+".md")
	if err := threads.WriteInside(res.Worktree, rel, doc); errors.Is(err, os.ErrExist) {
		return undo(fmt.Errorf("branch %s already holds %s, a committed task document; a thread's document is written by bushi thread start, so remove it from the branch first", feature, rel))
	} else if err != nil {
		return undo(err)
	}
	if err := ApproveThread(root, parent, res.Document); err != nil {
		return undo(err)
	}
	approved = true
	if res.Copied, err = threads.CopyEnvironment(root, res.Worktree); err != nil {
		return undo(err)
	}
	port, err := threads.FreePortBlock(41000 + (k-1)*100)
	if err != nil {
		return undo(err)
	}
	env := threads.Env(root, res.Worktree, k, port)
	// A Herdr terminal starts from the server's environment, not this shell's: carry over where this session
	// keeps its Claude config, Bushi home and Engram server. Never a token: these show in the terminal's argv.
	for _, k := range []string{"CLAUDE_CONFIG_DIR", "BUSHI_HOME", "ENGRAM_URL", "ENGRAM_SOCKET", "ENGRAM_PORT", "ENGRAM_DATA_DIR"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	st := threads.State{Task: task, Thread: k, Slices: nums, Branches: branches, Worktree: res.Worktree,
		Document: res.Document, ParentDocument: parent, Base: start, Adapter: a.Name()}
	if err := threads.Create(common, st); err != nil {
		return undo(err)
	}
	name := hcName("bushi-" + task + "-" + strconv.Itoa(k))
	started, err := a.Launch(adapter.Spec{Name: name, Dir: res.Worktree, Env: env, Argv: []string{"claude"},
		Brief: brief(task, k, res.Document), Labels: map[string]string{"bushi.task": task, "bushi.thread": strconv.Itoa(k)}})
	res.Handle, res.Blocked, res.Notes = started.Handle, started.Blocked, started.Notes
	if err := threads.Update(common, task, k, func(s *threads.State) { s.Handle = started.Handle }); err != nil {
		return res, err
	}
	if err != nil {
		_ = threads.Set(common, task, k, threads.Failed, err.Error())
		return res, err
	}
	if started.Blocked != "" {
		if err := threads.Set(common, task, k, threads.Blocked, started.Blocked); err != nil {
			return res, err
		}
		if err := a.Focus(started.Handle); err != nil {
			res.Notes = append(res.Notes, "tab not focused: "+err.Error())
		}
	}
	return res, nil
}

// coordinator is the task cwd's branch owns, as the coordinator sees it.
type coordinator struct {
	root, parent, common, task string
	src                        []byte
}

// findCoordinator resolves the repository root, the task document owning its branch, that task's name and the
// git common directory the thread state files live under.
func findCoordinator(cwd string) (coordinator, error) {
	var c coordinator
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return c, err
	}
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	docs := BranchDocuments(root, branch)
	if len(docs) == 0 {
		return c, fmt.Errorf("no task document owns branch %s", branch)
	}
	c.root, c.parent = root, docs[0]
	if c.src, err = os.ReadFile(c.parent); err != nil {
		return c, err
	}
	if c.common, err = threads.CommonDir(root); err != nil {
		return c, err
	}
	c.task = taskdoc.FrontmatterValue(c.src, "task")
	if !taskdoc.ValidName(c.task) || c.task != strings.TrimSuffix(filepath.Base(c.parent), ".md") {
		return c, fmt.Errorf("task: %q in %s is not a task name matching its file", c.task, c.parent)
	}
	return c, nil
}

// dropPlanEntry forgets the plan-gate entry of doc, so a start that failed leaves no approval behind.
func dropPlanEntry(cwd, doc string) {
	file, ok := planGateFile(cwd)
	if !ok {
		return
	}
	defer lockState(file)()
	st, err := loadPlanGate(file)
	if err != nil {
		return
	}
	key := realPath(doc)
	if _, ok := st[key]; !ok {
		return
	}
	delete(st, key)
	if err := savePlanGate(file, st); err != nil {
		logGate("thread-start", err)
	}
}

// resumeThread sends the brief to a thread whose start-up dialog the user has answered since.
func resumeThread(common string, s threads.State, a adapter.Adapter) (ThreadStart, error) {
	res := ThreadStart{Thread: s.Thread, Worktree: s.Worktree, Document: s.Document, Handle: s.Handle}
	if len(s.Branches) > 0 {
		res.Branch = s.Branches[0]
	}
	if err := a.Send(s.Handle, brief(s.Task, s.Thread, s.Document)); errors.Is(err, adapter.ErrBlocked) {
		res.Blocked = "trust"
		if err := a.Focus(s.Handle); err != nil {
			res.Notes = append(res.Notes, "tab not focused: "+err.Error())
		}
		return res, nil
	} else if err != nil {
		return res, err
	}
	return res, threads.Set(common, s.Task, s.Thread, threads.Starting, "")
}

// threadCap is the cap config.json sets on a task's working threads; an unreadable config keeps the default.
func threadCap() int {
	dir, err := configDir()
	if err != nil {
		return config.DefaultThreadCap
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return config.DefaultThreadCap
	}
	return cfg.Threads()
}

var hcInvalid = regexp.MustCompile(`[^a-z0-9_-]+`)

// hcName fits hc's terminal name rule: 1-32 of a-z 0-9 - _.
func hcName(s string) string {
	s = hcInvalid.ReplaceAllString(strings.ToLower(s), "-")
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}

// brief is the thread's first message; it opens with a tag, so the plan gate never reads it as the user's.
func brief(task string, k int, document string) string {
	return fmt.Sprintf("<bushi-thread task=%q thread=\"%d\" coordinator=%q> You are thread %d of task %s, a Bushi session in your own worktree. "+
		"Your task document is %s: read it up to ## Log, then build its slices in order on the branches its slice rows name, "+
		"with Bushi's usual commits, checks and evidence. A question about scope goes to the coordinator, not the user: "+
		"send it with hc send %s \"<question>\" and end your turn. You are done when every task is checked, each slice has its evidence "+
		"and the tree is clean.</bushi-thread>", task, k, os.Getenv("HC_TERMINAL_ID"), k, task, document, os.Getenv("HC_TERMINAL_ID"))
}
