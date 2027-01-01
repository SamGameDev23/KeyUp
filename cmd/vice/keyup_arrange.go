// cmd/vice/keyup_arrange.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: Arrange screens (Sam, 1-1). The monitors as they stand on the desk,
// small, with the boxes and what is in them: a preset to start from, a click
// on a box to choose its display, and boxes, edges and corners to drag. What
// changes here changes at once on the monitors themselves. It comes up by
// itself the first time at a place, for each kind of scenario, and is on the
// pause screen after that.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AllenDang/cimgui-go/imgui"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/util"
)

type arrangeDrag int

const (
	dragNone arrangeDrag = iota
	dragBox
	dragEdge
	dragCorner
	dragFloat
	dragFloatSize
)

// arrangeCard is a monitor as it is drawn.
type arrangeCard struct {
	s        *cabScreen
	n        int // its number, from 1
	name     string
	whole    bool
	p0, p1   imgui.Vec2 // the monitor
	pos      imgui.Vec2 // the part with the boxes
	size     imgui.Vec2
	abs, asz imgui.Vec2 // that on the screen itself
}

func (k *arrangeCard) contains(p imgui.Vec2) bool {
	return p.X >= k.pos.X && p.X < k.pos.X+k.size.X && p.Y >= k.pos.Y && p.Y < k.pos.Y+k.size.Y
}

func (k *arrangeCard) part(p imgui.Vec2) (x, y float32) {
	return (p.X - k.pos.X) / k.size.X, (p.Y - k.pos.Y) / k.size.Y
}

type arrangeState struct {
	shown, first bool
	wantPause    bool // at the start: hold the traffic
	paused       bool // which was done
	resume       bool
	d            *cabDisplays
	before       []ScreenConfig // to go back to
	screen       *cabScreen     // the one the presets are for

	kind   arrangeDrag
	card   *cabScreen
	box    *cabBox
	edge   layoutEdge
	float  string
	from   imgui.Vec2
	off    imgui.Vec2
	moved  bool
	choose *cabBox // the one the menu is open for
	added  *cabBox // one that was added for it
	empty  bool    // pressed where there is no box
	asTab  bool
	name   string // of a layout being saved
	note   string
}

var keyUpArrange arrangeState

// open brings the screen up.
func (a *arrangeState) open(d *cabDisplays, first bool) {
	if d == nil {
		return
	}
	d.save()
	*a = arrangeState{shown: true, first: first, wantPause: first, d: d, before: d.screenConfigs()}
	a.screen = d.screens[0]
	keyUpMulti.menu = false
}

// done keeps the screens as they are, and goes on.
func (a *arrangeState) done() {
	if a.d != nil {
		a.d.saved.Arranged = true
		a.d.save()
	}
	a.shown, a.kind, a.resume = false, dragNone, a.paused
	a.d = nil
}

func (a *arrangeState) cancel() {
	a.d.load(a.before)
	a.shown, a.kind, a.d = false, dragNone, nil
}

// swapBoxes swaps what is in two boxes.
func swapBoxes(x, y *cabBox) {
	x.tabs, y.tabs = y.tabs, x.tabs
	x.active, y.active = y.active, x.active
}

