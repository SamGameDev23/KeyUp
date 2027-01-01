// cmd/vice/keyup_displays.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the displays. KeyUp's window is a black canvas, divided in boxes
// (keyup_layout.go), and each box has a display: STARS, the ASDE-X, the
// tower cab, or one of the small windows. A box with more than one has tabs.
// On another monitor there is either a canvas as well, over all of it, or
// loose windows with the desktop behind them. All of it is set up in Arrange
// screens (keyup_arrange.go); here the edges between boxes can be dragged.
//
// (Sam, 1-1: no bar over the displays, and nothing that needs a key.)

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/stars"
	"github.com/mmp/vice/util"
)

const (
	displaySTARS = "STARS"
	displayASDEX = "ASDE-X"
	displaySAID  = "SAID" // how the surface display goes by at an airport that has that
	displayCab   = "Tower Cab"
	// The small windows, which otherwise float over the displays.
	displayMessages    = "Messages"
	displayCoach       = "Coach"
	displayControllers = "Controllers"
)

var smallDisplays = []string{displayMessages, displayCoach, displayControllers}

func isSmallDisplay(mode string) bool { return slices.Contains(smallDisplays, mode) }

// CabTabConfig is a display as it is saved.
type CabTabConfig struct {
	Mode     string
	Facility string
	Position string // STARS
	ASDEX    *asdexPrefs
	Cab      *towerCabPrefs
}

// CabDisplayConfig has the display windows of an airport from before there
// were boxes, for the settings of the displays.
type CabDisplayConfig struct {
	Windows []CabWindowConfig
}

// CabWindowConfig is such a window.
type CabWindowConfig struct {
	Tabs []CabTabConfig
}

// ScreensConfig has the layouts of a place, for one kind of scenario.
type ScreensConfig struct {
	Layouts []*LayoutConfig
	Last    string // the name of the one used last

	// From when there was only one.
	Arranged bool           `json:",omitempty"`
	Screens  []ScreenConfig `json:",omitempty"`
}

// LayoutConfig is a layout as it was left.
type LayoutConfig struct {
	Name    string
	Used    int64 // when it was used last, for the order
	Screens []ScreenConfig
	// Small is where the small windows are that show; nil in one from before
	// they went with it.
	Small map[string]SmallConfig
}

// monitors is how many monitors it has displays on.
func (l *LayoutConfig) monitors() int {
	n := 1
	for i, s := range l.Screens {
		if i > 0 && len(s.Boxes) > 0 {
			n++
		}
	}
	return n
}

// ScreenConfig is a monitor; the first is the one with KeyUp's own window.
type ScreenConfig struct {
	Monitor platform.KeyUpMonitor
	Whole   bool // black behind the displays
	Boxes   []BoxConfig
}

// BoxConfig is a box and what is in it.
type BoxConfig struct {
	Rect      boxRect
	Tabs      []CabTabConfig
	Active    int
	HideTitle bool
}

type cabTab struct {
	mode     string
	facility string
	position string
	said     bool // the surface display is a SAID
	asdex    *asdexView
	cab      *towerCabView
}

// name is what the display is called.
func (t *cabTab) name() string {
	if t.mode == displayASDEX && t.said {
		return displaySAID
	}
	return t.mode
}

func (t *cabTab) title() string {
	switch t.mode {
	case displaySTARS:
		return "STARS : " + t.facility + "-" + t.position
	case displayASDEX:
		return t.name() + " : " + t.facility
	case displayCab:
		return "Cab : " + t.facility
	}
	return t.mode
}

func (t *cabTab) config() CabTabConfig {
	tc := CabTabConfig{Mode: t.mode, Facility: t.facility, Position: t.position}
	if t.asdex != nil {
		pr := t.asdex.prefs
		tc.ASDEX = &pr
	}
	if t.cab != nil {
		pr := t.cab.prefs
		tc.Cab = &pr
	}
	return tc
}

type cabBox struct {
	id     int
	rect   boxRect
	tabs   []*cabTab
	active int
	// For a loose window.
	hideTitle bool
	place     bool // set the position and size at the next frame
}

// cabScreen is a monitor with displays.
type cabScreen struct {
	monitor platform.KeyUpMonitor // as it was saved; not for the first
	now     *platform.KeyUpMonitor
	whole   bool
	boxes   []*cabBox
}

func (s *cabScreen) rects() []boxRect {
	return util.MapSlice(s.boxes, func(b *cabBox) boxRect { return b.rect })
}

func (s *cabScreen) setRects(rects []boxRect) {
	for i, r := range rects {
		if s.boxes[i].rect != r {
			s.boxes[i].rect, s.boxes[i].place = r, true
		}
	}
}

// dock is where a small window goes that is in a box.
type dock struct {
	window  string
	p0, p1  imgui.Vec2
	visible bool
	tabbed  bool // its name is on a tab
}

// cabDisplays are the displays of a session.
type cabDisplays struct {
	cabin    bool // the tower or the ground
	tracon   bool // the TRACON
	client   *client.ControlClient
	place    string // the airport or the TRACON
	kind     string // what is worked there, one of the kinds below
	airport  av.ICAOAirportCode
	facility string
	maps     *cabMaps
	targets  cabTargets
	safety   *safetyLogic

	screens  []*cabScreen
	guests   []*cabTab // what is on a monitor that is not there now
	focus    *cabTab   // the display the keys go to
	focusBox *cabBox
	monitors []platform.KeyUpMonitor
	mainMon  int
	wasFull  bool
	resolved bool
	mainSize imgui.Vec2
	lastID   int
	docks    map[string]dock
	// placing are the small windows that go somewhere when they are drawn
	// next, loading where a layout has them, until the monitors are known.
	placing map[string]*smallPlace
	loading map[string]SmallConfig

	dragEdge *layoutEdge // an edge that is being dragged, of dragOn
	dragOn   *cabScreen
	dragOff  float32

	starsTex uint32
	starsSz  [2]float32
	drew     bool // STARS was drawn this frame
	texts    map[string]cabFont
	config   *Config
	rotg     bool // show where RNAV departures go in scratchpad 1

	saved  *ScreensConfig          // what the config has for this
	layout *LayoutConfig           // the one on the screens; nil if it has no name yet
	parked map[string]CabTabConfig // the settings of displays that were taken away
}

// The kinds of scenario that each have their own screens (Sam, 1-1).
const (
	kindGround       = "Ground"
	kindTower        = "Tower"
	kindTopDown      = "TRACON + Tower"
	kindFinals       = "Finals"
	kindConsolidated = "TRACON"
)

// What does not go with a session: the textures.
var cabShared struct {
	tiles *cabTileMap
	fonts *cabFonts
	maps  map[av.ICAOAirportCode]*cabMaps
}

func (d *cabDisplays) font(name string, advance, line float32) cabFont {
	key := fmt.Sprint(name, advance, line)
	f, ok := d.texts[key]
	if !ok {
		f = cabShared.fonts.get(name, advance, line)
		d.texts[key] = f
	}
	return f
}

// asdexFont is the ASDE-X's text at a character size of 1 to 6.
func (d *cabDisplays) asdexFont(size int) cabFont {
	size = min(max(size, 1), len(asdexFontSizes))
	return d.font(asdexFontName(size), 0, float32(asdexFontSizes[size-1].line))
}

// cabTextFont is the tower cab display's text at a size of 1 to 5.
func (d *cabDisplays) cabTextFont(size int) cabFont {
	switch size {
	case 1:
		return d.font("sddCharFontSetASize0", 0, 10)
	case 2:
		return d.font("sddCharFontSetASize1", 0, 13)
	case 3:
		return d.font("sddCharFontSetASize3", 0, 16)
	case 4:
		return d.font("sddCharFontSetASize4", 0, 18)
	}
	return d.font("sddCharFontSetASize5", 0, 21)
}

