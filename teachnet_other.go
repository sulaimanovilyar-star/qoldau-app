//go:build !windows

package main

import (
	"os"
	"os/exec"
)

func tunnelHide(cmd *exec.Cmd)   {}
func tunnelAttach(p *os.Process) {}
