// renderer/keyup_copy.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package renderer

// KeyUpFramebufferCopier is a renderer that can copy what was drawn in the
// lower left corner of the framebuffer to a texture (KeyUp: a scope in a
// tab, scope.KeyUpDrawPane).
type KeyUpFramebufferCopier interface {
	// KeyUpCopyFramebuffer copies w by h pixels to the texture, making one
	// if id is 0, and returns its id. The first row of the texture is the
	// bottom one.
	KeyUpCopyFramebuffer(id uint32, w, h int) uint32

	// KeyUpBeginOffscreen has what follows drawn in a framebuffer of w by h
	// pixels of its own, for what does not fit in the main window's, until
	// KeyUpEndOffscreen. It returns false where that is not possible.
	KeyUpBeginOffscreen(w, h int) bool

	// KeyUpEndOffscreen is KeyUpCopyFramebuffer for what was drawn since
	// KeyUpBeginOffscreen.
	KeyUpEndOffscreen(id uint32) uint32
}
