// renderer/ogl21/keyup_copy.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package ogl21

import (
	"strings"

	"github.com/go-gl/gl/v2.1/gl"
)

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
	if o.createdTextures[id] != 4*w*h { // not at every frame
		o.createdTexture(id, 4*w*h)
	}
	return id
}

// offscreen is a framebuffer of any size. One with more than one sample per
// pixel, which there is if the window has that, can't be copied from: it
// goes to the plain one first.
type offscreen struct {
	w, h           int
	bound          int32 // what was bound before
	samples        int32
	draw, drawBuf  uint32
	plain, plainRB uint32
	failed         bool
}

// KeyUpBeginOffscreen implements renderer.KeyUpFramebufferCopier.
func (o *ogl) KeyUpBeginOffscreen(w, h int) bool {
	s := &o.offscreen
	if s.failed || w <= 0 || h <= 0 {
		return false
	}
	gl.GetIntegerv(gl.DRAW_FRAMEBUFFER_BINDING, &s.bound)
	if s.w != w || s.h != h {
		if s.draw == 0 {
			if ext := gl.GoStr(gl.GetString(gl.EXTENSIONS)); !strings.Contains(ext, "GL_ARB_framebuffer_object") {
				s.failed = true
				return false
			}
			var limit int32
			gl.GetIntegerv(gl.SAMPLES, &s.samples)
			gl.GetIntegerv(gl.MAX_SAMPLES, &limit)
			s.samples = min(s.samples, limit)
			gl.GenFramebuffers(1, &s.draw)
			gl.GenFramebuffers(1, &s.plain)
			gl.GenRenderbuffers(1, &s.drawBuf)
			gl.GenRenderbuffers(1, &s.plainRB)
		}
		s.w, s.h = w, h
		for _, b := range []struct {
			fb, rb  uint32
			samples int32
		}{{s.draw, s.drawBuf, s.samples}, {s.plain, s.plainRB, 0}} {
			gl.BindRenderbuffer(gl.RENDERBUFFER, b.rb)
			gl.RenderbufferStorageMultisample(gl.RENDERBUFFER, b.samples, gl.RGBA8, int32(w), int32(h))
			gl.BindFramebuffer(gl.FRAMEBUFFER, b.fb)
			gl.FramebufferRenderbuffer(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.RENDERBUFFER, b.rb)
			if gl.CheckFramebufferStatus(gl.FRAMEBUFFER) != gl.FRAMEBUFFER_COMPLETE {
				s.failed = true
			}
		}
		gl.BindRenderbuffer(gl.RENDERBUFFER, 0)
		if s.failed {
			o.lg.Warnf("no offscreen framebuffer of %d by %d", w, h)
			gl.BindFramebuffer(gl.FRAMEBUFFER, uint32(s.bound))
			return false
		}
	}
	gl.BindFramebuffer(gl.FRAMEBUFFER, s.draw)
	gl.Viewport(0, 0, int32(w), int32(h))
	return true
}

// KeyUpEndOffscreen implements renderer.KeyUpFramebufferCopier.
func (o *ogl) KeyUpEndOffscreen(id uint32) uint32 {
	s := &o.offscreen
	gl.Disable(gl.SCISSOR_TEST) // it would count for the copy as well
	gl.BindFramebuffer(gl.READ_FRAMEBUFFER, s.draw)
	gl.BindFramebuffer(gl.DRAW_FRAMEBUFFER, s.plain)
	gl.BlitFramebuffer(0, 0, int32(s.w), int32(s.h), 0, 0, int32(s.w), int32(s.h), gl.COLOR_BUFFER_BIT, gl.NEAREST)
	gl.BindFramebuffer(gl.FRAMEBUFFER, s.plain)
	id = o.KeyUpCopyFramebuffer(id, s.w, s.h)
	gl.BindFramebuffer(gl.FRAMEBUFFER, uint32(s.bound))
	return id
}