// simClock is the time in the sim, UTC.
func (d *cabDisplays) simClock(c *client.ControlClient) time.Time {
	return c.InterpolatedSimTime().Time().UTC()
}

var keyUpCab *cabDisplays

// keyUpCabActive reports whether the user works a tower or a ground.
func keyUpCabActive(c *client.ControlClient) bool {
	return c != nil && c.State.KeyUpWorksCab()
}

// keyUpHasDisplays reports whether the session is drawn here: all but the
// ones with ERAM.
func keyUpHasDisplays(c *client.ControlClient, sc scope.Scope) bool {
	_, ok := sc.(*stars.Scope)
	return c != nil && (ok || keyUpCabActive(c))
}

// keyUpDisplaysFrame draws the displays, in place of the scope that fills
// the window otherwise. It is called once a frame, before the rest of the
// user interface.
func keyUpDisplaysFrame(config *Config, p platform.Platform, r renderer.Renderer, c *client.ControlClient, sc scope.Scope,
	events []sim.Event, lg *log.Logger) renderer.Stats {
	d := keyUpCab
	if d == nil || d.client != c || d.cabin != c.State.KeyUpWorksCab() || d.tracon != c.State.KeyUpWorksTRACON() {
		same := d != nil && d.client == c
		if d != nil {
			d.save()
		}
		if d = makeCabDisplays(config, p, r, c, lg); d == nil {
			keyUpCab = nil
			return scope.DrawScope(sc, p, r, c, ui.menuBarHeight, events, lg)
		}
		keyUpCab = d
		// The first time here one sets up the screens, and with more than
		// one layout one chooses; not in the middle of
		// a game, when positions change hands.
		if !same {
			keyUpArrange.start(d)
		}
	}
	d.config, d.rotg = config, config.KeyUpROTGFix
	d.resolve(p)
	d.keepSmallInside()
	if d.cabin {
		d.targets.update(c)
		cabShared.tiles.beginFrame(r)
		if d.targets.state != nil {
			d.safety.update(d.maps, d.asdexTargets(), time.Now(), d.targets.state.Tower)
			d.safety.ring(p, c.State.Paused)
		}
	}
	if !hasActiveModalDialogs() && !imgui.CurrentIO().WantTextInput() && !keyUpArrange.shown {
		d.hotkeys()
	}
	if time.Now().Second()%20 == 0 && !keyUpArrange.shown { // there it can still be cancelled
		d.save()
	}
	d.docks = make(map[string]dock)
	if d.onlySTARS() {
		// Nothing else: the scope as vice draws it.
		d.focusBox = d.screens[0].boxes[0]
		d.focus = d.focusBox.tabs[0]
		return scope.DrawScope(sc, p, r, c, ui.menuBarHeight, events, lg)
	}

	clearFramebuffer(r, lg)
	d.drew = false
	var stats renderer.Stats
	draw := &displayDraw{d: d, p: p, r: r, c: c, sc: sc, events: events, lg: lg, stats: &stats}
	draw.live = d.focusable()
	for i, s := range slices.Clone(d.screens) {
		switch {
		case i == 0:
			mv := imgui.MainViewport()
			draw.canvas(s, i, mv.Pos(), mv.Size())
		case s.now == nil || len(s.boxes) == 0:
		case s.whole:
			draw.canvas(s, i, imgui.Vec2{X: s.now.Pos[0], Y: s.now.Pos[1]}, imgui.Vec2{X: s.now.Size[0], Y: s.now.Size[1]})
		default:
			for _, b := range slices.Clone(s.boxes) {
				draw.loose(s, b)
			}
		}
	}
	if !d.drew {
		// STARS is in no box that shows: it keeps up all the same.
		size := d.starsSz
		if size[0] == 0 {
			size = [2]float32{800, 600}
		}
		scope.KeyUpDrawPane(sc, p, r, c, scope.KeyUpPane{Size: size}, events, lg)
		clearFramebuffer(r, lg)
	}
	return stats
}

// keepSmallInside has the floating windows stay at their side of KeyUp's
// window when that gets another size, as when it goes to full screen or back:
// they would be next to it otherwise.
func (d *cabDisplays) keepSmallInside() {
	mv := imgui.MainViewport()
	pos, size, was := mv.Pos(), mv.Size(), d.mainSize
	if size.X < 200 || size.Y < 200 || size == was {
		return
	}
	d.mainSize = size
	if was.X == 0 {
		return
	}
	move := func(at, length, was, now float32) float32 {
		if at+length/2 > was/2 {
			at += now - was
		}
		return max(min(at, now-length), 0)
	}
	if d.cabin {
		// There they are next to the displays, and get larger and smaller
		// with them.
		for _, mode := range d.smallModes() {
			w := imgui.InternalFindWindowByName(smallWindows[mode].title)
			if w == nil || w.CData == nil || d.placing[mode] != nil || !d.smallShown(mode) {
				continue
			}
			x, y, ws := w.Pos().X-pos.X, w.Pos().Y-pos.Y, w.Size()
			if x+ws.X/2 < 0 || y+ws.Y/2 < 0 || x+ws.X/2 > was.X || y+ws.Y/2 > was.Y {
				continue // on another monitor
			}
			d.putOneSmall(mode, &smallPlace{d.screens[0], boxRect{x / was.X, y / was.Y, (x + ws.X) / was.X, (y + ws.Y) / was.Y}.pushedIn()})
		}
		return
	}
	for _, sw := range smallWindows {
		title := sw.title
		w := imgui.InternalFindWindowByName(title)
		if w == nil || w.CData == nil {
			continue
		}
		x, y := w.Pos().X-pos.X, w.Pos().Y-pos.Y
		ws := w.Size()
		if x+ws.X/2 < 0 || y+ws.Y/2 < 0 || x+ws.X/2 > was.X || y+ws.Y/2 > was.Y {
			continue // somewhere else
		}
		imgui.SetWindowPosStrV(title, imgui.Vec2{X: pos.X + move(x, ws.X, was.X, size.X), Y: pos.Y + move(y, ws.Y, was.Y, size.Y)}, imgui.CondAlways)
	}
}

// focusable reports whether the displays get the mouse and the keyboard.
func (d *cabDisplays) focusable() bool {
	return !hasActiveModalDialogs() && !keyUpArrange.shown
}

// onlySTARS reports whether there is nothing but STARS, over all of KeyUp's
// window.
func (d *cabDisplays) onlySTARS() bool {
	if d.cabin || len(d.guests) > 0 {
		return false
	}
	for i, s := range d.screens {
		if i > 0 && s.now != nil && len(s.boxes) > 0 {
			return false
		}
	}
	m := d.screens[0]
	return len(m.boxes) == 1 && m.boxes[0].rect.full() && len(m.boxes[0].tabs) == 1 && m.boxes[0].tabs[0].mode == displaySTARS
}

func clearFramebuffer(r renderer.Renderer, lg *log.Logger) {
	cb := renderer.GetCommandBuffer(lg)
	defer renderer.ReturnCommandBuffer(cb)
	cb.ClearRGB(renderer.RGB{})
	r.RenderCommandBuffer(cb)
}

