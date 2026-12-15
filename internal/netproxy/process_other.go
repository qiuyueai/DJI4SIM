//go:build !windows

package netproxy

import "os/exec"

func configureProcess(_ *exec.Cmd) {}
