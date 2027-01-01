// cmd/vice/keyup_update_other.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

//go:build !windows

package main

import "errors"

// There is an installer for Windows only.
const keyUpCanInstall = false

func keyUpRunInstaller(path, dir string) error {
	return errors.New("there is no installer for this system")
}