func makeCabDisplays(config *Config, p platform.Platform, r renderer.Renderer, c *client.ControlClient, lg *log.Logger) *cabDisplays {
	d := &cabDisplays{client: c, config: config, cabin: c.State.KeyUpWorksCab(), tracon: c.State.KeyUpWorksTRACON(), safety: makeSafetyLogic(),
		texts: make(map[string]cabFont), parked: make(map[string]CabTabConfig), facility: c.State.Facility, place: c.State.Facility}
	if d.cabin {
		d.airport = c.State.KeyUpCab.Airport
		if cabShared.tiles == nil {
			cabShared.tiles = makeCabTileMap(lg)
			cabShared.fonts = loadCabFonts(r, p, lg)
			cabShared.maps = make(map[av.ICAOAirportCode]*cabMaps)
		}
		d.maps = cabShared.maps[d.airport]
		if d.maps == nil {
			sf := sim.LoadSurface(d.airport)
			if sf == nil {
				return nil
			}
			d.maps = makeCabMaps(sf)
			cabShared.maps[d.airport] = d.maps
		}
		d.facility, d.place = strings.TrimPrefix(string(d.airport), "K"), string(d.airport)
		if i := slices.Index(safetyConfigs, c.State.KeyUpCab.RunwayConfig); i >= 0 {
			d.safety.config = i
		}
	}
	switch kind, _ := keyUpScenarioKind(c.State.ScenarioName); {
	case d.cabin && d.tracon:
		d.kind = kindTopDown
	case d.cabin && c.State.KeyUpCab.Ground && !c.State.KeyUpCab.Tower:
		d.kind = kindGround
	case d.cabin:
		d.kind = kindTower
	case kind == keyUpKindFinals:
		d.kind = kindFinals
	default: // the satellites too
		d.kind = kindConsolidated
	}

	if config.KeyUpScreens == nil {
		config.KeyUpScreens = make(map[string]*ScreensConfig)
	}
	key := d.key()
	if config.KeyUpScreens[key] == nil {
		config.KeyUpScreens[key] = &ScreensConfig{}
		if d.cabin {
			// The first time at this airport: with the small windows, whatever
			// was closed elsewhere.
			config.KeyUpHideCoach, config.KeyUpShowControllers = false, true
			ui.showMessages = true
		}
	}
	d.saved = config.KeyUpScreens[key]
	if d.saved.Arranged && len(d.saved.Layouts) == 0 && len(d.saved.Screens) > 0 {
		d.saved.Layouts = []*LayoutConfig{{Name: "My screens", Screens: d.saved.Screens}}
	}
	d.saved.Arranged, d.saved.Screens = false, nil
	if len(d.saved.Layouts) == 0 {
		d.load(nil)
	} else {
		d.useLayout(d.saved.Layouts[max(0, slices.IndexFunc(d.saved.Layouts, func(l *LayoutConfig) bool { return l.Name == d.saved.Last }))])
	}
	return d
}

// useLayout puts up a layout.
func (d *cabDisplays) useLayout(l *LayoutConfig) {
	d.layout = l
	d.saved.Last, l.Used = l.Name, time.Now().Unix()
	d.load(l.Screens)
	d.loading = l.Small
}

// key is what the screens are kept under.
func (d *cabDisplays) key() string { return d.place + " " + d.kind }

// displays are the displays there are here, the one that matters most
// first.
func (d *cabDisplays) displays() []string {
	surface := d.cabin && len(d.maps.asdex) > 0
	var out []string
	switch d.kind {
	case kindGround:
		out = []string{displayASDEX, displayCab, displaySTARS}
	case kindTower:
		out = []string{displayASDEX, displaySTARS, displayCab}
	case kindTopDown:
		out = []string{displaySTARS, displayASDEX, displayCab} // the TRACON's is the main one (Sam, 1-1)
	default:
		out = []string{displaySTARS}
	}
	if !surface {
		out = slices.DeleteFunc(out, func(m string) bool { return m == displayASDEX })
		if d.kind == kindTower {
			out = []string{displayCab, displaySTARS}
		}
	}
	return append(out, displayMessages, displayControllers, displayCoach)
}

// modeName is the name of a kind of display at this airport.
func (d *cabDisplays) modeName(mode string) string {
	if mode == displayASDEX && d.maps != nil && d.maps.sf.SAID {
		return displaySAID
	}
	return mode
}

// standard puts up the screens that one starts with.
func (d *cabDisplays) standard() {
	preset := presetOne
	switch d.kind {
	case kindGround:
		preset = presetTwo
	case kindTower, kindTopDown:
		preset = presetThree
	}
	all := d.displays()
	n := len(slices.DeleteFunc(slices.Clone(all), isSmallDisplay))
	if n < len(screenPresets[preset].boxes) {
		preset = max(n-1, 0)
	}
	s := &cabScreen{whole: true}
	d.screens = []*cabScreen{s}
	for i, r := range screenPresets[preset].boxes {
		if d.cabin && r[0] < d.smallRowWidth()-layoutEps && r[3] > 1-layoutEps {
			r[3] = smallRowTop // the small windows go below it
		}
		s.boxes = append(s.boxes, d.newBox(r, d.newTab(all[i])))
	}
	if d.cabin {
		places := make(map[string]*smallPlace)
		for mode, r := range d.smallRow() {
			places[mode] = &smallPlace{s, r}
		}
		d.putSmall(places)
	}
	d.loading = nil
	d.resolved = false
	d.focusFirst()
}

// load puts up screens that were saved.
func (d *cabDisplays) load(screens []ScreenConfig) {
	d.screens, d.guests, d.dragEdge = nil, nil, nil
	for i, sc := range screens {
		s := &cabScreen{monitor: sc.Monitor, whole: sc.Whole || i == 0}
		d.screens = append(d.screens, s)
		for _, bc := range sc.Boxes {
			if bc.Rect.w() <= 0 || bc.Rect.h() <= 0 {
				continue
			}
			b := d.newBox(bc.Rect, nil)
			b.active, b.hideTitle = bc.Active, bc.HideTitle
			for _, tc := range bc.Tabs {
				if t := d.makeTab(tc); t != nil {
					b.tabs = append(b.tabs, t)
				}
			}
			s.boxes = append(s.boxes, b)
		}
	}
	if len(d.screens) == 0 || d.tabCount() == 0 {
		d.standard()
		return
	}
	d.resolved = false
	d.focusFirst()
}

func (d *cabDisplays) tabCount() int {
	n := 0
	d.each(func(*cabScreen, *cabBox, *cabTab) bool { n++; return true })
	return n
}

// each goes over the displays until f returns false.
func (d *cabDisplays) each(f func(s *cabScreen, b *cabBox, t *cabTab) bool) {
	for _, s := range d.screens {
		for _, b := range s.boxes {
			for _, t := range b.tabs {
				if !f(s, b, t) {
					return
				}
			}
		}
	}
}

// find returns where the first display of a kind is.
func (d *cabDisplays) find(mode string) (*cabScreen, *cabBox, *cabTab) {
	var fs *cabScreen
	var fb *cabBox
	var ft *cabTab
	d.each(func(s *cabScreen, b *cabBox, t *cabTab) bool {
		if t.mode == mode {
			fs, fb, ft = s, b, t
			return false
		}
		return true
	})
	return fs, fb, ft
}

// focusFirst has the keyboard go to the display that matters most.
func (d *cabDisplays) focusFirst() {
	d.focus, d.focusBox = nil, nil
	for _, mode := range d.displays() {
		if _, b, t := d.find(mode); t != nil && !isSmallDisplay(mode) {
			d.focus, d.focusBox = t, b
			return
		}
	}
}

