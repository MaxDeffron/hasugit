// Command hgit is a multi-call binary:
//
//   - invoked as `git` / `git.exe` it acts as the transparent per-directory shim;
//   - invoked under any other name (`hgit`, `hasugit`) it is the management CLI.
package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/MaxDeffron/hasugit/internal/cli"
	"github.com/MaxDeffron/hasugit/internal/shim"
)

func main() {
	base := strings.ToLower(filepath.Base(os.Args[0]))
	base = strings.TrimSuffix(base, ".exe")
	if base == "git" {
		os.Exit(shim.Run(os.Args[1:]))
	}
	os.Exit(cli.Run(os.Args[1:]))
}
