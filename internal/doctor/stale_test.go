package doctor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/globalrecord"
)

func TestStaleInstallsAreReportedWithoutPruning(t *testing.T) {
	recordDir := t.TempDir()
	live := t.TempDir()
	os.MkdirAll(filepath.Join(live, "bushi"), 0o700)
	os.WriteFile(filepath.Join(live, "bushi", "manifest.json"), []byte(`{"schema":3,"artifacts":[]}`), 0o600)
	gone := filepath.Join(t.TempDir(), "gone")
	r := globalrecord.New()
	r.Add(live, "claude-code")
	r.Add(gone, "claude-code")
	globalrecord.Save(recordDir, r)
	before, _ := os.ReadFile(globalrecord.Path(recordDir))
	f := staleFinding(recordDir)
	if f.ID != "stale-installs" || f.Level != check.Warn || !strings.Contains(f.Message, gone) || strings.Contains(f.Message, live) {
		t.Errorf("finding = %+v", f)
	}
	if after, _ := os.ReadFile(globalrecord.Path(recordDir)); !bytes.Equal(before, after) {
		t.Error("doctor changed the global record")
	}
	r.Remove(gone)
	globalrecord.Save(recordDir, r)
	if f := staleFinding(recordDir); f.Level != check.OK {
		t.Errorf("no stale install: %+v", f)
	}
	os.WriteFile(globalrecord.Path(recordDir), []byte("{bad"), 0o600)
	if f := staleFinding(recordDir); f.Level != check.Warn || !strings.Contains(f.Message, "unreadable") {
		t.Errorf("corrupt record: %+v", f)
	}
}

func TestWriteAllJSONListsEachInstall(t *testing.T) {
	reports := []InstallReport{
		{ConfigDir: "/c/a", Report: Report{Findings: []check.Finding{{ID: "manifest", Level: check.OK}}}},
		{ConfigDir: "/c/b", Report: Report{Findings: []check.Finding{{ID: "manifest", Level: check.Fail}}}},
	}
	var buf bytes.Buffer
	if err := WriteAllJSON(&buf, reports); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Schema   int  `json:"schema"`
		Failed   bool `json:"failed"`
		Installs []struct {
			ConfigDir string `json:"configDir"`
			Failed    bool   `json:"failed"`
		} `json:"installs"`
	}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Schema != 1 || !out.Failed || len(out.Installs) != 2 || out.Installs[0].Failed || !out.Installs[1].Failed || out.Installs[1].ConfigDir != "/c/b" {
		t.Errorf("json = %s", buf.String())
	}
}