func (d *cabDisplays) newBox(r boxRect, t *cabTab) *cabBox {
	d.lastID++
	b := &cabBox{id: d.lastID, rect: r, place: true}
	if t != nil {
		b.tabs = []*cabTab{t}
	}
	return b
}

// newTab makes a display with the settings that one of its kind had last at
// this airport; nil if there can't be another one.
func (d *cabDisplays) newTab(mode string) *cabTab {
	tc := CabTabConfig{Mode: mode}
	if pc, ok := d.parked[mode]; ok {
		tc = pc
	} else if _, _, t := d.find(mode); t != nil {
		tc = t.config()
	} else if mode == displayASDEX || mode == displayCab {
		ok := func(c CabTabConfig) bool { return c.Mode == mode && (c.ASDEX != nil || c.Cab != nil) }
		var found []CabTabConfig
		for key, sc := range util.SortedMap(d.config.KeyUpScreens) {
			if strings.HasPrefix(key, d.place+" ") {
				for _, l := range sc.Layouts {
					for _, s := range l.Screens {
						for _, b := range s.Boxes {
							found = append(found, util.FilterSlice(b.Tabs, ok)...)
						}
					}
				}
			}
		}
		for _, key := range []av.ICAOAirportCode{d.airport, d.airport + " TRACON"} {
			if old := d.config.KeyUpCab[key]; old != nil {
				for _, w := range old.Windows {
					found = append(found, util.FilterSlice(w.Tabs, ok)...)
				}
			}
		}
		if len(found) > 0 {
			tc = found[0]
		}
	}
	tc.Position = ""
	return d.makeTab(tc)
}

func (d *cabDisplays) makeTab(tc CabTabConfig) *cabTab {
	if !slices.Contains(d.displays(), tc.Mode) {
		return nil
	}
	t := &cabTab{mode: tc.Mode, facility: d.facility, said: d.maps != nil && d.maps.sf.SAID}
	switch tc.Mode {
	case displaySTARS:
		if _, _, o := d.find(displaySTARS); o != nil {
			return nil // there is one
		}
		if d.tracon { // the TRACON's own
			t.facility, t.position = d.client.State.Facility, string(d.client.State.PrimaryPositionForTCW(d.client.State.UserTCW))
		} else {
			t.position = string(sim.KeyUpCabLocalOf(d.client.State.Facility, "")) // Sam: ground uses the tower's, too
		}
	case displayASDEX:
		pr := asdexPrefs{}
		if tc.ASDEX != nil {
			pr = *tc.ASDEX
		}
		t.asdex = makeASDEXView(pr)
	case displayCab:
		pr := towerCabPrefs{}
		if tc.Cab != nil {
			pr = *tc.Cab
		}
		t.cab = makeTowerCabView(pr)
	default: // a small window, of which there is one
		if _, _, o := d.find(tc.Mode); o != nil {
			return nil
		}
	}
	return t
}

func (d *cabDisplays) save() {
	if len(d.screens) > 0 && d.layout != nil {
		d.layout.Screens, d.layout.Small = d.screenConfigs(), d.smallConfigs()
	}
}

// keyUpSaveDisplays keeps the displays as they are, when KeyUp closes.
func keyUpSaveDisplays() {
	if keyUpCab != nil {
		keyUpCab.save()
	}
}

// screenConfigs is what there is on the screens, to save.
func (d *cabDisplays) screenConfigs() []ScreenConfig {
	var out []ScreenConfig
	for i, s := range d.screens {
		if i > 0 && len(s.boxes) == 0 {
			continue
		}
		sc := ScreenConfig{Monitor: s.monitor, Whole: s.whole}
		for _, b := range s.boxes {
			sc.Boxes = append(sc.Boxes, BoxConfig{Rect: b.rect, Active: min(b.active, max(len(b.tabs)-1, 0)), HideTitle: b.hideTitle,
				Tabs: util.MapSlice(b.tabs, func(t *cabTab) CabTabConfig { return t.config() })})
		}
		out = append(out, sc)
	}
	return out
}

// resolve finds the monitors that the screens were on, when the monitors
// change or KeyUp goes to another one. The displays of a monitor that is not
// there go to the first box, as tabs, for as long.
func (d *cabDisplays) resolve(p platform.Platform) {
	ms := p.KeyUpMonitors()
	if d.resolved && slices.Equal(ms, d.monitors) && p.IsFullScreen() == d.wasFull {
		return
	}
	d.monitors, d.wasFull, d.resolved = ms, p.IsFullScreen(), true
	mv := imgui.MainViewport()
	d.mainMon = monitorAt(ms, mv.Pos().X+mv.Size().X/2, mv.Pos().Y+mv.Size().Y/2)
	taken := map[int]bool{d.mainMon: true}
	for _, s := range d.screens {
		s.now = nil
	}
	for _, same := range []func(a, b platform.KeyUpMonitor) bool{
		func(a, b platform.KeyUpMonitor) bool { return a == b },
		func(a, b platform.KeyUpMonitor) bool { return a.Pos == b.Pos },
		func(a, b platform.KeyUpMonitor) bool { return a.Name == b.Name },
		func(a, b platform.KeyUpMonitor) bool { return true },
	} {
		for _, s := range d.screens[1:] {
			for i := range ms {
				if s.now == nil && !taken[i] && len(s.boxes) > 0 && same(s.monitor, ms[i]) {
					s.now, taken[i] = &ms[i], true
				}
			}
		}
	}
	d.screens = slices.DeleteFunc(d.screens, func(s *cabScreen) bool { return s != d.screens[0] && len(s.boxes) == 0 })
	d.guests = nil
	for _, s := range d.screens[1:] {
		if s.now != nil {
			s.monitor = *s.now
		}
		for _, b := range s.boxes {
			b.place = true
			if s.now == nil {
				d.guests = append(d.guests, b.tabs...)
			}
		}
	}
	// The other ones, for Arrange screens.
	for i := range ms {
		if !taken[i] {
			d.screens = append(d.screens, &cabScreen{monitor: ms[i], now: &ms[i]})
		}
	}
	if len(d.screens[0].boxes) == 0 && len(d.guests) > 0 {
		d.screens[0].boxes = []*cabBox{d.newBox(fullBox, nil)}
	}
	if d.loading != nil {
		d.loadSmall(d.loading)
		d.loading = nil
	}
}

func monitorAt(ms []platform.KeyUpMonitor, x, y float32) int {
	return max(0, slices.IndexFunc(ms, func(m platform.KeyUpMonitor) bool {
		return x >= m.Pos[0] && x < m.Pos[0]+m.Size[0] && y >= m.Pos[1] && y < m.Pos[1]+m.Size[1]
	}))
}

// tabsOf are the displays in a box.
func (d *cabDisplays) tabsOf(b *cabBox) []*cabTab {
	if len(d.guests) > 0 && len(d.screens[0].boxes) > 0 && d.screens[0].boxes[0] == b {
		return append(slices.Clone(b.tabs), d.guests...)
	}
	return b.tabs
}

func (d *cabDisplays) current(b *cabBox) *cabTab {
	tabs := d.tabsOf(b)
	if len(tabs) == 0 {
		return nil
	}
	b.active = min(max(b.active, 0), len(tabs)-1)
	return tabs[b.active]
}

// park keeps the settings of a display that is taken away.
func (d *cabDisplays) park(t *cabTab) {
	if !isSmallDisplay(t.mode) {
		d.parked[t.mode] = t.config()
	}
}