func (a *arrangeState) draw(mgr *client.ConnectionManager, c *client.ControlClient, config *Config, p platform.Platform) {
	if a.resume {
		if c == nil || !c.Connected() {
			a.resume = false
		} else if c.State.Paused {
			a.resume = false
			c.ToggleSimPause()
		}
	}
	if !a.shown {
		return
	}
	if c == nil || !c.Connected() || a.d != keyUpCab || a.d.client != c {
		a.shown, a.d = false, nil
		return
	}
	if a.wantPause {
		a.wantPause = false
		if !c.State.Paused && !keyUpShared(mgr) && !keyUpGuest(mgr) {
			c.ToggleSimPause()
			a.paused = true
		}
	}
	d := a.d
	if !slices.Contains(d.screens, a.screen) {
		a.screen = d.screens[0]
	}

	vp := imgui.MainViewport()
	pos, size := vp.Pos(), vp.Size()
	if size.X < 200 || size.Y < 200 {
		return
	}
	keyUpPanel("##keyuparrange", pos, size, imgui.Vec4{X: 0.043, Y: 0.051, Z: 0.059, W: 1})
	defer keyUpEndPanel()
	if !imgui.IsPopupOpenStr("##arrangebox") && !imgui.IsPopupOpenStr("##arrangelayouts") { // those are in front of it
		imgui.InternalBringWindowToDisplayFront(imgui.InternalCurrentWindow())
	}
	d.each(func(_ *cabScreen, _ *cabBox, t *cabTab) bool {
		if t.cab != nil && t.cab.settings {
			if w := imgui.InternalFindWindowByName(fmt.Sprintf("Tower Cab Display Settings##%p", t)); w != nil && w.CData != nil {
				imgui.InternalBringWindowToDisplayFront(w)
			}
		}
		return true
	})
	scale := math32Clamp(min(size.X/1440, size.Y/900), 0.62, 1.7)
	u := &lobbyScreen{dl: imgui.WindowDrawList(), o: pos, s: scale, w: size.X / scale, h: size.Y / scale, mouse: imgui.MousePos(), frozen: hasActiveModalDialogs()}

	w := min(u.w-64, 1280)
	x := (u.w - w) / 2
	u.text(x, 50, 34, true, lobbyWhite, "Arrange screens", 0)
	sub := "For " + d.key() + ". KeyUp opens your screens like this every time."
	if a.first {
		sub += " You can change it later on the pause screen (Ctrl+P)."
	}
	u.text(x, 88, 17, false, lobbySoft, sub, 0)

	// The presets.
	cards := a.cards(u, p, x, 262, w, u.h-262-232)
	multi := len(cards) > 1
	heading := "Start from a preset"
	if multi {
		for _, k := range cards {
			if k.s == a.screen {
				heading += fmt.Sprintf(" for monitor %d", k.n)
			}
		}
	}
	u.text(x, 126, 13, false, lobbyGrey, strings.Join(strings.Split(strings.ToUpper(heading), ""), " "), 0)
	on := presetOf(a.screen.rects())
	if a.screen != d.screens[0] && !a.screen.whole {
		on = -1
	}
	px := x
	for i, pr := range screenPresets {
		pw := float32(190)
		hov, click := u.hit(px, 142, pw, 92)
		sel := i == on
		u.rect(px, 142, pw, 92, util2(sel, keyUpAlpha(lobbyBlue, 0.28), util2(hov, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.09}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.035})),
			util2(sel, keyUpLink, lobbyEdge), 8, util.Select(sel, float32(1.5), 1))
		for _, r := range pr.boxes {
			const bw, bh = 78, 44
			bx, by := px+(pw-bw)/2, float32(154)
			u.rect(bx+r[0]*bw+1, by+r[1]*bh+1, r.w()*bw-2, r.h()*bh-2, util2(sel, keyUpLink, imgui.Vec4{X: 0.47, Y: 0.52, Z: 0.56, W: 1}), imgui.Vec4{}, 1.5, 0)
		}
		u.text(px+pw/2, 217, 15, sel, util2(sel || hov, lobbyWhite, lobbySoft), pr.name, 0.5)
		if click {
			d.applyPresetChosen(a.screen, i)
			a.note = ""
		}
		px += pw + 12
	}

	a.preview(u, cards, p)

	// Under each monitor: what it is used for.
	for _, k := range cards {
		mid := (k.p0.X + k.p1.X) / 2
		mx, my := (mid-u.o.X)/u.s, (k.p1.Y-u.o.Y)/u.s
		u.text(mx, my+20, 15, true, lobbyWhite, k.name, 0.5)
		labels, sw := []string{"Whole monitor", "Loose windows"}, float32(124)
		if k.s == d.screens[0] {
			labels = []string{"Full screen", "In a window"}
		}
		if c := u.segments(mx-sw, my+36, sw, 32, 14, util.Select(k.whole, 0, 1), keyUpLink, labels...); c >= 0 && (c == 0) != k.whole {
			a.screen = k.s
			if k.s == d.screens[0] {
				p.EnableFullScreen(c == 0)
			} else {
				d.setWhole(k.s, c == 0)
			}
		}
	}

	// The small windows.
	by := u.h - 118
	u.text(x, by+17, 15, false, lobbySoft, "Small windows on top:", 0)
	bx := x + 160
	coach := !config.KeyUpHideCoach
	for _, sw := range []struct {
		mode string
		on   *bool
	}{{displayMessages, &ui.showMessages}, {displayCoach, &coach}, {displayControllers, &config.KeyUpShowControllers}, {floatStrips, &ui.showFlightStrips}} {
		if sw.mode == floatStrips && d.cabin {
			continue // the tower has none yet
		}
		_, _, docked := d.find(sw.mode)
		label := sw.mode
		if docked != nil {
			label += " (in a box)"
		}
		bw := u.width(15, label) + 34
		switch {
		case docked != nil:
			u.button(bx, by, bw, 34, 15, label, lobbyOff)
		case *sw.on:
			hov, click := u.hit(bx, by, bw, 34)
			u.rect(bx, by, bw, 34, keyUpAlpha(lobbyBlue, util.Select(hov, float32(0.45), 0.3)), keyUpLink, 6, 1)
			u.text(bx+bw/2, by+17, 15, true, lobbyWhite, label, 0.5)
			if click {
				*sw.on = false
			}
		case u.button(bx, by, bw, 34, 15, label, lobbyPlain):
			*sw.on = true
		}
		bx += bw + 8
	}
	config.KeyUpHideCoach = !coach
	if a.note != "" {
		u.text(x+w, by+17, 15, false, keyUpWarn, a.note, 1)
	}

	// The buttons.
	by = u.h - 66
	if u.button(x, by, 130, 44, 16, "Layouts...", lobbyPlain) {
		a.name = ""
		imgui.OpenPopupStr("##arrangelayouts")
	}
	if u.button(x+142, by, 130, 44, 16, "Start over", lobbyPlain) {
		d.each(func(_ *cabScreen, _ *cabBox, t *cabTab) bool { d.park(t); return true })
		d.standard()
		d.resolve(p)
		a.screen = d.screens[0]
	}
	label := "Done"
	if a.first {
		label = util.Select(a.paused, "Start", "Go")
	}
	finished := u.button(x+w-170, by, 170, 44, 18, label, lobbyMain)
	back := !a.first && u.button(x+w-170-142, by, 130, 44, 16, "Cancel", lobbyPlain)

	a.layoutsMenu(u, p)
	a.boxMenu(u)

	if finished {
		a.done()
	} else if back {
		a.cancel()
	}
}

// applyPresetChosen is for a click on a preset: another monitor becomes all
// KeyUp's with that.
func (d *cabDisplays) applyPresetChosen(s *cabScreen, preset int) {
	s.whole = true
	for _, t := range d.applyPreset(s, preset, true) {
		if isSmallDisplay(t.mode) {
			showSmall(d.config, t.mode) // it floats again
		}
	}
	if d.focus != nil {
		if _, _, t := d.find(d.focus.mode); t == nil {
			d.focusFirst()
		}
	}
}

// closeGap has the boxes that are left fill the place of one that went.
func (d *cabDisplays) closeGap(s *cabScreen, gap boxRect) {
	if s == d.screens[0] || s.whole {
		rects := s.rects()
		closeGap(rects, gap)
		s.setRects(rects)
	}
}

func showSmall(config *Config, mode string) {
	switch mode {
	case displayMessages:
		ui.showMessages = true
	case displayCoach:
		config.KeyUpHideCoach = false
	case displayControllers:
		config.KeyUpShowControllers = true
	}
}

// floatStrips are the flight strips, which only float.
const floatStrips = "Flight strips"

var smallTitles = map[string]string{floatStrips: "Flight Strips", displayMessages: "Messages", displayCoach: keyUpCoachWindowTitle, displayControllers: keyUpControllersTitle}

