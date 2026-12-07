package status

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteCountsDroppedTasksApart(t *testing.T) {
	src := []byte("---\ntask: x\nbranch: feat/x\n---\n\n## Tasks\n\n- [x] T1 S1 a: a. Route: inline. Commit abc1234.\n- [-] T2 S1 b: b. Route: inline.\n- [ ] T3 S1 c: c. Route: inline.\n")
	var out bytes.Buffer
	Write(&out, Input{Repo: t.TempDir(), Path: "x.md", Branch: "feat/x", Src: src})
	if !strings.Contains(out.String(), "tasks: 1 of 3 done, 1 dropped; next: T3 c\n") {
		t.Errorf("got:\n%s", out.String())
	}
}