// closeTab takes a display away.
func (d *cabDisplays) closeTab(s *cabScreen, b *cabBox, i int) {
	if i >= len(b.tabs) {
		return // one from another monitor
	}
	d.park(b.tabs[i])
	b.tabs = slices.Delete(b.tabs, i, i+1)
	if b.active >= i && b.active > 0 {
		b.active--
	}
	if len(b.tabs) == 0 {
		d.dropBox(s, b)
	}
	if d.focus, d.focusBox = d.current(b), b; d.focus == nil || isSmallDisplay(d.focus.mode) {
		d.focusFirst()
	}
}

// dropBox takes an empty box away, and has the other ones fill its place. A
// monitor without any is the desktop again; KeyUp's own screen keeps its last
// one.
func (d *cabDisplays) dropBox(s *cabScreen, b *cabBox) {
	if s == d.screens[0] && len(s.boxes) == 1 {
		return
	}
	s.boxes = slices.DeleteFunc(s.boxes, func(o *cabBox) bool { return o == b })
	d.closeGap(s, b.rect)
	if len(s.boxes) == 0 {
		s.whole = false
	}
}

// screenOf returns the screen that a box is on.
func (d *cabDisplays) screenOf(b *cabBox) *cabScreen {
	for _, s := range d.screens {
		if slices.Contains(s.boxes, b) {
			return s
		}
	}
	return nil
}

// hotkeys are the ones of CRC. They are never needed.
func (d *cabDisplays) hotkeys() {
	io := imgui.CurrentIO()
	if !io.KeyCtrl() {
		return
	}
	key := func(k imgui.Key) bool { return imgui.IsKeyPressedBoolV(k, false) }
	if key(imgui.KeyN) {
		keyUpArrange.open(d, false)
		return
	}
	b := d.focusBox
	if b == nil {
		return
	}
	s := d.screenOf(b)
	n := len(d.tabsOf(b))
	loose := s != nil && s != d.screens[0] && !s.whole
	switch {
	case key(imgui.KeyW) && (n > 1 || loose):
		d.closeTab(s, b, b.active)
	case key(imgui.KeyTab) && n > 1:
		b.active = (b.active + util.Select(io.KeyShift(), n-1, 1)) % n
		d.focus = d.current(b)
	case key(imgui.KeyB) && loose:
		b.hideTitle = !b.hideTitle
	}
}

// keyUpToggleFullScreen is Alt+Enter: full screen for KeyUp's window, or for
// the displays on another monitor if one of those is in use.
func keyUpToggleFullScreen(p platform.Platform, c *client.ControlClient) {
	if d := keyUpCab; d != nil && c != nil && d.client == c && d.focusBox != nil && keyUpPause.shown == 0 && !keyUpArrange.shown {
		if s := d.screenOf(d.focusBox); s != nil && s != d.screens[0] && s.now != nil {
			d.setWhole(s, !s.whole)
			return
		}
	}
	p.EnableFullScreen(!p.IsFullScreen())
}

// setWhole makes another monitor all KeyUp's, or only has windows on it.
func (d *cabDisplays) setWhole(s *cabScreen, whole bool) {
	s.whole = whole
	for _, b := range s.boxes {
		b.place = true
		if len(s.boxes) == 1 {
			if whole {
				b.rect = fullBox
			} else if b.rect.full() {
				b.rect = boxRect{0.1, 0.1, 0.9, 0.9}
			}
		}
	}
	if whole {
		// Windows can be over each other; boxes can't.
		rects := s.rects()
		for i := range rects {
			for j := range i {
				if rects[i].overlaps(rects[j]) {
					d.applyPreset(s, min(len(rects), len(screenPresets))-1, false)
					return
				}
			}
		}
	}
}

// applyPreset divides a screen again. What was in the boxes stays there, in
// the same order; with fill, new ones get what is not shown yet. It returns
// the displays for which there is no box any more.
func (d *cabDisplays) applyPreset(s *cabScreen, preset int, fill bool) []*cabTab {
	rects := screenPresets[preset].boxes
	slices.SortStableFunc(s.boxes, func(a, b *cabBox) int { // the empty ones go first
		return util.Select(len(a.tabs) == 0, 1, 0) - util.Select(len(b.tabs) == 0, 1, 0)
	})
	var left []*cabTab
	for i, r := range rects {
		if i >= len(s.boxes) {
			s.boxes = append(s.boxes, d.newBox(r, nil))
		}
		s.boxes[i].rect, s.boxes[i].place = r, true
	}
	for _, b := range s.boxes[len(rects):] {
		for _, t := range b.tabs {
			d.park(t)
			left = append(left, t)
		}
	}
	s.boxes = s.boxes[:len(rects)]
	if fill {
		for _, b := range s.boxes {
			if len(b.tabs) > 0 {
				continue
			}
			for _, mode := range d.displays() {
				if _, _, t := d.find(mode); t == nil {
					if t := d.newTab(mode); t != nil {
						b.tabs = []*cabTab{t}
						break
					}
				}
			}
		}
	}
	return left
}

///////////////////////////////////////////////////////////////////////////
// Drawing

const cabTitleH, cabTabH = 25, 21

// displayDraw is what it takes to draw the displays in a frame.
type displayDraw struct {
	d      *cabDisplays
	p      platform.Platform
	r      renderer.Renderer
	c      *client.ControlClient
	sc     scope.Scope
	events []sim.Event
	lg     *log.Logger
	stats  *renderer.Stats
	live   bool // the displays get the mouse and the keyboard
}

const displayWindowFlags = imgui.WindowFlagsNoTitleBar | imgui.WindowFlagsNoScrollbar | imgui.WindowFlagsNoScrollWithMouse |
	imgui.WindowFlagsNoCollapse | imgui.WindowFlagsNoSavedSettings | imgui.WindowFlagsNoNav

func pushDisplayStyle() {
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{})
	imgui.PushStyleVarFloat(imgui.StyleVarWindowRounding, 0)
	imgui.PushStyleVarFloat(imgui.StyleVarWindowBorderSize, 0)
	imgui.PushStyleVarFloat(imgui.StyleVarChildBorderSize, 0)
	imgui.PushStyleVarFloat(imgui.StyleVarChildRounding, 0)
	imgui.PushStyleColorVec4(imgui.ColWindowBg, imgui.Vec4{W: 1})
	imgui.PushStyleColorVec4(imgui.ColChildBg, imgui.Vec4{W: 1})
}

func popDisplayStyle() {
	imgui.PopStyleColorV(2)
	imgui.PopStyleVarV(5)
}

// least is the smallest size of a box, as parts of the screen.
func leastBox(size imgui.Vec2) [2]float32 {
	return [2]float32{min(180/max(size.X, 1), 0.5), min(110/max(size.Y, 1), 0.5)}
}

// boxPixels is where a box is on a screen. Boxes side by side have a thin
// line between them.
func boxPixels(r boxRect, pos, size imgui.Vec2) (p0, p1 imgui.Vec2) {
	at := func(f, o, s float32) float32 { return o + float32(int(f*s+0.5)) }
	p0 = imgui.Vec2{X: at(r[0], pos.X, size.X), Y: at(r[1], pos.Y, size.Y)}
	p1 = imgui.Vec2{X: at(r[2], pos.X, size.X), Y: at(r[3], pos.Y, size.Y)}
	if r[0] > layoutEps {
		p0.X++
	}
	if r[1] > layoutEps {
		p0.Y++
	}
	if r[2] < 1-layoutEps {
		p1.X--
	}
	if r[3] < 1-layoutEps {
		p1.Y--
	}
	return p0, p1
}

