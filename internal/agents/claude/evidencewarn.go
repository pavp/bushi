package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/pavp/bushi/internal/evidence"
)

const (
	evidenceWarnBytes   = 100 << 20
	evidenceWarnFolders = 50
	evidenceWarnEvery   = 7 * 24 * time.Hour
	// evidenceWarnOlderThan is bushi evidence prune's default --older-than, so the notice counts what it lists.
	evidenceWarnOlderThan = 30
)

// evidenceOffer tells the model, beside the user's notice, how to offer pruning once without deleting on its own.
func evidenceOffer(notice string) string {
	return "Bushi evidence notice, also shown to the user: " + notice + " After you finish the user's first request of this session, offer once, in one sentence, to list the evidence that can go. On a yes, run `bushi evidence prune` and show its list; run `bushi evidence prune --yes` only when the user answers yes to that list, and never --all unless the user asks for it. Silence, another topic or an unclear reply is a no: do not offer again this session. In a non-interactive run, do not offer.\n"
}

// evidenceWarning tells the user, at most once every evidenceWarnEvery per repository, that bushi evidence
// prune, run as typed, would free more than evidenceWarnBytes or prune more than evidenceWarnFolders branch
// folders. It plans offline from local files and refs, never the forge, and deletes nothing: pruning is the
// user's call.
func evidenceWarning(cwd string, now time.Time) string {
	if cwd == "" {
		return ""
	}
	common, err := commonDir(cwd)
	if err != nil {
		return ""
	}
	shown := filepath.Join(common, "bushi", "evidence-warned")
	if info, err := os.Stat(shown); err == nil && now.Sub(info.ModTime()) < evidenceWarnEvery {
		return ""
	}
	r, err := evidence.PlanPruneOffline(cwd, evidenceWarnOlderThan, now)
	if err != nil || len(r.Entries) == 0 {
		return ""
	}
	var freed int64
	prunable, folders := 0, 0
	for _, e := range r.Entries {
		if info, err := os.Lstat(e.Path); err == nil && info.IsDir() {
			folders++
		}
		if e.Remove {
			prunable++
			freed += e.Freed
		}
	}
	if freed <= evidenceWarnBytes && prunable <= evidenceWarnFolders {
		return ""
	}
	if err := os.WriteFile(shown, []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		return ""
	}
	return fmt.Sprintf("Bushi: \"bushi evidence prune\" can free %s of check evidence in this repository, from %d of %d branch folders. Run it to list what can go; it deletes nothing without --yes.", roundedUp(freed), prunable, folders)
}

// roundedUp names a byte count in B, KB or MB, rounded up so an amount over a limit never reads as the limit.
func roundedUp(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", (n+1<<10-1)>>10)
	}
	return fmt.Sprintf("%d MB", (n+1<<20-1)>>20)
}
