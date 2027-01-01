// renderer/ogl21/keyup_copy.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package ogl21

import "github.com/go-gl/gl/v2.1/gl"

// KeyUpCopyFramebuffer implements renderer.KeyUpFramebufferCopier.
func (o *ogl) KeyUpCopyFramebuffer(id uint32, w, h int) uint32 {
	var last int32
	gl.GetIntegerv(gl.TEXTURE_BINDING_2D, &last)
	if id == 0 {
		gl.GenTextures(1, &id)
	}
	gl.BindTexture(gl.TEXTURE_2D, id)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST)
	gl.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST)
	gl.CopyTexImage2D(gl.TEXTURE_2D, 0, gl.RGB, 0, 0, int32(w), int32(h), 0)
	gl.BindTexture(gl.TEXTURE_2D, uint32(last))
	o.createdTexture(id, 4*w*h)
	return id
}
