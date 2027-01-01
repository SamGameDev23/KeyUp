// cmd/vice/keyup_update_windows.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

import (
	"os/exec"
	"syscall"
)

const keyUpCanInstall = true

// keyUpRunInstaller starts the update installer (windows/keyup.nsi), which
// waits for KeyUp to close, updates the folder and starts KeyUp again. The
// folder is the last argument and has no quotes, as NSIS wants it.
func keyUpRunInstaller(path, dir string) error {
	cmd := exec.Command(path)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + path + `" /AUTO /D=` + dir}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
