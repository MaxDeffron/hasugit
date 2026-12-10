//go:build !windows

package shim

import (
	"fmt"
	"os"
	"syscall"

	"github.com/MaxDeffron/hasugit/internal/realgit"
)

// execPassthrough replaces the current process image with real git via execve,
// giving zero wrapper overhead and native TTY / signal / exit-code semantics.
func execPassthrough(realGit string, args []string) int {
	argv := append([]string{realGit}, args...)
	env := realgit.ShimEnv(realGit)
	if err := syscall.Exec(realGit, argv, env); err != nil {
		fmt.Fprintf(os.Stderr, "hasugit: failed to exec %s: %v\n", realGit, err)
		return 127
	}
	return 0
}
