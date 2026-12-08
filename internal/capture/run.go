package capture

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
)

// colorEnv asks commands that check it to keep their colors with no terminal attached; a value the user
// already set wins.
var colorEnv = []string{"CLICOLOR_FORCE=1", "FORCE_COLOR=1"}

// Run runs argv with stdout and stderr interleaved as a terminal shows them, and returns that output and the
// exit code; err is set only when the command could not start.
func Run(argv []string) ([]byte, int, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.Env = os.Environ()
	for _, kv := range colorEnv {
		if _, set := os.LookupEnv(kv[:len(kv)-2]); !set {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.Bytes(), exit.ExitCode(), nil
	}
	if err != nil {
		return nil, 0, err
	}
	return out.Bytes(), 0, nil
}
