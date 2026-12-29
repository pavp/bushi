package capture

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// terminalRows is the height commands see; the width is a card's.
const terminalRows = 50

// colorEnv asks commands to keep their colors where no terminal can be opened; a value the user already set wins.
var colorEnv = []string{"CLICOLOR_FORCE=1", "FORCE_COLOR=1"}

// pagerEnv names the variables that choose a pager; a tool's own one wins over PAGER.
var pagerEnv = []string{"PAGER", "GIT_PAGER", "MANPAGER", "BAT_PAGER", "GH_PAGER", "DELTA_PAGER", "AWS_PAGER", "SYSTEMD_PAGER"}

// A terminal ends each line with "\r\n", and with more "\r" when it was busy.
var terminalLineEnd = regexp.MustCompile(`\r+\n`)

// Run runs argv in a terminal as wide as a card, so it prints the colors and layout a user sees, and returns its
// output and exit code; err is set only when the command could not start or was stopped because it waits for a key,
// since it has no input and no pager.
func Run(argv []string) ([]byte, int, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	// Agents run their shells with NO_COLOR, which would hide the colors a user sees.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "NO_COLOR=") })
	for _, name := range pagerEnv {
		cmd.Env = append(cmd.Env, name+"=cat")
	}
	if term := os.Getenv("TERM"); term == "" || term == "dumb" {
		cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	}
	out, err := output(cmd)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out, exit.ExitCode(), nil
	}
	if err != nil {
		return nil, 0, err
	}
	return out, 0, nil
}

// output runs cmd in a pseudo-terminal, or over a pipe where the system opens none, as in some sandboxes.
func output(cmd *exec.Cmd) ([]byte, error) {
	var out bytes.Buffer
	screen, tty, err := pty.Open()
	if err != nil {
		for _, kv := range colorEnv {
			if _, set := os.LookupEnv(kv[:len(kv)-2]); !set {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		cmd.Stdout, cmd.Stderr = &out, &out
		err = cmd.Run()
		return out.Bytes(), err
	}
	defer screen.Close()
	err = pty.Setsize(tty, &pty.Winsize{Rows: terminalRows, Cols: soloColumns})
	if err == nil {
		err = endInput(tty)
	}
	if err != nil {
		tty.Close()
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = tty, tty
	read := make(chan struct{})
	go func() {
		// The read ends with an error once every process has closed the terminal, on Linux always.
		io.Copy(&out, screen)
		close(read)
	}()
	err = runAlone(cmd, tty)
	tty.Close()
	if errors.Is(err, errStopped) {
		return nil, err
	}
	<-read
	return terminalLineEnd.ReplaceAll(out.Bytes(), []byte("\n")), err
}

// endInput makes every read from the terminal find its end at once, until a command changes that.
func endInput(tty *os.File) error {
	mode, err := unix.IoctlGetTermios(int(tty.Fd()), getTermios)
	if err != nil {
		return err
	}
	mode.Lflag &^= unix.ICANON | unix.ECHO
	mode.Cc[unix.VMIN], mode.Cc[unix.VTIME] = 0, 0
	return unix.IoctlSetTermios(int(tty.Fd()), setTermios, mode)
}

// wantsKeys tells whether a command set the terminal to wait for single keys, as pagers and full-screen programs do.
func wantsKeys(tty *os.File) bool {
	mode, err := unix.IoctlGetTermios(int(tty.Fd()), getTermios)
	return err == nil && mode.Lflag&unix.ICANON == 0 && mode.Cc[unix.VMIN] > 0
}

var errStopped = errors.New("stopped")

// keyWait is how long a command may keep the terminal waiting for a key; some set it for a moment only.
const keyWait = 2 * time.Second

// runAlone runs cmd in its own session, where it cannot reach the user's terminal, and stops it with all it started
// when it waits for a key or Bushi is interrupted.
func runAlone(cmd *exec.Cmd, tty *os.File) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(interrupted)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stop := func(why string) error {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		return fmt.Errorf("%w: %s", errStopped, why)
	}
	tick := time.NewTicker(keyWait / 10)
	defer tick.Stop()
	var since time.Time
	for {
		select {
		case err := <-done:
			return err
		case <-interrupted:
			return stop("interrupted")
		case now := <-tick.C:
			if !wantsKeys(tty) {
				since = time.Time{}
			} else if since.IsZero() {
				since = now
			} else if now.Sub(since) >= keyWait {
				return stop("the command waits for a key, as a pager or a full-screen program does; run it without one")
			}
		}
	}
}
