//go:build !windows

package main

import (
	"os/exec"
	"path/filepath"
	"sync"
)

// startCanaryProcess вне Windows: без объекта задания, stop закрывает процесс.
func startCanaryProcess(exe string, env []string) (func(), <-chan struct{}, error) {
	cmd := exec.Command(exe, "run")
	cmd.Env = env
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	var once sync.Once
	return func() { once.Do(func() { cmd.Process.Kill(); <-done }) }, done, nil
}
