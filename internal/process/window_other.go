//go:build !windows

package process

import "os/exec"

func configureWindow(*exec.Cmd) {}
