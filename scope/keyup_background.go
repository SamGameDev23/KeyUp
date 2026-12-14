// scope/keyup_background.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package scope

import (
	"runtime"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

// KeyUpDrawBackground draws a scope as the KeyUp home screen's background
// (cmd/vice/keyup_background.go): as DrawScope, over the whole window, but
// it gets no keyboard or mouse input at all.
func KeyUpDrawBackground(sc Scope, p platform.Platform, r renderer.Renderer, controlClient *client.ControlClient,
	events []sim.Event, lg *log.Logger) renderer.Stats {
	fbSize := p.FramebufferSize()
	displaySize := p.DisplaySize()
	extent := math.Extent2D{P0: [2]float32{0, 0}, P1: [2]float32{displaySize[0], displaySize[1]}}

	commandBuffer := renderer.GetCommandBuffer(lg)
	defer renderer.ReturnCommandBuffer(commandBuffer)
	commandBuffer.ClearRGB(renderer.RGB{})

	ctx := Context{
		DrawExtent:          extent,
		ParentDrawExtent:    extent,
		Platform:            p,
		DrawPixelScale:      util.Select(runtime.GOOS == "windows", p.DPIScale(), float32(1)),
		PixelsPerInch:       util.Select(runtime.GOOS == "windows", 96*p.DPIScale(), float32(72)),
		DPIScale:            p.DPIScale(),
		Renderer:            r,
		InterpolatedSimTime: controlClient.InterpolatedSimTime(),
		Events:              events,
		Lg:                  lg,
		Client:              controlClient,
		UserTCW:             controlClient.State.UserTCW,
		NmPerLongitude:      controlClient.State.NmPerLongitude,
		MagneticVariation:   controlClient.State.MagneticVariation,
		FacilityAdaptation:  &controlClient.State.FacilityAdaptation,
		displaySize:         displaySize,
	}

	commandBuffer.SetDrawBounds(extent, fbSize[1]/displaySize[1])
	sc.Draw(&ctx, commandBuffer)
	commandBuffer.ResetState()

	if fbSize[0] > 0 && fbSize[1] > 0 {
		return r.RenderCommandBuffer(commandBuffer)
	}
	return renderer.Stats{}
}
