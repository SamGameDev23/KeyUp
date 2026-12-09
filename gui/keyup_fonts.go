// gui/keyup_fonts.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package gui

import (
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"github.com/AllenDang/cimgui-go/imgui"
)

// KeyUpUIFont is Windows' Segoe UI, which CRC uses, for KeyUp's CRC-like
// windows. GetFont returns nil for it where it isn't installed; use
// Roboto then.
const KeyUpUIFont = "KeyUp UI"

// keyUpSegoeUI holds the font file for as long as imgui uses it.
var keyUpSegoeUI []byte

// keyUpAddUIFont adds Segoe UI, if Windows has it, with the FontAwesome
// icons merged in; glyphs are placed on whole pixels and drawn a little
// more solid than imgui does by default.
func keyUpAddUIFont(imio *imgui.IO, addIcons func(config *imgui.FontConfig)) {
	if runtime.GOOS != "windows" {
		return
	}
	windir := os.Getenv("WINDIR")
	if windir == "" {
		windir = `C:\Windows`
	}
	ttf, err := os.ReadFile(filepath.Join(windir, "Fonts", "segoeui.ttf"))
	if err != nil || len(ttf) == 0 {
		return
	}
	keyUpSegoeUI = ttf
	ttfPinner.Pin(&keyUpSegoeUI[0])

	config := imgui.NewFontConfig()
	config.SetFontDataOwnedByAtlas(false)
	config.SetPixelSnapH(true)
	// Darker, more solid glyphs: small light text on black reads better.
	config.SetRasterizerMultiply(1.3)
	ifont := imio.Fonts().AddFontFromMemoryTTFV(uintptr(unsafe.Pointer(&keyUpSegoeUI[0])), int32(len(keyUpSegoeUI)),
		referenceFontSize, config, nil)

	icons := imgui.NewFontConfig()
	icons.SetMergeMode(true)
	addIcons(icons)

	imguiFonts[KeyUpUIFont] = *ifont
}