// cards works out where the monitors go, in an area in the design's units.
func (a *arrangeState) cards(u *lobbyScreen, p platform.Platform, x, y, w, h float32) []*arrangeCard {
	d := a.d
	vp := imgui.MainViewport()
	var out []*arrangeCard
	rect := func(s *cabScreen) platform.KeyUpMonitor {
		if s != d.screens[0] {
			return *s.now
		}
		if d.mainMon < len(d.monitors) {
			return d.monitors[d.mainMon]
		}
		return platform.KeyUpMonitor{Name: "Monitor", Size: [2]float32{vp.Size().X, vp.Size().Y}}
	}
	lo, hi := [2]float32{1e9, 1e9}, [2]float32{-1e9, -1e9}
	for _, s := range d.screens {
		if s != d.screens[0] && s.now == nil {
			continue
		}
		m := rect(s)
		for i := range 2 {
			lo[i], hi[i] = min(lo[i], m.Pos[i]), max(hi[i], m.Pos[i]+m.Size[i])
		}
	}
	k := min(w*u.s/max(hi[0]-lo[0], 1), h*u.s/max(hi[1]-lo[1], 1))
	o := imgui.Vec2{X: u.pt(x+w/2, 0).X - (hi[0]-lo[0])*k/2, Y: u.pt(0, y+h/2).Y - (hi[1]-lo[1])*k/2}
	many := slices.ContainsFunc(d.screens[1:], func(s *cabScreen) bool { return s.now != nil })
	gap := util.Select(many, 7*u.s, 0)
	for _, s := range d.screens {
		if s != d.screens[0] && s.now == nil {
			continue
		}
		m := rect(s)
		c := &arrangeCard{s: s, whole: s.whole, n: 1 + slices.IndexFunc(d.monitors, func(o platform.KeyUpMonitor) bool { return o == m })}
		c.n = max(c.n, 1)
		c.p0 = imgui.Vec2{X: float32(int(o.X + (m.Pos[0]-lo[0])*k + gap)), Y: float32(int(o.Y + (m.Pos[1]-lo[1])*k))}
		c.p1 = imgui.Vec2{X: float32(int(o.X + (m.Pos[0]+m.Size[0]-lo[0])*k - gap)), Y: float32(int(o.Y + (m.Pos[1]+m.Size[1]-lo[1])*k))}
		c.name = fmt.Sprintf("Monitor %d", c.n)
		if !many {
			c.name = "Your screen"
		}
		c.pos, c.size = c.p0, imgui.Vec2{X: c.p1.X - c.p0.X, Y: c.p1.Y - c.p0.Y}
		c.abs, c.asz = imgui.Vec2{X: m.Pos[0], Y: m.Pos[1]}, imgui.Vec2{X: m.Size[0], Y: m.Size[1]}
		if s == d.screens[0] {
			c.whole = p.IsFullScreen()
			c.abs, c.asz = vp.Pos(), vp.Size()
			if !c.whole { // KeyUp's window, with some of the desktop around it
				in, bar := c.size.X*0.05, 12*u.s
				c.pos = imgui.Vec2{X: float32(int(c.pos.X + in)), Y: float32(int(c.pos.Y + in*0.7 + bar))}
				c.size = imgui.Vec2{X: float32(int(c.size.X - 2*in)), Y: float32(int(c.size.Y - 1.4*in - bar))}
			}
		}
		out = append(out, c)
	}
	return out
}

var (
	arrangeDesktop = imgui.Vec4{X: 0.165, Y: 0.208, Z: 0.255, W: 1}
	arrangeFrame   = imgui.Vec4{X: 0.42, Y: 0.46, Z: 0.5, W: 1}
)

// boxOf is a box on a card, in pixels.
func (k *arrangeCard) boxOf(r boxRect) (p0, p1 imgui.Vec2) { return boxPixels(r, k.pos, k.size) }

// floats are the small windows that are not in a box, on a card.
func (k *arrangeCard) floats(a *arrangeState, config *Config) map[string][2]imgui.Vec2 {
	out := make(map[string][2]imgui.Vec2)
	for mode := range smallTitles {
		if _, _, t := a.d.find(mode); t != nil {
			continue
		}
		if mode == displayMessages && !ui.showMessages || mode == displayCoach && config.KeyUpHideCoach || mode == displayControllers && !config.KeyUpShowControllers ||
			mode == floatStrips && (!ui.showFlightStrips || a.d.cabin) {
			continue
		}
		win := imgui.InternalFindWindowByName(smallTitles[mode])
		if win == nil || win.CData == nil {
			continue
		}
		pos, size := win.Pos(), win.Size()
		cx, cy := pos.X+size.X/2-k.abs.X, pos.Y+size.Y/2-k.abs.Y
		if cx < 0 || cy < 0 || cx >= k.asz.X || cy >= k.asz.Y {
			continue
		}
		fx, fy := k.size.X/k.asz.X, k.size.Y/k.asz.Y
		p0 := imgui.Vec2{X: k.pos.X + (pos.X-k.abs.X)*fx, Y: k.pos.Y + (pos.Y-k.abs.Y)*fy}
		out[mode] = [2]imgui.Vec2{p0, {X: p0.X + size.X*fx, Y: p0.Y + size.Y*fy}}
	}
	return out
}

func inside(m, p0, p1 imgui.Vec2) bool { return m.X >= p0.X && m.X < p1.X && m.Y >= p0.Y && m.Y < p1.Y }

