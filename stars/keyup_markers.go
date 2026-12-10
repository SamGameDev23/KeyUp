// stars/keyup_markers.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package stars

// Scope markers, as CRC's dot commands (docs.virtualnas.net/crc/stars,
// "Scope Markers"): ".ff <fix>", ".marker <fix>" and ".markers <fix>
// <fix> ..." toggle a marker at a fix, NAVAID or airport; ".nomarkers"
// removes them all; ".find <fix>" shows one blinking for a few seconds.
// Markers are drawn at the Lists brightness, as in CRC:
// a small triangle for a fix, a small square for an airport, a small
// hexagon for a NAVAID, with the identifier beside it.

import (
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
)

type keyUpMarkerKind int

const (
	keyUpMarkerFix keyUpMarkerKind = iota
	keyUpMarkerNavaid
	keyUpMarkerAirport
)

type keyUpMarker struct {
	id   string
	kind keyUpMarkerKind
	loc  math.Point2LL
}

// keyUpMarkers are the markers shown, in the order they were asked for.
var keyUpMarkers []keyUpMarker

// keyUpFinds are the markers ".find" shows: they blink for
// keyUpFindDuration and go away. In CRC, ".find" points out an airport,
// NAVAID or fix on the scope (https://docs.virtualnas.net/crc/stars); that
// it blinks a few seconds is how Sam describes it.
var keyUpFinds []keyUpFind

type keyUpFind struct {
	keyUpMarker
	until time.Time
}

const keyUpFindDuration = 5 * time.Second

// keyUpLookupMarker finds what a marker identifier names: a NAVAID, a
// fix, or an airport by its ICAO or FAA identifier.
func keyUpLookupMarker(id string) (keyUpMarker, bool) {
	if db.DB == nil {
		return keyUpMarker{}, false
	}
	if n, ok := db.DB.Navaids[id]; ok {
		return keyUpMarker{id: id, kind: keyUpMarkerNavaid, loc: n.Location}, true
	}
	if f, ok := db.DB.Fixes[id]; ok {
		return keyUpMarker{id: id, kind: keyUpMarkerFix, loc: f.Location}, true
	}
	if ap, ok := db.DB.LookupICAOAirport(av.ICAOAirportCode(id)); ok {
		return keyUpMarker{id: id, kind: keyUpMarkerAirport, loc: ap.Location}, true
	}
	if ap, ok := db.DB.LookupFAAAirport(av.FAAAirportCode(id)); ok {
		return keyUpMarker{id: id, kind: keyUpMarkerAirport, loc: ap.Location}, true
	}
	return keyUpMarker{}, false
}

// keyUpMarkerCommand runs a marker dot command typed in the preview area.
// It reports whether the input was one; err is set for an unknown fix.
func keyUpMarkerCommand(input string) (bool, error) {
	fields := strings.Fields(strings.ToUpper(strings.TrimSpace(input)))
	if len(fields) == 0 || !strings.HasPrefix(fields[0], ".") {
		return false, nil
	}
	switch fields[0] {
	case ".NOMARKERS":
		keyUpMarkers = nil
		return true, nil
	case ".FIND":
		if len(fields) != 2 {
			return true, ErrCommandFormat
		}
		m, ok := keyUpLookupMarker(fields[1])
		if !ok {
			return true, ErrIllegalFix
		}
		keyUpFinds = append(keyUpFinds, keyUpFind{keyUpMarker: m, until: time.Now().Add(keyUpFindDuration)})
		return true, nil
	case ".FF", ".MARKER", ".MARKERS":
	default:
		return false, nil
	}
	if len(fields) < 2 {
		return true, ErrCommandFormat
	}
	// Check them all first: nothing changes for a mistyped one.
	var found []keyUpMarker
	for _, id := range fields[1:] {
		m, ok := keyUpLookupMarker(id)
		if !ok {
			return true, ErrIllegalFix
		}
		found = append(found, m)
	}
	for _, m := range found {
		if i := slices.IndexFunc(keyUpMarkers, func(k keyUpMarker) bool { return k.id == m.id }); i >= 0 {
			keyUpMarkers = slices.Delete(keyUpMarkers, i, i+1)
		} else {
			keyUpMarkers = append(keyUpMarkers, m)
		}
	}
	return true, nil
}

// keyUpTryMarkerCommand runs the preview area's input as a marker dot
// command if it is one and no other command is being entered.
func (sp *Scope) keyUpTryMarkerCommand() (bool, error) {
	if sp.activeSpinner != nil || sp.commandMode != CommandModeNone {
		return false, nil
	}
	return keyUpMarkerCommand(sp.previewAreaInput)
}

// keyUpDrawMarkers draws the scope markers.
func (sp *Scope) keyUpDrawMarkers(ctx *scope.Context, transforms scope.Transformations, cb *renderer.CommandBuffer) {
	now := time.Now()
	keyUpFinds = slices.DeleteFunc(keyUpFinds, func(f keyUpFind) bool { return now.After(f.until) })
	markers := slices.Clone(keyUpMarkers)
	for _, f := range keyUpFinds {
		// On for half a second, off for half a second.
		if f.until.Sub(now)%time.Second >= time.Second/2 {
			markers = append(markers, f.keyUpMarker)
		}
	}
	if len(markers) == 0 {
		return
	}
	ps := sp.currentPrefs()
	if ps.Brightness.Lists == 0 {
		return
	}
	style := renderer.TextStyle{
		// Two sizes smaller than the data blocks: CRC's are small (Sam).
		Font:  sp.systemFont(ctx, max(ps.CharSize.Datablocks-2, 0)),
		Color: ps.Brightness.Lists.ScaleRGB(sp.Colors.List),
	}
	td := renderer.GetTextDrawBuilder()
	defer renderer.ReturnTextDrawBuilder(td)
	ld := renderer.GetLinesDrawBuilder()
	defer renderer.ReturnLinesDrawBuilder(ld)

	const r = 3 // the symbol's half size, in pixels
	for _, m := range markers {
		p := transforms.WindowFromLatLongP(m.loc)
		at := func(dx, dy float32) [2]float32 { return math.Add2f(p, [2]float32{dx, dy}) }
		switch m.kind {
		case keyUpMarkerFix:
			ld.AddLineLoop([][2]float32{at(0, r), at(r, -r), at(-r, -r)})
		case keyUpMarkerAirport:
			ld.AddLineLoop([][2]float32{at(-r, -r), at(r, -r), at(r, r), at(-r, r)})
		case keyUpMarkerNavaid:
			ld.AddLineLoop([][2]float32{at(-r, 0), at(-r/2, r), at(r/2, r), at(r, 0), at(r/2, -r), at(-r/2, -r)})
		}
		// The identifier to the right, centered on the symbol.
		td.AddText(m.id, at(r+2, float32(style.Font.Size)/2), style)
	}

	transforms.LoadWindowViewingMatrices(cb)
	cb.SetRGB(style.Color)
	ld.GenerateCommands(cb)
	td.GenerateCommands(cb)
}