// canvas draws a screen that is all KeyUp's.
func (dd *displayDraw) canvas(s *cabScreen, i int, pos, size imgui.Vec2) {
	d := dd.d
	if size.X < 50 || size.Y < 50 {
		return // minimized
	}
	name := fmt.Sprintf("KeyUp##canvas%d", i)
	imgui.SetNextWindowPos(pos)
	if i == 0 {
		imgui.SetNextWindowSize(size)
		imgui.SetNextWindowViewport(imgui.MainViewport().ID())
	} else {
		// One pixel taller than the monitor, as the main window
		// (platform/glfw/keyup_borderless.go).
		imgui.SetNextWindowSize(imgui.Vec2{X: size.X, Y: size.Y + 1})
	}
	pushDisplayStyle()
	imgui.BeginV(name, nil, displayWindowFlags|imgui.WindowFlagsNoMove|imgui.WindowFlagsNoResize|imgui.WindowFlagsNoBringToFrontOnFocus)
	popDisplayStyle()

	over := dd.live && keyUpPause.shown == 0 && imgui.IsWindowHoveredV(imgui.HoveredFlagsChildWindows|imgui.HoveredFlagsAllowWhenBlockedByActiveItem)
	busy := dd.edges(s, pos, size, over)
	dl := imgui.WindowDrawList()
	line := rgb8{58, 62, 66}.u32(1)
	for _, b := range s.boxes {
		p0, p1 := boxPixels(b.rect, pos, size)
		if p1.X-p0.X < 20 || p1.Y-p0.Y < 20 {
			continue
		}
		if !b.rect.full() {
			dl.AddRectV(imgui.Vec2{X: p0.X - 1, Y: p0.Y - 1}, imgui.Vec2{X: p1.X + 1, Y: p1.Y + 1}, line, 0, 0, 1)
		}
		imgui.SetCursorScreenPos(p0)
		pushDisplayStyle()
		imgui.BeginChildStrV(fmt.Sprintf("##box%d", b.id), imgui.Vec2{X: p1.X - p0.X, Y: p1.Y - p0.Y}, 0,
			imgui.WindowFlagsNoScrollbar|imgui.WindowFlagsNoScrollWithMouse|imgui.WindowFlagsNoMove|imgui.WindowFlagsNoNav)
		popDisplayStyle()
		dd.box(s, b, name, p0, p1, 0, !busy)
		imgui.EndChild()
	}
	if e := d.dragEdge; e != nil && d.dragOn == s {
		drawEdge(imgui.ForegroundDrawListViewportPtrV(imgui.WindowViewport()), e, pos, size, keyUpU32(keyUpAccent))
	}
	if len(s.boxes) == 0 {
		lobbyText(dl, imgui.Vec2{X: pos.X + size.X/2, Y: pos.Y + size.Y/2}, 17, false, keyUpU32(keyUpMuted), "No displays here. Pause with Ctrl+P and choose Arrange screens.", 0.5)
	}
	if i > 0 && keyUpPause.shown > 0 { // the pause screen is on the first one
		fg := imgui.ForegroundDrawListViewportPtrV(imgui.WindowViewport())
		fg.AddRectFilled(pos, imgui.Vec2{X: pos.X + size.X, Y: pos.Y + size.Y + 1}, keyUpU32(imgui.Vec4{X: 0.055, Y: 0.059, Z: 0.063, W: 0.93 * keyUpPause.shown}))
		lobbyText(fg, imgui.Vec2{X: pos.X + size.X/2, Y: pos.Y + size.Y/2}, 64, true, keyUpU32(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.85 * keyUpPause.shown}), "PAUSED", 0.5)
	}
	imgui.End()
	dd.settings(s)
}

func drawEdge(dl *imgui.DrawList, e *layoutEdge, pos, size imgui.Vec2, col uint32) {
	if e.axis == 0 {
		x := float32(int(pos.X + e.at*size.X))
		dl.AddRectFilled(imgui.Vec2{X: x - 1, Y: pos.Y + e.visible[0]*size.Y}, imgui.Vec2{X: x + 1, Y: pos.Y + e.visible[1]*size.Y}, col)
	} else {
		y := float32(int(pos.Y + e.at*size.Y))
		dl.AddRectFilled(imgui.Vec2{X: pos.X + e.visible[0]*size.X, Y: y - 1}, imgui.Vec2{X: pos.X + e.visible[1]*size.X, Y: y + 1}, col)
	}
}

// edges has the lines between the boxes dragged. It reports whether the
// mouse is taken for that.
func (dd *displayDraw) edges(s *cabScreen, pos, size imgui.Vec2, over bool) bool {
	d := dd.d
	mouse := imgui.MousePos()
	x, y := (mouse.X-pos.X)/size.X, (mouse.Y-pos.Y)/size.Y
	if d.dragEdge != nil && d.dragOn == s {
		e := d.dragEdge
		if !imgui.IsMouseDown(imgui.MouseButtonLeft) {
			d.dragEdge = nil
			d.save()
			return true
		}
		rects := s.rects()
		e.move(rects, util.Select(e.axis == 0, x, y)-d.dragOff, 8/util.Select(e.axis == 0, size.X, size.Y))
		s.setRects(rects)
		setEdgeCursor(e.axis)
		return true
	}
	if !over || d.dragEdge != nil || imgui.IsMouseDragging(imgui.MouseButtonLeft) {
		return false
	}
	e, ok := edgeAt(s.rects(), x, y, 4/size.X, 4/size.Y, false)
	if !ok {
		return false
	}
	setEdgeCursor(e.axis)
	if imgui.IsMouseClickedBool(imgui.MouseButtonLeft) {
		e.limit(s.rects(), leastBox(size))
		d.dragEdge, d.dragOn, d.dragOff = &e, s, util.Select(e.axis == 0, x, y)-e.at
	}
	return true
}

func setEdgeCursor(axis int) {
	imgui.SetMouseCursor(util.Select(axis == 0, imgui.MouseCursorResizeEW, imgui.MouseCursorResizeNS))
}

// box draws what is in a box.
func (dd *displayDraw) box(s *cabScreen, b *cabBox, window string, p0, p1 imgui.Vec2, edge float32, free bool) {
	d := dd.d
	dl := imgui.WindowDrawList()
	if len(d.tabsOf(b)) > 1 {
		gui.PushFont(keyUpWindowFont())
		p0.Y += dd.tabs(s, b, dl, p0, p1.X-p0.X)
		gui.PopFont()
	}
	t := d.current(b) // sets b.active right as well
	for i, o := range d.tabsOf(b) {
		if isSmallDisplay(o.mode) {
			d.docks[o.mode] = dock{window: window, p0: p0, p1: p1, visible: i == b.active, tabbed: len(d.tabsOf(b)) > 1}
		}
	}
	if p1.X < p0.X+20 || p1.Y < p0.Y+20 {
		return
	}
	if t != nil && isSmallDisplay(t.mode) {
		return // it is drawn later (keyUpBeginDock)
	}
	// A button over all of it, so that clicks don't move the window; a few
	// pixels stay free at the edges of a loose one to resize it.
	imgui.SetCursorScreenPos(imgui.Vec2{X: p0.X + edge, Y: p0.Y})
	imgui.InvisibleButtonV("##display", imgui.Vec2{X: p1.X - p0.X - 2*edge, Y: p1.Y - p0.Y - edge},
		imgui.ButtonFlagsMouseButtonLeft|imgui.ButtonFlagsMouseButtonRight|imgui.ButtonFlagsMouseButtonMiddle)
	hovered := imgui.IsItemHoveredV(imgui.HoveredFlagsAllowWhenBlockedByActiveItem) && dd.live && free
	if t == nil {
		lobbyText(dl, imgui.Vec2{X: (p0.X + p1.X) / 2, Y: (p0.Y + p1.Y) / 2}, 15, false, keyUpU32(keyUpMuted), "Empty", 0.5)
		return
	}
	if imgui.IsItemActivated() && free {
		d.focus, d.focusBox = t, b
	}
	focused := d.focus == t && dd.live && !imgui.CurrentIO().WantTextInput()
	switch t.mode {
	case displayASDEX:
		t.asdex.draw(d, dd.c, dd.p, dl, p0, p1, hovered, focused)
	case displayCab:
		t.cab.draw(d, dd.c, dd.p, dl, p0, p1, hovered, focused)
	case displaySTARS:
		st := d.drawSTARS(dd.p, dd.r, dd.c, dd.sc, dl, p0, p1, hovered, focused, dd.events, dd.lg)
		dd.stats.NDrawCalls += st.NDrawCalls
	}
}

