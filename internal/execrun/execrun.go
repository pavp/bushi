// Package execrun runs external commands for install steps: stdin detached, a timeout, and the whole
// process group killed when it expires, so a tool that spawns helpers cannot outlive the run.
package execrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
)

type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Runner is the seam install steps call; tests replace it with a fake.
type Runner func(ctx context.Context, argv []string, timeout time.Duration) (Result, error)

// Streamer is Runner that also writes the output to w as it arrives, as Stream does.
type Streamer func(ctx context.Context, argv []string, timeout time.Duration, w io.Writer) (Result, error)

const stderrTail = 300

func Exec(ctx context.Context, argv []string, timeout time.Duration) (Result, error) {
	return run(ctx, argv, timeout, io.Discard, io.Discard)
}

// Stream is Exec that also writes the command's output to w as it arrives, one line per Write, with
// stdout and stderr sharing w. A line keeps only what follows its last carriage return, as a terminal
// shows a progress bar, and loses its ANSI sequences.
func Stream(ctx context.Context, argv []string, timeout time.Duration, w io.Writer) (Result, error) {
	var mu sync.Mutex
	out, errOut := &lines{w: w, mu: &mu}, &lines{w: w, mu: &mu}
	res, err := run(ctx, argv, timeout, out, errOut)
	out.flush()
	errOut.flush()
	return res, err
}

func run(ctx context.Context, argv []string, timeout time.Duration, outTo, errTo io.Writer) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.MultiWriter(&stdout, outTo), io.MultiWriter(&stderr, errTo)
	err := cmd.Run()
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if ctx.Err() == context.DeadlineExceeded {
		return res, fmt.Errorf("%s timed out after %s", strings.Join(argv, " "), timeout)
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, fmt.Errorf("%s: exit %d: %s", strings.Join(argv, " "), res.ExitCode, tail(res.Stderr))
	}
	if err != nil {
		return res, fmt.Errorf("%s: %w", strings.Join(argv, " "), err)
	}
	return res, nil
}

func tail(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > stderrTail {
		s = "..." + s[len(s)-stderrTail:]
	}
	return s
}

// lines buffers one stream to a newline and writes each cleaned line whole; mu keeps the two streams'
// lines from interleaving in w.
type lines struct {
	w   io.Writer
	mu  *sync.Mutex
	buf []byte
}

func (l *lines) Write(p []byte) (int, error) {
	l.buf = append(l.buf, p...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		l.emit(l.buf[:i])
		l.buf = l.buf[i+1:]
	}
}

func (l *lines) flush() {
	if len(l.buf) > 0 {
		l.emit(l.buf)
		l.buf = nil
	}
}

func (l *lines) emit(b []byte) {
	s := strings.TrimRight(string(b), "\r")
	s = ansi.Strip(s[strings.LastIndexByte(s, '\r')+1:])
	l.mu.Lock()
	defer l.mu.Unlock()
	io.WriteString(l.w, s+"\n")
}
