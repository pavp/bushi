package capture

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/creack/pty"
)

// terminalRows is the height commands see; the width is a card's.
const terminalRows = 50

// colorEnv asks commands to keep their colors where no terminal can be opened; a value the user already set wins.
var colorEnv = []string{"CLICOLOR_FORCE=1", "FORCE_COLOR=1"}

// Run runs argv in a terminal as wide as a card, so it prints the colors and layout a user sees, and returns its
// output and exit code; err is set only when the command could not start. It has no input and no pager, so it never
// waits for a key.
func Run(argv []string) ([]byte, int, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	// Agents run their shells with NO_COLOR, which would hide the colors a user sees.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "NO_COLOR=") })
	cmd.Env = append(cmd.Env, "PAGER=cat", "GIT_PAGER=cat")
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
	if err := pty.Setsize(tty, &pty.Winsize{Rows: terminalRows, Cols: soloColumns}); err != nil {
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
	err = cmd.Run()
	tty.Close()
	<-read
	// A terminal ends each line with "\r\n"; saved output keeps the plain line ends the command wrote.
	return bytes.ReplaceAll(out.Bytes(), []byte("\r\n"), []byte("\n")), err
}