// preview draws the monitors, and has everything on them dragged.
func (a *arrangeState) preview(u *lobbyScreen, cards []*arrangeCard, p platform.Platform) {
	d, dl, mouse := a.d, u.dl, u.mouse
	config := d.config
	top, bot := cards[0].p0, cards[0].p1
	for _, k := range cards {
		top = imgui.Vec2{X: min(top.X, k.p0.X), Y: min(top.Y, k.p0.Y)}
		bot = imgui.Vec2{X: max(bot.X, k.p1.X), Y: max(bot.Y, k.p1.Y)}
	}
	imgui.SetCursorScreenPos(top)
	imgui.InvisibleButton("##arrangepreview", imgui.Vec2{X: bot.X - top.X, Y: bot.Y - top.Y})
	hover := imgui.IsItemHovered() && !u.frozen
	press := imgui.IsItemActivated() && !u.frozen
	down := imgui.IsMouseDown(imgui.MouseButtonLeft)

	var at *arrangeCard // under the mouse
	for _, k := range cards {
		if k.contains(mouse) {
			at = k
		}
	}
	// What is under the mouse: a small window, a corner, an edge or a box.
	kind, over, float := dragNone, (*cabBox)(nil), ""
	var edge layoutEdge
	grip := 15 * u.s
	if at != nil && hover && a.kind == dragNone {
		for mode, r := range util.SortedMap(at.floats(a, config)) {
			if inside(mouse, r[0], r[1]) {
				kind, float = dragFloat, mode
				if mouse.X > r[1].X-grip*0.7 && mouse.Y > r[1].Y-grip*0.7 {
					kind = dragFloatSize
				}
			}
		}
		mx, my := at.part(mouse)
		loose := at.s != d.screens[0] && !at.s.whole
		for i := len(at.s.boxes) - 1; i >= 0 && over == nil && kind == dragNone; i-- {
			b := at.s.boxes[i]
			if p0, p1 := at.boxOf(b.rect); inside(mouse, p0, p1) {
				over, kind = b, dragBox
				if mouse.X > p1.X-grip && mouse.Y > p1.Y-grip {
					kind = dragCorner
				}
			}
		}
		if kind == dragBox || kind == dragNone {
			rects := at.s.rects()
			if loose && over != nil {
				rects = []boxRect{over.rect}
			}
			if e, ok := edgeAt(rects, mx, my, 5*u.s/at.size.X, 5*u.s/at.size.Y, true); ok {
				kind, edge = dragEdge, e
				if loose && over != nil { // a window by itself
					i := slices.Index(at.s.boxes, over)
					fix := func(l []int) []int { return util.MapSlice(l, func(int) int { return i }) }
					edge.before, edge.after = fix(edge.before), fix(edge.after)
				}
			}
		}
	}

	// Where there is nothing, a click adds a display.
	var room boxRect
	hasRoom := false
	if kind == dragNone && a.kind == dragNone && at != nil && hover && !imgui.IsPopupOpenStr("##arrangebox") {
		mx, my := at.part(mouse)
		if at.s == d.screens[0] || at.s.whole {
			room, hasRoom = emptyRoom(at.s.rects(), mx, my, leastBox(at.asz))
		} else {
			x, y := math32Clamp(mx-0.25, 0, 0.5), math32Clamp(my-0.25, 0, 0.5)
			room, hasRoom = boxRect{x, y, x + 0.5, y + 0.5}, true
		}
		if hasRoom {
			imgui.SetMouseCursor(imgui.MouseCursorHand)
		}
	}
	if a.added != nil && !imgui.IsPopupOpenStr("##arrangebox") && a.choose == a.added {
		if s := d.screenOf(a.added); s != nil && len(a.added.tabs) == 0 { // nothing was chosen
			s.boxes = slices.DeleteFunc(s.boxes, func(b *cabBox) bool { return b == a.added })
		}
		a.added = nil
	}
	if a.empty && !down {
		a.empty = false
		if dx, dy := mouse.X-a.from.X, mouse.Y-a.from.Y; hasRoom && dx*dx+dy*dy <= 36 {
			b := d.newBox(room, nil)
			at.s.boxes = append(at.s.boxes, b)
			a.choose, a.added, a.asTab = b, b, false
			imgui.OpenPopupStr("##arrangebox")
		}
	}

	if press && at != nil {
		a.empty = kind == dragNone
		a.screen = at.s
		a.kind, a.card, a.box, a.edge, a.float, a.from, a.moved, a.note = kind, at.s, over, edge, float, mouse, false, ""
		switch kind {
		case dragBox:
			p0, _ := at.boxOf(over.rect)
			a.off = imgui.Vec2{X: mouse.X - p0.X, Y: mouse.Y - p0.Y}
		case dragEdge:
			a.edge.limit(at.s.rects(), leastBox(at.asz))
			if at.s != d.screens[0] && !at.s.whole {
				a.edge.lo, a.edge.hi = a.looseLimits(at)
			}
		case dragFloat, dragFloatSize:
			r := at.floats(a, config)[float]
			a.off = imgui.Vec2{X: mouse.X - r[0].X, Y: mouse.Y - r[0].Y}
			if kind == dragFloatSize {
				a.off = imgui.Vec2{X: mouse.X - r[1].X, Y: mouse.Y - r[1].Y}
			}
		}
	}
	if dx, dy := mouse.X-a.from.X, mouse.Y-a.from.Y; a.kind != dragNone && dx*dx+dy*dy > 36 {
		a.moved = true
	}

	var mine *arrangeCard // the one the drag began on
	for _, k := range cards {
		if k.s == a.card {
			mine = k
		}
	}
	var target *cabBox // to swap with
	var place boxRect  // or to go
	canPlace := false
	if a.kind != dragNone && mine != nil && a.moved {
		mx, my := mine.part(mouse)
		tol := [2]float32{7 * u.s / mine.size.X, 7 * u.s / mine.size.Y}
		switch a.kind {
		case dragEdge:
			rects := mine.s.rects()
			a.edge.move(rects, util.Select(a.edge.axis == 0, mx, my), tol[a.edge.axis])
			mine.s.setRects(rects)
		case dragCorner:
			i := slices.Index(mine.s.boxes, a.box)
			if i < 0 {
				break
			}
			for axis, to := range [2]float32{mx, my} {
				rects := mine.s.rects()
				e := layoutEdge{axis: axis, at: rects[i][axis+2], before: []int{i}}
				e.limit(rects, leastBox(mine.asz))
				if mine.s != d.screens[0] && !mine.s.whole {
					e.lo, e.hi = rects[i][axis]+leastBox(mine.asz)[axis], 1
				}
				e.move(rects, to, tol[axis])
				mine.s.setRects(rects)
			}
		case dragFloat, dragFloatSize:
			fx, fy := mine.size.X/mine.asz.X, mine.size.Y/mine.asz.Y
			r := imgui.Vec2{X: mine.abs.X + (mouse.X-a.off.X-mine.pos.X)/fx, Y: mine.abs.Y + (mouse.Y-a.off.Y-mine.pos.Y)/fy}
			if w := imgui.InternalFindWindowByName(smallTitles[a.float]); w != nil && w.CData != nil {
				if a.kind == dragFloat {
					sz := w.Size()
					r.X = math32Clamp(r.X, mine.abs.X, max(mine.abs.X+mine.asz.X-sz.X, mine.abs.X))
					r.Y = math32Clamp(r.Y, mine.abs.Y, max(mine.abs.Y+mine.asz.Y-sz.Y, mine.abs.Y))
					imgui.SetWindowPosStrV(smallTitles[a.float], r, imgui.CondAlways)
				} else {
					wp := w.Pos()
					imgui.SetWindowSizeStrV(smallTitles[a.float], imgui.Vec2{X: math32Clamp(r.X-wp.X, 200, mine.abs.X+mine.asz.X-wp.X),
						Y: math32Clamp(r.Y-wp.Y, 80, mine.abs.Y+mine.asz.Y-wp.Y)}, imgui.CondAlways)
				}
			}
		case dragBox:
			if at == nil {
				break
			}
			for i := len(at.s.boxes) - 1; i >= 0 && target == nil; i-- {
				b := at.s.boxes[i]
				if p0, p1 := at.boxOf(b.rect); b != a.box && inside(mouse, p0, p1) {
					target = b
				}
			}
			if target != nil {
				break
			}
			tx, ty := at.part(imgui.Vec2{X: mouse.X - a.off.X, Y: mouse.Y - a.off.Y})
			w, h := a.box.rect.w(), a.box.rect.h()
			if at.s != mine.s {
				cx, cy := at.part(mouse)
				if at.s.whole || at.s == d.screens[0] {
					if len(at.s.boxes) == 0 {
						place, canPlace = fullBox, true
						break
					}
				}
				w, h = min(w, 0.6), min(h, 0.6)
				tx, ty = cx-w/2, cy-h/2
			}
			place = boxRect{tx, ty, tx + w, ty + h}
			if at.s != d.screens[0] && !at.s.whole {
				tx, ty = math32Clamp(tx, 0, 1-w), math32Clamp(ty, 0, 1-h)
				place, canPlace = boxRect{tx, ty, tx + w, ty + h}, true
				break
			}
			var others []boxRect
			for _, b := range at.s.boxes {
				if b != a.box {
					others = append(others, b.rect)
				}
			}
			place, canPlace = placeBox(others, place, [2]float32{12 * u.s / at.size.X, 12 * u.s / at.size.Y}, leastBox(at.asz))
		}
	}

	// Let go.
	if a.kind != dragNone && !down {
		if a.kind == dragBox && !a.moved {
			a.choose, a.asTab = a.box, false
			imgui.OpenPopupStr("##arrangebox")
		} else if a.kind == dragBox && target != nil {
			swapBoxes(a.box, target)
			for _, s := range d.screens {
				for _, b := range s.boxes {
					b.place = true
				}
			}
		} else if a.kind == dragBox && canPlace && at != nil {
			mine.s.boxes = slices.DeleteFunc(mine.s.boxes, func(b *cabBox) bool { return b == a.box })
			if at.s != mine.s {
				d.closeGap(mine.s, a.box.rect)
			}
			a.box.rect, a.box.place = place, true
			at.s.boxes = append(at.s.boxes, a.box)
			a.screen = at.s
		}
		a.kind = dragNone
		target, canPlace = nil, false
	}

	// Draw it.
	for _, k := range cards {
		base := arrangeDesktop
		if k.whole {
			base = imgui.Vec4{W: 1}
		}
		dl.AddRectFilled(k.p0, k.p1, keyUpU32(base))
		if !k.whole && k.s == d.screens[0] { // KeyUp's window
			bar := 12 * u.s
			dl.AddRectFilled(imgui.Vec2{X: k.pos.X - 1, Y: k.pos.Y - bar}, imgui.Vec2{X: k.pos.X + k.size.X + 1, Y: k.pos.Y}, keyUpU32(imgui.Vec4{X: 0.3, Y: 0.34, Z: 0.38, W: 1}))
			dl.AddRectFilled(k.pos, imgui.Vec2{X: k.pos.X + k.size.X, Y: k.pos.Y + k.size.Y}, keyUpU32(imgui.Vec4{W: 1}))
		}
		if len(k.s.boxes) == 0 {
			mx, my := (k.p0.X+k.p1.X)/2, (k.p0.Y+k.p1.Y)/2
			first, second := "Your desktop", "Click here or drag a display to it, or choose a preset"
			if k.whole {
				first = "Nothing here"
			}
			lobbyText(dl, imgui.Vec2{X: mx, Y: my - 10*u.s}, 17*u.s, true, keyUpU32(lobbyWhite), first, 0.5)
			lobbyText(dl, imgui.Vec2{X: mx, Y: my + 13*u.s}, 14*u.s, false, keyUpU32(lobbySoft), second, 0.5)
		}
		for _, b := range k.s.boxes {
			a.drawBox(u, k, b, hover && over == b && a.kind == dragNone || a.choose == b && imgui.IsPopupOpenStr("##arrangebox"), target == b)
		}
		for mode, r := range util.SortedMap(k.floats(a, config)) {
			hot := float == mode || a.kind >= dragFloat && a.float == mode
			dl.AddRectFilled(r[0], r[1], keyUpU32(imgui.Vec4{X: 0.09, Y: 0.1, Z: 0.11, W: 0.94}))
			dl.AddRectV(r[0], r[1], keyUpU32(util2(hot, keyUpLink, imgui.Vec4{X: 0.5, Y: 0.54, Z: 0.57, W: 1})), 0, 0, 1)
			dl.PushClipRectV(r[0], r[1], true)
			lobbyText(dl, imgui.Vec2{X: (r[0].X + r[1].X) / 2, Y: (r[0].Y + r[1].Y) / 2}, 12*u.s, false, keyUpU32(lobbySoft), mode, 0.5)
			dl.PopClipRect()
		}
		if hasRoom && k == at && len(k.s.boxes) > 0 {
			p0, p1 := k.boxOf(room)
			dl.AddRectFilled(p0, p1, keyUpU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.06}))
			dl.AddRectV(p0, p1, keyUpU32(keyUpAlpha(keyUpLink, 0.8)), 0, 0, 1)
			lobbyText(dl, imgui.Vec2{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}, 15*u.s, true, keyUpU32(lobbyWhite), "+ Add a display", 0.5)
		}
		sel := len(cards) > 1 && k.s == a.screen
		dl.AddRectV(imgui.Vec2{X: k.p0.X - 2, Y: k.p0.Y - 2}, imgui.Vec2{X: k.p1.X + 2, Y: k.p1.Y + 2}, keyUpU32(util2(sel, keyUpLink, arrangeFrame)), 3, 0, util.Select(sel, float32(2.5), 2))
	}

	// On top: the edge, and what is being dragged.
	e, ek := edge, at
	if a.kind == dragEdge {
		e, ek = a.edge, mine
	}
	if (kind == dragEdge || a.kind == dragEdge) && ek != nil {
		drawEdge(dl, &e, ek.pos, ek.size, keyUpU32(keyUpLink))
		setEdgeCursor(e.axis)
	}
	if kind == dragCorner || kind == dragFloatSize || a.kind == dragCorner || a.kind == dragFloatSize {
		imgui.SetMouseCursor(imgui.MouseCursorResizeNWSE)
	} else if kind == dragBox || kind == dragFloat || a.kind == dragBox || a.kind == dragFloat {
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	}
	if a.kind == dragBox && a.moved && mine != nil {
		if target == nil && at != nil {
			p0, p1 := at.boxOf(place)
			col := util2(canPlace, keyUpLink, keyUpBad)
			dl.AddRectFilled(p0, p1, keyUpU32(keyUpAlpha(col, 0.22)))
			dl.AddRectV(p0, p1, keyUpU32(col), 0, 0, 2)
			if !canPlace {
				lobbyText(dl, imgui.Vec2{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}, 14*u.s, true, keyUpU32(lobbyWhite), "No room here", 0.5)
			}
		}
		label := a.label(a.box)
		tw := u.width(15, label)*u.s + 24*u.s
		p0 := imgui.Vec2{X: mouse.X + 14*u.s, Y: mouse.Y + util.Select(target != nil, float32(26), 10)*u.s}
		dl.AddRectFilledV(p0, imgui.Vec2{X: p0.X + tw, Y: p0.Y + 30*u.s}, keyUpU32(lobbyBlue), 5*u.s, 0)
		lobbyText(dl, imgui.Vec2{X: p0.X + tw/2, Y: p0.Y + 15*u.s}, 15*u.s, true, keyUpU32(lobbyWhite), label, 0.5)
	}
	my := (bot.Y-u.o.Y)/u.s + 90
	hint := "Click a box to choose what goes in it. Drag a box onto another to swap them. Drag an edge or a corner to change the size."
	u.text(u.w/2, min(my, u.h-140), 15, false, lobbyGrey, hint, 0.5)
}

