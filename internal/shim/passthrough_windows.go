//go:build windows

package shim

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/MaxDeffron/hasugit/internal/realgit"
)

func execPassthrough(realGit string, args []string) int {
	cmd := exec.Command(realGit, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = realgit.ShimEnv(realGit)

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "hasugit: failed to run git: %v\n", err)
		return 1
	}
	return 0
}
