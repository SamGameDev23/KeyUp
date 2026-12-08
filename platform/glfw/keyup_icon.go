// platform/glfw/keyup_icon.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package glfw

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"

	glfw3 "github.com/go-gl/glfw/v3.4/glfw"
)

var (
	//go:embed keyup-icon-16.png
	keyUpIcon16 []byte
	//go:embed keyup-icon-32.png
	keyUpIcon32 []byte
	//go:embed keyup-icon-48.png
	keyUpIcon48 []byte
	//go:embed keyup-icon-256.png
	keyUpIcon256 []byte
)

// keyUpSetWindowIcon gives the main window the KeyUp icon, which the title
// bar and the taskbar show. GLFW otherwise uses a generic one.
func keyUpSetWindowIcon(w *glfw3.Window) {
	var icons []image.Image
	for _, b := range [][]byte{keyUpIcon16, keyUpIcon32, keyUpIcon48, keyUpIcon256} {
		if img, err := png.Decode(bytes.NewReader(b)); err == nil {
			icons = append(icons, img)
		}
	}
	if len(icons) > 0 {
		w.SetIcon(icons)
	}
}