func (a *arrangeState) looseLimits(k *arrangeCard) (lo, hi float32) {
	least := leastBox(k.asz)[a.edge.axis]
	for _, i := range a.edge.before {
		return k.s.boxes[i].rect[a.edge.axis] + least, 1
	}
	for _, i := range a.edge.after {
		return 0, k.s.boxes[i].rect[a.edge.axis+2] - least
	}
	return 0, 1
}

// label is what is in a box, in words.
func (a *arrangeState) label(b *cabBox) string {
	tabs := a.d.tabsOf(b)
	if len(tabs) == 0 {
		return "Empty"
	}
	return strings.Join(util.MapSlice(tabs, func(t *cabTab) string { return t.name() }), " + ")
}

// drawBox draws a box with a small picture of its display.
func (a *arrangeState) drawBox(u *lobbyScreen, k *arrangeCard, b *cabBox, hot, target bool) {
	d, dl := a.d, u.dl
	p0, p1 := k.boxOf(b.rect)
	mid := imgui.Vec2{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}
	dl.PushClipRectV(p0, p1, true)
	t := d.current(b)
	if t == nil {
		dl.AddRectFilled(p0, p1, keyUpU32(imgui.Vec4{X: 0.06, Y: 0.07, Z: 0.08, W: 1}))
	} else {
		a.picture(dl, t, p0, p1)
	}
	if hot {
		dl.AddRectFilled(p0, p1, keyUpU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.07}))
	}
	if target {
		dl.AddRectFilled(p0, p1, keyUpU32(keyUpAlpha(lobbyBlue, 0.45)))
	}
	label := a.label(b)
	if t == nil {
		label = "Choose a display"
	}
	if target {
		label = "Swap with " + label
	}
	px := 16 * u.s
	for px > 10 && u.width(px/u.s, label)*u.s+22*u.s > p1.X-p0.X {
		px--
	}
	tw := u.width(px/u.s, label)*u.s + 20*u.s
	dl.AddRectFilledV(imgui.Vec2{X: mid.X - tw/2, Y: mid.Y - 15*u.s}, imgui.Vec2{X: mid.X + tw/2, Y: mid.Y + 15*u.s},
		keyUpU32(util2(hot || target, lobbyBlue, imgui.Vec4{X: 0.03, Y: 0.04, Z: 0.05, W: 0.82})), 5*u.s, 0)
	lobbyText(dl, mid, px, true, keyUpU32(lobbyWhite), label, 0.5)
	// The grip at the corner.
	g := 12 * u.s
	c := util2(hot, lobbyWhite, imgui.Vec4{X: 0.62, Y: 0.66, Z: 0.69, W: 1})
	dl.AddTriangleFilled(imgui.Vec2{X: p1.X - 2, Y: p1.Y - 2 - g}, imgui.Vec2{X: p1.X - 2, Y: p1.Y - 2}, imgui.Vec2{X: p1.X - 2 - g, Y: p1.Y - 2}, keyUpU32(c))
	dl.PopClipRect()
	dl.AddRectV(p0, p1, keyUpU32(util2(hot || target, keyUpLink, imgui.Vec4{X: 0.38, Y: 0.42, Z: 0.45, W: 1})), 0, 0, util.Select(hot || target, float32(2), 1))
}

