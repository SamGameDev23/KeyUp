// cmd/vice/keyup_towercab.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the tower cab display, after CRC's: the airport from above on a
// satellite picture, with the aircraft that can be seen from the tower in
// the weather there is.

import (
	"fmt"
	gomath "math"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

// towerCabPrefs are the settings of a tower cab display, as in CRC's Tower
// Cab Display Settings.
type towerCabPrefs struct {
	Center       sim.FeetPt
	FtPx         float32
	Rotate       float32
	FontSize     int
	HideBlocks   bool
	Callsigns    int // 0 full, 1 the flight number, 2 none
	NoType       bool
	StatusSize   int
	HideStatus   bool
	FullMETAR    bool
	StatusBottom bool
	Brightness   int // of the picture, percent
	HideImage    bool
	LowRes       bool
	HideDiagram  bool
	Background   rgb8
	Block        rgb8
	Aircraft     rgb8
	Status       rgb8
	NoMouse      bool
	ZoomCenter   bool // zoom to the center, not to the cursor
	Dir, Length  int
}

func defaultTowerCabPrefs() towerCabPrefs {
	return towerCabPrefs{Center: sim.FeetPt{600, 1000}, FtPx: 17, FontSize: 2, StatusSize: 2, Brightness: 100,
		Background: rgb8{0, 0, 0}, Block: rgb8{0, 208, 0}, Aircraft: rgb8{250, 250, 250}, Status: rgb8{0, 255, 0}, Dir: 9, Length: 2}
}

type towerCabView struct {
	prefs    towerCabPrefs
	view     cabViewport
	hidden   map[av.ADSBCallsign]bool
	offsets  map[av.ADSBCallsign]imgui.Vec2 // of a data block the controller moved, from its aircraft
	dirs     map[av.ADSBCallsign]int
	drag     av.ADSBCallsign
	dragFrom imgui.Vec2
	pressed  av.ADSBCallsign
	panning  bool
	typed    string
	settings bool
	seenWX   string // the METAR that was acknowledged
}

func makeTowerCabView(p towerCabPrefs) *towerCabView {
	if p.FtPx == 0 {
		p = defaultTowerCabPrefs()
	}
	return &towerCabView{prefs: p, hidden: make(map[av.ADSBCallsign]bool), offsets: make(map[av.ADSBCallsign]imgui.Vec2),
		dirs: make(map[av.ADSBCallsign]int)}
}

// visibility is how far one sees from the tower in feet: the visibility of
// the METAR, or more on a clear day, and the ceiling in feet MSL.
func (d *cabDisplays) visibility(c *client.ControlClient) (float32, float32) {
	reach, ceiling := float32(12), float32(99999)
	if m, ok := c.State.METAR[d.maps.sf.Airport]; ok {
		if v, err := m.Visibility(); err == nil && v < 10 {
			reach = max(v, 0.25)
		}
		if ft, ok := m.Ceiling(); ok {
			ceiling = float32(ft) + d.maps.sf.Elevation
		}
	}
	return reach * 5280, ceiling
}

type cabBlock struct {
	t      sim.CabTarget
	at     imgui.Vec2
	size   float32 // of the symbol
	p0, p1 imgui.Vec2
	lines  []string
}

func (t *towerCabView) draw(d *cabDisplays, c *client.ControlClient, p platform.Platform, dl *imgui.DrawList, p0, p1 imgui.Vec2, hovered, focused bool) {
	pr, v := &t.prefs, &t.view
	v.Center, v.FtPx, v.Rot = pr.Center, pr.FtPx, pr.Rotate
	v.begin(p0, p1)
	dl.PushClipRectV(p0, p1, true)
	defer dl.PopClipRect()
	mouse := imgui.MousePos()
	tower := d.maps.sf.TowerFeet()
	reach, ceiling := d.visibility(c)

	dl.AddRectFilledV(p0, p1, pr.Background.u32(1), 0, 0)
	if !pr.HideImage {
		b := uint8(255 * pr.Brightness / 100)
		if !cabShared.tiles.got {
			// Without the picture: a dark green, so that the pavement shows.
			dl.AddRectFilledV(p0, p1, rgb8{uint8(44 * pr.Brightness / 100), uint8(58 * pr.Brightness / 100), uint8(42 * pr.Brightness / 100)}.u32(1), 0, 0)
		}
		cabShared.tiles.draw(dl, v, d.maps.sf, reach+8000, rgb8{b, b, b}.u32(1), pr.LowRes)
	}
	if !pr.HideDiagram {
		for i := range d.maps.cabFill {
			d.maps.cabFill[i].draw(dl, v)
		}
		for i := range d.maps.cabLines {
			l := &d.maps.cabLines[i]
			if !v.sees(l.mid, l.r) {
				continue
			}
			w := max(l.width*util.Select(pr.FtPx < 4, float32(1.5), 1.15), 1)
			if l.width >= 2 {
				w = max(3, 4/pr.FtPx)
			}
			pts := make([]imgui.Vec2, len(l.pts))
			for j, q := range l.pts {
				pts[j] = v.screen(q)
			}
			dl.AddPolyline(&pts[0], int32(len(pts)), l.color.u32(1), 0, w)
		}
	}
	d.drawFog(dl, v, tower, reach)

	// The leader lines, the aircraft over them, and then the data blocks.
	ft := d.cabTextFont(pr.FontSize)
	var blocks []cabBlock
	col := pr.Block.u32(1)
	if d.targets.state != nil {
		for _, tg := range d.targets.state.Targets {
			tg = d.targets.smooth(tg, c.State.Paused)
			if tg.Airborne && (tg.Alt > min(ceiling, 6000) || feetDist(tg.P, tower) > reach) {
				continue
			}
			at := v.screen(tg.P)
			if at.X < p0.X-200 || at.X > p1.X+200 || at.Y < p0.Y-100 || at.Y > p1.Y+100 {
				continue
			}
			_, length := cabSymbolFor(tg)
			b := cabBlock{t: tg, at: at, size: max(length/pr.FtPx, util.Select(tg.Half < 25, float32(10), 14))}
			if !pr.HideBlocks && !t.hidden[tg.Callsign] {
				if b.lines = t.lines(tg); len(b.lines) > 0 {
					t.place(&b, ft)
					end := imgui.Vec2{X: min(max(at.X, b.p0.X), b.p1.X), Y: min(max(at.Y, b.p0.Y), b.p1.Y)}
					dl.AddLineV(at, end, col, 1)
				}
			}
			blocks = append(blocks, b)
		}
		for _, b := range blocks {
			tg, at, size := b.t, b.at, b.size
			sym, _ := cabSymbolFor(tg)
			hdg := v.heading(tg.Hdg)
			// Its shadow, farther off the higher it is.
			off := min(size*0.045+max(tg.Alt-d.maps.sf.Elevation, 0)/pr.FtPx*0.12, 60)
			sym.draw(dl, imgui.Vec2{X: at.X - off, Y: at.Y - off*0.8}, size, hdg, rgb8{0, 0, 0}.u32(0.3))
			sym.draw(dl, at, size, hdg, pr.Aircraft.u32(1))
			if keyUpLOSShows(tg.Callsign) {
				dl.AddCircleV(at, max(size*0.6, 9), asdexRed.u32(1), 32, 2)
			}
		}
	}
	for _, b := range blocks {
		if len(b.lines) == 0 {
			continue
		}
		dl.AddRectFilledV(b.p0, b.p1, rgb8{0, 0, 0}.u32(0.6), 0, 0)
		for i, s := range b.lines {
			ft.draw(dl, b.p0.X+2, b.p0.Y+3+float32(i)*ft.line, s, col)
		}
	}

	bar := t.drawStatus(d, c, dl, p0, p1)
	if hovered {
		t.mouse(d, p, mouse, blocks, bar, c)
	}
	if focused {
		t.keys(p)
	}
	if cabShared.tiles.got && !pr.HideImage {
		sm := d.asdexFont(1)
		sm.draw(dl, p1.X-sm.width(cabTileAttribution)-6, p1.Y-14, strings.ToUpper(cabTileAttribution), rgb8{230, 230, 230}.u32(0.55))
	}
}

// lines is the text of an aircraft's data block.
func (t *towerCabView) lines(tg sim.CabTarget) []string {
	var lines []string
	switch cs := string(tg.Callsign); t.prefs.Callsigns {
	case 0:
		lines = append(lines, cs)
	case 1:
		if len(cs) > 3 && cs[0] != 'N' {
			cs = cs[3:]
		} else if len(cs) > 3 {
			cs = cs[len(cs)-3:]
		}
		lines = append(lines, cs)
	}
	if !t.prefs.NoType {
		s := tg.Type
		if tg.Airborne {
			s += fmt.Sprintf(" %03d", int(tg.Alt/100+0.5))
		}
		lines = append(lines, s)
	}
	return lines
}

// place puts a data block where its leader direction and length say, or
// where the controller moved it.
func (t *towerCabView) place(b *cabBlock, ft cabFont) {
	w, h := float32(0), float32(len(b.lines))*ft.line+4
	for _, s := range b.lines {
		w = max(w, ft.width(s)+3)
	}
	if off, ok := t.offsets[b.t.Callsign]; ok {
		b.p0 = imgui.Vec2{X: b.at.X + off.X, Y: b.at.Y + off.Y}
	} else {
		dir := t.prefs.Dir
		if n := t.dirs[b.t.Callsign]; n != 0 {
			dir = n
		}
		dx, dy := keypadVector(dir)
		n := float32(t.prefs.Length) * 9
		x, y := b.at.X+dx*n, b.at.Y+dy*n
		switch {
		case dx > 0:
		case dx < 0:
			x -= w
		default:
			x -= w / 2
		}
		switch {
		case dy < 0:
			y -= h
		case dy > 0:
		default:
			y -= h / 2
		}
		b.p0 = imgui.Vec2{X: x, Y: y}
	}
	b.p0.X, b.p0.Y = float32(int(b.p0.X)), float32(int(b.p0.Y))
	b.p1 = imgui.Vec2{X: b.p0.X + w, Y: b.p0.Y + h}
}

// drawFog hides what is beyond the visibility.
func (d *cabDisplays) drawFog(dl *imgui.DrawList, v *cabViewport, tower sim.FeetPt, reach float32) {
	if feetDist(v.Center, tower)+v.corners < reach*0.84 {
		return
	}
	const n = 72
	uv := imgui.FontTexUvWhitePixel()
	fog := rgb8{160, 160, 160}
	far := reach + v.corners*2 + feetDist(v.Center, tower)
	// PrimVtx writes a vertex and an index for each corner.
	ring := func(r0, r1 float32, a0, a1 uint32) {
		for i := range n {
			pt := func(r float32, k int) imgui.Vec2 {
				sn, cs := gomath.Sincos(float64(k) * 2 * gomath.Pi / n)
				return v.screen(sim.FeetPt{tower[0] + r*float32(sn), tower[1] + r*float32(cs)})
			}
			q := [4]imgui.Vec2{pt(r0, i), pt(r0, i+1), pt(r1, i+1), pt(r1, i)}
			c := [4]uint32{a0, a0, a1, a1}
			dl.PrimReserve(6, 6)
			for _, k := range []int{0, 1, 2, 0, 2, 3} {
				dl.PrimVtx(q[k], uv, c[k])
			}
		}
	}
	ring(reach*0.84, reach, fog.u32(0), fog.u32(1))
	ring(reach, far, fog.u32(1), fog.u32(1))
}

// drawStatus draws the clock and the weather and returns where the weather
// is.
func (t *towerCabView) drawStatus(d *cabDisplays, c *client.ControlClient, dl *imgui.DrawList, p0, p1 imgui.Vec2) [2]imgui.Vec2 {
	pr := &t.prefs
	if pr.HideStatus {
		return [2]imgui.Vec2{}
	}
	ft := d.cabTextFont(pr.StatusSize)
	h := ft.line + 7
	y := p0.Y
	if pr.StatusBottom {
		y = p1.Y - h
	}
	dl.AddRectFilledV(imgui.Vec2{X: p0.X, Y: y}, imgui.Vec2{X: p1.X, Y: y + h}, rgb8{0, 0, 0}.u32(0.75), 0, 0)
	clock := d.simClock(c).Format("1504/05")
	ft.draw(dl, p0.X+6, y+5, clock, pr.Status.u32(1))
	x := p0.X + 6 + ft.width(clock) + ft.advance*3
	wx := d.wxLine(c, !pr.FullMETAR)

	// The weather in the color of its category; a new report blinks until
	// it is clicked.
	col := pr.Status
	m, ok := c.State.METAR[d.maps.sf.Airport]
	if ok {
		vis, err := m.Visibility()
		if err != nil {
			vis = 10
		}
		ceil, has := m.Ceiling()
		if !has {
			ceil = 99999
		}
		switch {
		case vis < 1 || ceil < 500:
			col = rgb8{255, 100, 255}
		case vis < 3 || ceil < 1000:
			col = rgb8{255, 60, 60}
		case vis <= 5 || ceil <= 3000:
			col = rgb8{90, 150, 255}
		}
		if t.seenWX == "" {
			t.seenWX = m.Raw
		}
		if t.seenWX != m.Raw && time.Now().UnixMilli()/500%2 == 0 {
			return [2]imgui.Vec2{{X: x, Y: y}, {X: x + ft.width(wx), Y: y + h}}
		}
	}
	ft.draw(dl, x, y+5, wx, col.u32(1))
	if t.typed != "" {
		ft.draw(dl, x+ft.width(wx)+ft.advance*4, y+5, t.typed+"_", pr.Status.u32(1))
	}
	return [2]imgui.Vec2{{X: x, Y: y}, {X: x + ft.width(wx), Y: y + h}}
}

func (t *towerCabView) mouse(d *cabDisplays, p platform.Platform, mouse imgui.Vec2, blocks []cabBlock, bar [2]imgui.Vec2, c *client.ControlClient) {
	pr, v := &t.prefs, &t.view
	io := imgui.CurrentIO()
	in := func(a, b imgui.Vec2) bool { return mouse.X >= a.X && mouse.X < b.X && mouse.Y >= a.Y && mouse.Y < b.Y }

	wheel := io.MouseWheel()
	if wheel == 0 {
		wheel = io.MouseWheelH()
	}
	if wheel != 0 && !pr.NoMouse {
		if io.KeyShift() {
			pr.Rotate = float32(gomath.Mod(float64(pr.Rotate+util.Select(wheel > 0, float32(1), -1))+360, 360))
		} else {
			at := &mouse
			if pr.ZoomCenter != io.KeyAlt() {
				at = nil
			}
			v.zoomAt(util.Select(wheel > 0, float32(0.88), 1/0.88), 0.35, 160, at)
			pr.Center, pr.FtPx = v.Center, v.FtPx
		}
	}
	if imgui.IsMouseClickedBool(platform.MouseButtonSecondary) {
		t.panning = true
	}
	if t.panning && !pr.NoMouse {
		if dm := io.MouseDelta(); dm.X != 0 || dm.Y != 0 {
			from, to := v.feet(imgui.Vec2{X: mouse.X - dm.X, Y: mouse.Y - dm.Y}), v.feet(mouse)
			pr.Center[0] += from[0] - to[0]
			pr.Center[1] += from[1] - to[1]
		}
	}
	if imgui.IsMouseReleased(platform.MouseButtonSecondary) {
		t.panning = false
	}

	if imgui.IsMouseClickedBool(platform.MouseButtonPrimary) {
		t.drag, t.pressed = "", ""
		if in(bar[0], bar[1]) {
			m := c.State.METAR[d.maps.sf.Airport]
			if t.seenWX != "" && t.seenWX != m.Raw {
				t.seenWX = m.Raw
			} else {
				pr.FullMETAR = !pr.FullMETAR
			}
			return
		}
		// An aircraft first, then the topmost data block.
		best := float32(16)
		for _, b := range blocks {
			if dist := float32(gomath.Hypot(float64(b.at.X-mouse.X), float64(b.at.Y-mouse.Y))); dist < max(best, b.t.Half/pr.FtPx) && dist < 60 {
				best, t.pressed = dist, b.t.Callsign
			}
		}
		if t.pressed != "" {
			if io.KeyCtrl() {
				scope.KeyUpRequestFlightPlanWindow(t.pressed)
			} else if t.typed == cabDeleteCommand {
				cabDelete(c, t.pressed)
				t.typed = ""
			} else if t.typed != "" && len(t.typed) == 1 {
				t.dirs[t.pressed] = int(t.typed[0] - '0')
				delete(t.offsets, t.pressed)
				t.typed = ""
			} else {
				t.hidden[t.pressed] = !t.hidden[t.pressed]
			}
			return
		}
		for _, b := range blocks {
			if len(b.lines) > 0 && in(b.p0, b.p1) {
				t.drag, t.dragFrom = b.t.Callsign, imgui.Vec2{X: mouse.X - b.p0.X, Y: mouse.Y - b.p0.Y}
			}
		}
	}
	if t.drag != "" {
		if !imgui.IsMouseDown(platform.MouseButtonPrimary) {
			t.drag = ""
			return
		}
		for _, b := range blocks {
			if b.t.Callsign == t.drag {
				t.offsets[t.drag] = imgui.Vec2{X: mouse.X - t.dragFrom.X - b.at.X, Y: mouse.Y - t.dragFrom.Y - b.at.Y}
			}
		}
	}
}

func (t *towerCabView) keys(p platform.Platform) {
	io := imgui.CurrentIO()
	if io.KeyCtrl() {
		if imgui.IsKeyPressedBoolV(imgui.KeyHome, false) {
			def := defaultTowerCabPrefs()
			t.prefs.Center, t.prefs.FtPx, t.prefs.Rotate = def.Center, def.FtPx, def.Rotate
		} else if imgui.IsKeyPressedBoolV(imgui.KeyD, false) {
			t.settings = !t.settings
		}
		return
	}
	switch {
	case imgui.IsKeyPressedBoolV(imgui.KeyEscape, false):
		t.typed = ""
	case cabDeletePressed():
		t.typed = cabDeleteCommand
	case imgui.IsKeyPressedBoolV(imgui.KeyBackspace, true) && t.typed == cabDeleteCommand:
		t.typed = ""
	case imgui.IsKeyPressedBoolV(imgui.KeyBackspace, true) && t.typed != "":
		t.typed = t.typed[:len(t.typed)-1]
	case (imgui.IsKeyPressedBoolV(imgui.KeyEnter, false) || imgui.IsKeyPressedBoolV(imgui.KeyKeypadEnter, false)) && t.typed != "":
		if n := t.typed; len(n) == 1 && n[0] >= '1' {
			t.prefs.Dir = int(n[0] - '0')
			clear(t.dirs)
			clear(t.offsets)
		} else if len(n) == 2 && n[0] == '/' && n[1] <= '5' {
			t.prefs.Length = int(n[1] - '0')
			clear(t.offsets)
		} else if strings.EqualFold(n, "VT") {
			t.prefs.NoType = !t.prefs.NoType
		}
		t.typed = ""
	default:
		if ks := p.GetKeyboard(); ks != nil {
			for _, ch := range strings.ToUpper(ks.Input) {
				if (ch >= '0' && ch <= '9' || ch == '/' || ch >= 'A' && ch <= 'Z') && len(t.typed) < 12 {
					t.typed += string(ch)
				}
			}
		}
	}
}

// drawSettings is the settings window, with CRC's settings in CRC's order.
func (t *towerCabView) drawSettings(id string) {
	if !t.settings {
		return
	}
	pr := &t.prefs
	imgui.SetNextWindowPosV(imgui.Vec2{X: t.view.max.X - 320, Y: t.view.min.Y + 40}, imgui.CondAppearing, imgui.Vec2{})
	imgui.SetNextWindowSizeV(imgui.Vec2{X: 290, Y: 0}, imgui.CondAlways)
	gui.PushFont(keyUpFont(15))
	defer gui.PopFont()
	imgui.BeginV("Tower Cab Display Settings##"+id, &t.settings, imgui.WindowFlagsNoResize|imgui.WindowFlagsNoCollapse|imgui.WindowFlagsNoSavedSettings)
	size := func(label string, v *int) {
		imgui.AlignTextToFramePadding()
		imgui.Text(label)
		imgui.SameLineV(222, 0)
		imgui.SetNextItemWidth(52)
		if imgui.BeginCombo("##"+label, fmt.Sprint(*v)) {
			for i := 1; i <= 5; i++ {
				if imgui.SelectableBoolV(fmt.Sprint(i), i == *v, 0, imgui.Vec2{}) {
					*v = i
				}
			}
			imgui.EndCombo()
		}
	}
	not := func(label string, v *bool) {
		b := !*v
		if imgui.Checkbox(label, &b) {
			*v = !b
		}
	}
	color := func(label string, v *rgb8) {
		imgui.AlignTextToFramePadding()
		imgui.Text(label)
		imgui.SameLineV(246, 0)
		f := [3]float32{float32(v[0]) / 255, float32(v[1]) / 255, float32(v[2]) / 255}
		if imgui.ColorEdit3V("##"+label, &f, imgui.ColorEditFlagsNoInputs) {
			for i := range 3 {
				v[i] = uint8(f[i]*255 + 0.5)
			}
		}
	}
	size("Data block font size:", &pr.FontSize)
	not("Show data blocks", &pr.HideBlocks)
	imgui.Text("Data block callsigns:")
	imgui.SetNextItemWidth(-1)
	names := []string{"Full", "Partial", "None"}
	if imgui.BeginCombo("##callsigns", names[min(max(pr.Callsigns, 0), 2)]) {
		for i, n := range names {
			if imgui.SelectableBoolV(n, i == pr.Callsigns, 0, imgui.Vec2{}) {
				pr.Callsigns = i
			}
		}
		imgui.EndCombo()
	}
	not("Show aircraft type and altitude in data block", &pr.NoType)
	size("Status text font size:", &pr.StatusSize)
	not("Show status text", &pr.HideStatus)
	imgui.Checkbox("Show full METAR", &pr.FullMETAR)
	not("Status text at top", &pr.StatusBottom)
	imgui.Text("Background image brightness:")
	b := int32(pr.Brightness)
	imgui.SetNextItemWidth(-1)
	if imgui.SliderIntV("##brightness", &b, 10, 100, "%d%%", 0) {
		pr.Brightness = int(b)
	}
	not("Show background image", &pr.HideImage)
	imgui.Indent()
	not("Use high-resolution image", &pr.LowRes)
	imgui.Unindent()
	not("Show airport diagram", &pr.HideDiagram)
	color("Background color:", &pr.Background)
	color("Data block color:", &pr.Block)
	color("Aircraft color:", &pr.Aircraft)
	color("Status text color:", &pr.Status)
	imgui.Checkbox("Disable mouse pan/zoom", &pr.NoMouse)
	not("Zoom to/from cursor location by default", &pr.ZoomCenter)
	imgui.End()
}