// settings draws the settings windows of the cab displays.
func (dd *displayDraw) settings(s *cabScreen) {
	for _, b := range s.boxes {
		for _, t := range dd.d.tabsOf(b) {
			if t.cab != nil {
				t.cab.drawSettings(fmt.Sprintf("%p", t))
			}
		}
	}
}

// loose draws a window of its own on a monitor with the desktop.
func (dd *displayDraw) loose(s *cabScreen, b *cabBox) {
	d, m := dd.d, *s.now
	abs := func(r boxRect) (pos, size imgui.Vec2) {
		return imgui.Vec2{X: m.Pos[0] + r[0]*m.Size[0], Y: m.Pos[1] + r[1]*m.Size[1]}, imgui.Vec2{X: r.w() * m.Size[0], Y: r.h() * m.Size[1]}
	}
	if b.place {
		pos, size := abs(b.rect)
		imgui.SetNextWindowPos(pos)
		imgui.SetNextWindowSize(size)
	}
	placed := b.place
	b.place = false
	label := "KeyUp"
	if t := d.current(b); t != nil {
		label = "KeyUp : " + t.name()
	}
	name := fmt.Sprintf("%s###keyuploose%d", label, b.id)
	imgui.SetNextWindowSizeConstraints(imgui.Vec2{X: 240, Y: 120}, imgui.Vec2{X: 8000, Y: 8000})
	pushDisplayStyle()
	imgui.BeginV(name, nil, displayWindowFlags)
	popDisplayStyle()
	pos, size := imgui.WindowPos(), imgui.WindowSize()

	if !placed && !imgui.IsMouseDown(imgui.MouseButtonLeft) {
		r := boxRect{(pos.X - m.Pos[0]) / m.Size[0], (pos.Y - m.Pos[1]) / m.Size[1], (pos.X + size.X - m.Pos[0]) / m.Size[0], (pos.Y + size.Y - m.Pos[1]) / m.Size[1]}
		switch on := monitorAt(d.monitors, pos.X+size.X/2, pos.Y+min(size.Y/2, 200)); {
		case d.monitors[on] == m:
			b.rect = r
		case on == d.mainMon && d.wasFull:
			b.place = true // that one is full: back to where it was
		default:
			for _, o := range d.screens[1:] {
				if o.now == nil || *o.now != d.monitors[on] {
					continue
				}
				if o.whole {
					b.place = true
				} else {
					n := *o.now
					b.rect = boxRect{(pos.X - n.Pos[0]) / n.Size[0], (pos.Y - n.Pos[1]) / n.Size[1], (pos.X + size.X - n.Pos[0]) / n.Size[0], (pos.Y + size.Y - n.Pos[1]) / n.Size[1]}
					s.boxes = slices.DeleteFunc(s.boxes, func(x *cabBox) bool { return x == b })
					o.boxes = append(o.boxes, b)
				}
				break
			}
		}
	}
	closed := false
	if vp := imgui.WindowViewport(); vp != nil && vp.ID() != imgui.MainViewport().ID() && vp.PlatformRequestClose() {
		closed = true // Alt+F4 in the window
	}
	dl := imgui.WindowDrawList()
	p0, p1 := pos, imgui.Vec2{X: pos.X + size.X, Y: pos.Y + size.Y}
	if !b.hideTitle {
		full, cl := drawLooseTitle(label, dl, pos, size)
		if full {
			d.setWhole(s, true)
		}
		closed = closed || cl
		p0.Y += cabTitleH
	}
	dl.AddRectV(pos, p1, rgb8{70, 74, 78}.u32(1), 0, 0, 1)
	p0.X, p1.X, p1.Y = p0.X+1, p1.X-1, p1.Y-1
	dd.box(s, b, name, p0, p1, 5, true)
	imgui.End()
	if closed {
		for len(b.tabs) > 0 && slices.Contains(s.boxes, b) {
			d.closeTab(s, b, 0)
		}
		if slices.Contains(s.boxes, b) {
			d.dropBox(s, b)
		}
		d.focusFirst()
	}
}

// drawLooseTitle draws the title bar of a loose window, with its buttons.
func drawLooseTitle(title string, dl *imgui.DrawList, pos, size imgui.Vec2) (full, closed bool) {
	white := rgb8{225, 225, 225}.u32(1)
	dl.AddRectFilled(pos, imgui.Vec2{X: pos.X + size.X, Y: pos.Y + cabTitleH}, rgb8{28, 30, 32}.u32(1))
	gui.PushFont(keyUpWindowFont())
	dl.AddTextVec2(imgui.Vec2{X: pos.X + 11, Y: pos.Y + 5}, white, title)
	gui.PopFont()
	const bw = 30
	mid := pos.Y + cabTitleH/2
	button := func(id string, x float32, hover rgb8) bool {
		imgui.SetCursorScreenPos(imgui.Vec2{X: x, Y: pos.Y})
		hit := imgui.InvisibleButton(id, imgui.Vec2{X: bw, Y: cabTitleH})
		if imgui.IsItemHovered() {
			dl.AddRectFilled(imgui.Vec2{X: x, Y: pos.Y}, imgui.Vec2{X: x + bw, Y: pos.Y + cabTitleH}, hover.u32(1))
		}
		return hit
	}
	x := pos.X + size.X - bw
	closed = button("##close", x, rgb8{196, 43, 28})
	dl.AddLineV(imgui.Vec2{X: x + 10, Y: mid - 5}, imgui.Vec2{X: x + 20, Y: mid + 5}, white, 1.2)
	dl.AddLineV(imgui.Vec2{X: x + 20, Y: mid - 5}, imgui.Vec2{X: x + 10, Y: mid + 5}, white, 1.2)
	x -= bw
	full = button("##full", x, rgb8{60, 60, 60})
	dl.AddRectV(imgui.Vec2{X: x + 10, Y: mid - 5}, imgui.Vec2{X: x + 20, Y: mid + 5}, white, 0, 0, 1)
	mouse := imgui.MousePos()
	if imgui.IsWindowHovered() && imgui.IsMouseDoubleClicked(0) && mouse.Y >= pos.Y && mouse.Y < pos.Y+cabTitleH && mouse.X < x {
		full = true
	}
	return full, closed
}

// tabRows divides tabs over as many rows as they need, as CRC does in a
// narrow window (Sam, 1-1). It returns where each goes: its row and how far
// along it.
func tabRows(widths []float32, width float32) (at [][2]float32, rows int) {
	x, row := float32(0), 0
	for _, w := range widths {
		if x > 0 && x+w > width {
			x, row = 0, row+1
		}
		at = append(at, [2]float32{float32(row), x})
		x += w
	}
	return at, row + 1
}