// picture draws what a display looks like, so that it can be told apart at a
// glance.
func (a *arrangeState) picture(dl *imgui.DrawList, t *cabTab, p0, p1 imgui.Vec2) {
	fill := func(c rgb8) { dl.AddRectFilled(p0, p1, c.u32(1)) }
	m := a.d.maps
	view := func() (*cabViewport, bool) {
		if m == nil || len(m.asdex) == 0 {
			return nil, false
		}
		lo, hi := m.asdex[0].p[0], m.asdex[0].p[0]
		for i := range m.asdex {
			for _, q := range m.asdex[i].p {
				lo = sim.FeetPt{min(lo[0], q[0]), min(lo[1], q[1])}
				hi = sim.FeetPt{max(hi[0], q[0]), max(hi[1], q[1])}
			}
		}
		v := &cabViewport{Center: sim.FeetPt{(lo[0] + hi[0]) / 2, (lo[1] + hi[1]) / 2}}
		v.FtPx = max((hi[0]-lo[0])/(p1.X-p0.X), (hi[1]-lo[1])/(p1.Y-p0.Y)) * 1.12
		v.begin(p0, p1)
		return v, true
	}
	switch t.mode {
	case displayASDEX:
		fill(rgb8{0, 84, 106})
		if v, ok := view(); ok {
			drawCabTriangles(dl, v, m.asdex, []uint32{asdexTaxiway: rgb8{44, 50, 54}.u32(1), asdexApron: rgb8{70, 74, 78}.u32(1),
				asdexStructure: rgb8{98, 102, 106}.u32(1), asdexRunway: rgb8{0, 0, 0}.u32(1)})
		}
	case displayCab:
		fill(rgb8{44, 56, 42})
		if v, ok := view(); ok {
			drawCabTriangles(dl, v, m.asdex, []uint32{asdexTaxiway: rgb8{92, 94, 92}.u32(1), asdexApron: rgb8{118, 118, 112}.u32(1),
				asdexStructure: rgb8{150, 146, 138}.u32(1), asdexRunway: rgb8{58, 60, 62}.u32(1)})
		}
	case displaySTARS:
		fill(rgb8{0, 0, 0})
		mid := imgui.Vec2{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}
		step := min(p1.X-p0.X, p1.Y-p0.Y) / 7
		for i := 1; i < 9; i++ {
			dl.AddCircleV(mid, float32(i)*step, rgb8{46, 52, 46}.u32(1), 72, 1)
		}
		green := rgb8{70, 200, 90}.u32(1)
		for _, q := range [][2]float32{{-1.7, -1.2}, {0.9, -2.1}, {2.3, 0.7}, {-0.6, 1.9}, {-3.2, 1.3}, {3.9, -1.5}} {
			x, y := mid.X+q[0]*step, mid.Y+q[1]*step
			dl.AddCircleFilled(imgui.Vec2{X: x, Y: y}, 2.2, green)
			dl.AddLine(imgui.Vec2{X: x + 3, Y: y - 3}, imgui.Vec2{X: x + 8, Y: y - 8}, green)
			dl.AddRectFilled(imgui.Vec2{X: x + 9, Y: y - 11}, imgui.Vec2{X: x + 27, Y: y - 9}, green)
			dl.AddRectFilled(imgui.Vec2{X: x + 9, Y: y - 7}, imgui.Vec2{X: x + 22, Y: y - 5}, green)
		}
	default:
		fill(rgb8{13, 15, 17})
		for i, w := range []float32{0.7, 0.5, 0.62, 0.4, 0.66, 0.55} {
			y := p0.Y + 14 + float32(i)*12
			dl.AddRectFilled(imgui.Vec2{X: p0.X + 12, Y: y}, imgui.Vec2{X: p0.X + 12 + (p1.X-p0.X-24)*w, Y: y + 3}, rgb8{58, 64, 70}.u32(1))
		}
	}
}

