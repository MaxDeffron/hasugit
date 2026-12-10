package realgit

import (
	"os"
	"testing"
)

func TestResolveFindsNonGoRealGit(t *testing.T) {
	p, err := Resolve()
	if err != nil {
		t.Fatalf("Resolve() failed: %v", err)
	}
	if IsGoBinary(p) {
		t.Fatalf("Resolve() returned a Go binary (%s); should skip shims", p)
	}
	selfExe, err := os.Executable()
	if err == nil && !IsGoBinary(selfExe) {
		t.Fatalf("expected current Go test binary (%s) to be detected by IsGoBinary", selfExe)
	}
}