// tabs draws the tabs of a box with more than one display, and returns their
// height.
func (dd *displayDraw) tabs(s *cabScreen, b *cabBox, dl *imgui.DrawList, at imgui.Vec2, width float32) float32 {
	d := dd.d
	all := d.tabsOf(b)
	closes := func(i int) bool { return i < len(b.tabs) } // not one from another monitor
	var widths []float32
	for i, t := range all {
		widths = append(widths, float32(int(imgui.CalcTextSize(t.title()).X+util.Select(closes(i), float32(42), 23))))
	}
	places, rows := tabRows(widths, width)
	height := float32(rows * cabTabH)
	line := rgb8{51, 51, 51}.u32(1)
	dl.AddRectFilled(at, imgui.Vec2{X: at.X + width, Y: at.Y + height}, rgb8{0, 0, 0}.u32(1))
	for row := range rows {
		y := at.Y + float32((row+1)*cabTabH)
		dl.AddRectFilled(imgui.Vec2{X: at.X, Y: y - 1}, imgui.Vec2{X: at.X + width, Y: y}, line)
	}
	closing := -1
	for i, t := range all {
		x, y, tw := at.X+places[i][1], at.Y+places[i][0]*cabTabH, widths[i]
		imgui.PushIDInt(int32(i))
		imgui.SetCursorScreenPos(imgui.Vec2{X: x, Y: y})
		imgui.InvisibleButton("##tab", imgui.Vec2{X: tw - util.Select(closes(i), float32(22), 0), Y: cabTabH})
		if imgui.IsItemActivated() && dd.live {
			b.active = i
			if !isSmallDisplay(t.mode) {
				d.focus, d.focusBox = t, b
			}
		}
		hot := imgui.IsItemHovered()
		hotX := false
		if closes(i) {
			imgui.SetCursorScreenPos(imgui.Vec2{X: x + tw - 22, Y: y})
			if imgui.InvisibleButton("##x", imgui.Vec2{X: 21, Y: cabTabH}) && dd.live {
				closing = i
			}
			hotX = imgui.IsItemHovered()
		}
		imgui.PopID()

		text, cross := rgb8{128, 128, 128}, rgb8{128, 128, 128}
		if i == b.active {
			text = rgb8{255, 255, 255}
		} else if hot || hotX {
			text = rgb8{215, 215, 215}
		}
		if hotX {
			cross = rgb8{255, 255, 255}
		}
		dl.AddRectFilled(imgui.Vec2{X: x + tw - 1, Y: y}, imgui.Vec2{X: x + tw, Y: y + cabTabH}, line)
		dl.AddTextVec2(imgui.Vec2{X: x + 11, Y: y + 4}, text.u32(1), t.title())
		if closes(i) {
			mx, my := float32(int(x+tw-14)), float32(int(y+cabTabH/2))
			dl.AddLineV(imgui.Vec2{X: mx - 3, Y: my - 3}, imgui.Vec2{X: mx + 4, Y: my + 4}, cross.u32(1), 1)
			dl.AddLineV(imgui.Vec2{X: mx + 3, Y: my - 3}, imgui.Vec2{X: mx - 4, Y: my + 4}, cross.u32(1), 1)
		}
	}
	if closing >= 0 {
		d.closeTab(s, b, closing)
	}
	return height
}

// drawSTARS draws the radar scope in a tab.
func (d *cabDisplays) drawSTARS(p platform.Platform, r renderer.Renderer, c *client.ControlClient, sc scope.Scope, dl *imgui.DrawList,
	p0, p1 imgui.Vec2, hovered, focused bool, events []sim.Event, lg *log.Logger) renderer.Stats {
	copier, ok := r.(renderer.KeyUpFramebufferCopier)
	if !ok || d.drew {
		return renderer.Stats{}
	}
	// It is drawn in KeyUp's main window first, or offscreen where it is
	// larger than that.
	disp := p.DisplaySize()
	size := [2]float32{float32(int(p1.X - p0.X)), float32(int(p1.Y - p0.Y))}
	if disp[0] < 1 || disp[1] < 1 {
		return renderer.Stats{} // minimized
	}
	scale := p.FramebufferSize()[1] / disp[1]
	offscreen := (size[0] > disp[0] || size[1] > disp[1]) && copier.KeyUpBeginOffscreen(int(size[0]*scale), int(size[1]*scale))
	if !offscreen {
		size = [2]float32{min(size[0], float32(int(disp[0]))), min(size[1], float32(int(disp[1])))}
	}
	if size[0] < 10 || size[1] < 10 {
		return renderer.Stats{}
	}
	d.drew, d.starsSz = true, size
	stats := scope.KeyUpDrawPane(sc, p, r, c, scope.KeyUpPane{Origin: [2]float32{p0.X, p0.Y}, Size: size, Hovered: hovered, Focused: focused}, events, lg)
	if offscreen {
		d.starsTex = copier.KeyUpEndOffscreen(d.starsTex)
	} else {
		d.starsTex = copier.KeyUpCopyFramebuffer(d.starsTex, int(size[0]*scale), int(size[1]*scale))
	}
	clearFramebuffer(r, lg)
	dl.AddImageV(*imgui.NewTextureRefTextureID(imgui.TextureID(d.starsTex)), p0, imgui.Vec2{X: p0.X + size[0], Y: p0.Y + size[1]},
		imgui.Vec2{X: 0, Y: 1}, imgui.Vec2{X: 1, Y: 0}, 0xffffffff)
	return stats
}

///////////////////////////////////////////////////////////////////////////
// The small windows

// keyUpDocked reports whether a small window is in a box.
func keyUpDocked(mode string) bool {
	if keyUpCab == nil {
		return false
	}
	_, ok := keyUpCab.docks[mode]
	return ok
}

// keyUpBeginDock starts a small window in its box. It returns false if
// another tab is in front of it; keyUpEndDock is only for when it is not.
func keyUpBeginDock(mode string) bool {
	dk := keyUpCab.docks[mode]
	if !dk.visible {
		return false
	}
	pushDisplayStyle()
	imgui.BeginV(dk.window, nil, 0) // goes on with the window the box is in
	popDisplayStyle()
	imgui.SetCursorScreenPos(dk.p0)
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.Vec2{X: 10, Y: 8})
	imgui.PushStyleVarFloat(imgui.StyleVarChildRounding, 0)
	imgui.PushStyleColorVec4(imgui.ColChildBg, imgui.Vec4{X: 0.02, Y: 0.024, Z: 0.027, W: 1})
	imgui.BeginChildStrV("##dock"+mode, imgui.Vec2{X: dk.p1.X - dk.p0.X, Y: dk.p1.Y - dk.p0.Y}, imgui.ChildFlagsAlwaysUseWindowPadding, 0)
	imgui.PopStyleColor()
	imgui.PopStyleVarV(2)
	if !dk.tabbed {
		imgui.PushStyleColorVec4(imgui.ColText, keyUpLabel)
		imgui.TextUnformatted(mode)
		imgui.PopStyleColor()
	}
	return true
}

func keyUpEndDock() {
	imgui.EndChild()
	imgui.End()
}

// keyUpCabWindowPos is where a small window goes the first time: along the
// bottom, out of the way of each other.
func keyUpCabWindowPos(x, y float32) {
	vp := imgui.MainViewport()
	at, size := vp.WorkPos(), vp.WorkSize()
	if x < 0 {
		x += size.X
	}
	imgui.SetNextWindowPosV(imgui.Vec2{X: at.X + x, Y: at.Y + max(size.Y-y, 0)}, imgui.CondFirstUseEver, imgui.Vec2{})
}