// boxMenu is what comes up at a click on a box.
func (a *arrangeState) boxMenu(u *lobbyScreen) {
	d, s := a.d, u.s
	imgui.PushStyleColorVec4(imgui.ColPopupBg, imgui.Vec4{X: 0.094, Y: 0.106, Z: 0.118, W: 1})
	imgui.PushStyleColorVec4(imgui.ColBorder, imgui.Vec4{X: 0.29, Y: 0.333, Z: 0.365, W: 1})
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 12 * s, Y: 12 * s})
	imgui.PushStyleVarFloat(imgui.StyleVarPopupRounding, 8)
	imgui.PushStyleVarVec2(imgui.StyleVarItemSpacing, imgui.Vec2{X: 6 * s, Y: 4 * s})
	defer func() { imgui.PopStyleVarV(3); imgui.PopStyleColorV(2) }()
	if !imgui.BeginPopup("##arrangebox") {
		return
	}
	defer imgui.EndPopup()
	b := a.choose
	scr := d.screenOf(b)
	if b == nil || scr == nil {
		imgui.CloseCurrentPopup()
		return
	}
	w := 290 * s
	gui.PushFont(keyUpFont(max(int(15*s+0.5), 11)))
	defer gui.PopFont()

	half := (w - 6*s) / 2
	if len(b.tabs) > 0 {
		if arrangeToggle("Show here", !a.asTab, half, 32*s) {
			a.asTab = false
		}
		imgui.SameLine()
		if arrangeToggle("Add as a tab", a.asTab, half, 32*s) {
			a.asTab = true
		}
	} else {
		imgui.TextColored(keyUpMuted, "What goes in this box?")
		a.asTab = false
	}
	imgui.Dummy(imgui.Vec2{X: w, Y: 2 * s})
	for _, mode := range d.displays() {
		_, ob, t := d.find(mode)
		note := ""
		switch {
		case t != nil && ob == b:
			note = util.Select(d.current(b) == t, "here", "in a tab")
		case t != nil && len(b.tabs) > 0 && !a.asTab:
			note = "swap"
		case t != nil:
			note = "move here"
		}
		if arrangeRow(d.modeName(mode), note, t != nil && ob == b, w, 34*s) {
			a.put(b, mode)
			imgui.CloseCurrentPopup()
		}
	}
	for _, mode := range []string{displayASDEX, displayCab} {
		if _, _, t := d.find(mode); t != nil {
			if arrangeRow("A second "+d.modeName(mode), "", false, w, 34*s) {
				a.putTab(b, d.newTab(mode))
				imgui.CloseCurrentPopup()
			}
		}
	}
	imgui.Separator()
	if t := d.current(b); t != nil && t.cab != nil {
		if arrangeRow("Tower Cab settings...", "", false, w, 30*s) {
			t.cab.settings = true
			imgui.CloseCurrentPopup()
		}
	}
	if len(b.tabs) > 0 && arrangeRow(util.Select(len(b.tabs) > 1, "Take the tab away", "Leave it empty"), "", false, w, 30*s) {
		if t := d.current(b); t != nil && b.active < len(b.tabs) {
			a.away(t)
			b.tabs = slices.Delete(b.tabs, b.active, b.active+1)
			b.active = 0
		}
		imgui.CloseCurrentPopup()
	}
	if scr == d.screens[0] || scr.whole {
		if arrangeRow("Split this box in two", "", false, w, 30*s) {
			rects := []boxRect{b.rect}
			n := d.newBox(splitLargest(rects, 1.6), nil)
			b.rect = rects[0]
			scr.boxes = append(scr.boxes, n)
			imgui.CloseCurrentPopup()
		}
	}
	if (len(scr.boxes) > 1 || scr != d.screens[0]) && arrangeRow("Take the box away", "", false, w, 30*s) {
		for _, t := range b.tabs {
			a.away(t)
		}
		scr.boxes = slices.DeleteFunc(scr.boxes, func(o *cabBox) bool { return o == b })
		d.closeGap(scr, b.rect)
		imgui.CloseCurrentPopup()
	}
	if d.focus != nil && d.screenOf(d.focusBox) == nil {
		d.focusFirst()
	}
}

// away takes a display off the screens; a small window floats again.
func (a *arrangeState) away(t *cabTab) {
	a.d.park(t)
	if isSmallDisplay(t.mode) {
		showSmall(a.d.config, t.mode)
	}
}

// put has a kind of display in a box; the one that was there goes to where
// that came from.
func (a *arrangeState) put(b *cabBox, mode string) {
	d := a.d
	_, ob, t := d.find(mode)
	switch {
	case t == nil:
		a.putTab(b, d.newTab(mode))
	case ob == b:
		b.active = slices.Index(b.tabs, t)
	default:
		i := slices.Index(ob.tabs, t)
		if a.asTab || len(b.tabs) == 0 {
			ob.tabs = slices.Delete(ob.tabs, i, i+1)
			ob.active = 0
			b.tabs = append(b.tabs, t)
			b.active = len(b.tabs) - 1
		} else {
			b.active = min(b.active, len(b.tabs)-1)
			ob.tabs[i], b.tabs[b.active] = b.tabs[b.active], t
			ob.active = i
		}
	}
	d.focusFirst()
}

