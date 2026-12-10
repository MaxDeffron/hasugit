package realgit

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ShimEnv returns the environment for a child git process: the recursion
// guard (new + legacy names, so a v0.1 shim further down PATH also steps
// aside) and the resolved real git path.
func ShimEnv(realGit string, extra ...string) []string {
	env := os.Environ()
	env = append(env,
		"HASUGIT_IN_SHIM=1",
		"SHADOWGIT_IN_SHIM=1",
		EnvRealGit+"="+realGit,
		LegacyEnvRealGit+"="+realGit,
	)
	return append(env, extra...)
}

// Result is the outcome of a captured git invocation.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// Err returns a descriptive error when the command failed.
func (r Result) Err() error {
	if r.ExitCode == 0 {
		return nil
	}
	msg := strings.TrimSpace(r.Stderr)
	if msg == "" {
		msg = strings.TrimSpace(r.Stdout)
	}
	return fmt.Errorf("git exited %d: %s", r.ExitCode, msg)
}

// Run executes git in dir with captured stdout/stderr, no pager, no prompts.
func Run(realGit, dir string, args ...string) Result {
	cmd := exec.Command(realGit, args...)
	cmd.Dir = dir
	cmd.Env = ShimEnv(realGit, "GIT_PAGER=cat", "PAGER=cat", "GIT_TERMINAL_PROMPT=0")
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	res := Result{Stdout: so.String(), Stderr: se.String()}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
			if res.ExitCode < 0 {
				res.ExitCode = 1
			}
		} else {
			res.ExitCode = 127
			res.Stderr += err.Error()
		}
	}
	return res
}

// Output runs git and returns trimmed stdout, or an error on non-zero exit.
func Output(realGit, dir string, args ...string) (string, error) {
	r := Run(realGit, dir, args...)
	if err := r.Err(); err != nil {
		return "", err
	}
	return strings.TrimRight(r.Stdout, "\r\n"), nil
}
