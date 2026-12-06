//go:build !windows

package render

import "os/exec"

func hideConsole(_ *exec.Cmd) {}