func (a *arrangeState) putTab(b *cabBox, t *cabTab) {
	if t == nil {
		return
	}
	if a.asTab || len(b.tabs) == 0 {
		b.tabs = append(b.tabs, t)
		b.active = len(b.tabs) - 1
	} else {
		b.active = min(b.active, len(b.tabs)-1)
		old := b.tabs[b.active]
		b.tabs[b.active] = t
		a.away(old)
	}
	a.d.focusFirst()
}

func arrangeToggle(label string, on bool, w, h float32) bool {
	if on {
		imgui.PushStyleColorVec4(imgui.ColButton, lobbyBlue)
		imgui.PushStyleColorVec4(imgui.ColButtonHovered, lobbyBlue)
		imgui.PushStyleColorVec4(imgui.ColText, lobbyWhite)
	} else {
		imgui.PushStyleColorVec4(imgui.ColButton, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.05})
		imgui.PushStyleColorVec4(imgui.ColButtonHovered, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.12})
		imgui.PushStyleColorVec4(imgui.ColText, lobbySoft)
	}
	imgui.PushStyleVarFloat(imgui.StyleVarFrameRounding, 5)
	hit := imgui.ButtonV(label, imgui.Vec2{X: w, Y: h})
	imgui.PopStyleVar()
	imgui.PopStyleColorV(3)
	return hit
}

// arrangeRow is a line of a menu, with a note at the right.
func arrangeRow(label, note string, on bool, w, h float32) bool {
	p0 := imgui.CursorScreenPos()
	hit := imgui.InvisibleButton("##row"+label, imgui.Vec2{X: w, Y: h})
	dl := imgui.WindowDrawList()
	p1 := imgui.Vec2{X: p0.X + w, Y: p0.Y + h}
	if imgui.IsItemHovered() {
		dl.AddRectFilledV(p0, p1, keyUpU32(keyUpAlpha(lobbyBlue, 0.55)), 5, 0)
		imgui.SetMouseCursor(imgui.MouseCursorHand)
	} else if on {
		dl.AddRectFilledV(p0, p1, keyUpU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.07}), 5, 0)
	}
	th := imgui.CalcTextSize(label).Y
	dl.AddTextVec2(imgui.Vec2{X: p0.X + 10, Y: p0.Y + (h-th)/2}, keyUpU32(lobbyWhite), label)
	if note != "" {
		dl.AddTextVec2(imgui.Vec2{X: p1.X - 10 - imgui.CalcTextSize(note).X, Y: p0.Y + (h-th)/2}, keyUpU32(keyUpMuted), note)
	}
	return hit
}

// layoutsMenu opens and saves layouts by name. They go for every airport:
// which display is where, without what is set on it.
func (a *arrangeState) layoutsMenu(u *lobbyScreen, p platform.Platform) {
	d, s := a.d, u.s
	config := d.config
	imgui.PushStyleColorVec4(imgui.ColPopupBg, imgui.Vec4{X: 0.094, Y: 0.106, Z: 0.118, W: 1})
	imgui.PushStyleColorVec4(imgui.ColBorder, imgui.Vec4{X: 0.29, Y: 0.333, Z: 0.365, W: 1})
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 12 * s, Y: 12 * s})
	imgui.PushStyleVarFloat(imgui.StyleVarPopupRounding, 8)
	imgui.PushStyleVarVec2(imgui.StyleVarItemSpacing, imgui.Vec2{X: 6 * s, Y: 6 * s})
	defer func() { imgui.PopStyleVarV(3); imgui.PopStyleColorV(2) }()
	if !imgui.BeginPopup("##arrangelayouts") {
		return
	}
	defer imgui.EndPopup()
	gui.PushFont(keyUpFont(max(int(15*s+0.5), 11)))
	defer gui.PopFont()
	w := 300 * s
	imgui.TextColored(keyUpMuted, util.Select(len(config.KeyUpLayouts) == 0, "No layouts saved yet.", "Open a layout"))
	for name := range util.SortedMap(config.KeyUpLayouts) {
		if arrangeRow(name, "", false, w-44*s, 34*s) {
			a.openLayout(config.KeyUpLayouts[name])
			d.resolve(p)
			a.screen = d.screens[0]
			imgui.CloseCurrentPopup()
		}
		imgui.SameLine()
		imgui.PushIDStr(name)
		if arrangeToggle("X", false, 38*s, 34*s) {
			delete(config.KeyUpLayouts, name)
		}
		if imgui.IsItemHovered() {
			imgui.SetTooltip("Delete this layout")
		}
		imgui.PopID()
	}
	imgui.Separator()
	imgui.TextColored(keyUpMuted, "Save this one as")
	imgui.SetNextItemWidth(w - 84*s)
	if imgui.IsWindowAppearing() {
		imgui.SetKeyboardFocusHere()
	}
	enter := imgui.InputTextWithHint("##layoutname", "Name", &a.name, imgui.InputTextFlagsEnterReturnsTrue, nil)
	imgui.SameLine()
	name := strings.TrimSpace(a.name)
	if (arrangeToggle("Save", name != "", 78*s, imgui.FrameHeight()) || enter) && name != "" {
		if config.KeyUpLayouts == nil {
			config.KeyUpLayouts = make(map[string][]ScreenConfig)
		}
		cfg := d.screenConfigs()
		for i := range cfg {
			for j := range cfg[i].Boxes {
				cfg[i].Boxes[j].Tabs = util.MapSlice(cfg[i].Boxes[j].Tabs, func(t CabTabConfig) CabTabConfig { return CabTabConfig{Mode: t.Mode} })
			}
		}
		config.KeyUpLayouts[name] = cfg
		a.note = "Saved as " + name + "."
		imgui.CloseCurrentPopup()
	}
}

// openLayout puts up a layout, with the displays set as they are here.
func (a *arrangeState) openLayout(screens []ScreenConfig) {
	d := a.d
	d.each(func(_ *cabScreen, _ *cabBox, t *cabTab) bool { d.park(t); return true })
	var out []ScreenConfig
	for _, s := range screens {
		s.Boxes = slices.Clone(s.Boxes)
		for i := range s.Boxes {
			s.Boxes[i].Tabs = util.MapSlice(s.Boxes[i].Tabs, func(t CabTabConfig) CabTabConfig {
				if pc, ok := d.parked[t.Mode]; ok {
					return pc
				}
				return t
			})
		}
		out = append(out, s)
	}
	d.load(out)
}
