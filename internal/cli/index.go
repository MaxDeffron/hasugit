package cli

import (
	"fmt"
	"os"
	"path/filepath"
)

// indexLock reserves Git's index.lock and doubles as a private index via
// GIT_INDEX_FILE. Git writes the candidate through index.lock.lock, so the
// live index stays readable and other writers see the lock throughout.
type indexLock struct {
	index string
	path  string
	keep  bool
}

func reserveGitIndex(gitDir string) (*indexLock, error) {
	index := filepath.Join(gitDir, "index")
	lock := &indexLock{index: index, path: index + ".lock"}
	file, err := os.OpenFile(lock.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		lock.discard()
		return nil, err
	}
	return lock, nil
}

func (lock *indexLock) prepare(git, root string) error {
	err := copyFileAtomic(lock.index, lock.path)
	if !os.IsNotExist(err) {
		return err
	}
	// A new repository can have no index yet.
	return runGitEnv(git, root, []string{"GIT_INDEX_FILE=" + lock.path},
		"--git-dir="+filepath.Dir(lock.index), "--work-tree="+root, "read-tree", "--empty").Err()
}

func (lock *indexLock) install() error {
	// Once HEAD has moved, a failed rename must leave the candidate for
	// recovery. On success a new writer may immediately take index.lock.
	lock.keep = true
	if err := os.Rename(lock.path, lock.index); err != nil {
		return fmt.Errorf("index installation failed. Candidate retained at %s: %w", lock.path, err)
	}
	return nil
}

func (lock *indexLock) discard() {
	if !lock.keep {
		_ = os.Remove(lock.path)
	}
}
