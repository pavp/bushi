package execrun

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

type countingWriter struct {
	b      bytes.Buffer
	writes int
}

func (c *countingWriter) Write(p []byte) (int, error) { c.writes++; return c.b.Write(p) }

func TestStreamCleansEveryLineAndKeepsEachOnceAcrossStdoutAndStderr(t *testing.T) {
	script := `printf '\033[1;32m==>\033[0m Fetching\n'; printf 'a 10%%\ra 100%%\r\n'; printf 'crlf\r\n'; printf '\n';
i=0; while [ $i -lt 400 ]; do echo "o$i"; echo "e$i" >&2; i=$((i+1)); done; printf 'x\ry'`
	var w countingWriter
	res, err := Stream(context.Background(), []string{"sh", "-c", script}, 10*time.Second, &w)
	if err != nil {
		t.Fatal(err)
	}
	s := w.b.String()
	// stdout and stderr are separate pipes, so a stderr line may come first.
	framed := "\n" + s
	if strings.ContainsAny(s, "\r\x1b") {
		t.Errorf("CR or ESC left: %q", s[:200])
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) != 4+800+1 || w.writes != len(lines) {
		t.Errorf("%d lines in %d writes", len(lines), w.writes)
	}
	for _, want := range []string{"==> Fetching", "a 100%", "crlf", "", "y"} {
		found := false
		for _, l := range lines {
			if l == want {
				found = true
			}
		}
		if !found {
			t.Errorf("no line %q", want)
		}
	}
	for i := 0; i < 400; i++ {
		for _, p := range []string{"o", "e"} {
			if strings.Count(framed, "\n"+p+strconv.Itoa(i)+"\n") != 1 {
				t.Errorf("%s%d not exactly once", p, i)
			}
		}
	}
	if !bytes.Contains(res.Stdout, []byte("\x1b[1;32m")) || !bytes.Contains(res.Stdout, []byte("a 10%\r")) {
		t.Error("Result.Stdout is not the raw output")
	}
	if _, err := Stream(context.Background(), []string{"sh", "-c", "echo boom >&2; exit 3"}, 5*time.Second, &countingWriter{}); err == nil || !strings.Contains(err.Error(), "exit 3: boom") {
		t.Errorf("err %v", err)
	}
}
