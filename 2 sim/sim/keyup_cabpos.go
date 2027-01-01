// sim/keyup_cabpos.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: who works what in the tower cab (Sam, 1-1). The cab has local and
// ground positions, each with a part of the airport: at Memphis Local 1 has
// runway 18R/36L, Local 3 has 9/27 and Local 2 the rest (MEM ATCT SOP
// 4-2-1); Ground 3 has everything from taxiway A north, and south of it a
// line down through the middle of the terminal parts Ground 1 and Ground 2.
// A position that is not open is worked at the one it is combined on.
//
// Either the controllers work all of a layer (local, or ground) or the sim
// does; pilots talk to the position that works the part they are in, and
// that is their ControllerFrequency.

import (
	"slices"

	"github.com/mmp/vice/util"
)

// KeyUpCabAreas is how an airport's cab is split.
type KeyUpCabAreas struct {
	// Locals and Grounds are the positions of the layers, the one that
	// opens first in front.
	Locals, Grounds []TCP
	// LocalOf is the local of a runway, by either end; others are the
	// first local's.
	LocalOf map[string]TCP
	// GroundAt is the ground of a place on the field.
	GroundAt func(p FeetPt) TCP
	// On is the position each is combined on when it is closed.
	On map[TCP]TCP
}

var keyUpMEMAreas = KeyUpCabAreas{
	Locals:  []TCP{"2T", "1T", "3T"},
	Grounds: []TCP{"2G", "1G", "3G"},
	LocalOf: map[string]TCP{"36L": "1T", "18R": "1T", "27": "3T", "9": "3T"},
	GroundAt: func(p FeetPt) TCP {
		// Just south of taxiway A, and down through the terminal.
		if p[1] > 5225-(p[0]+2345)*(5225-4790)/(6367+2345) {
			return "3G"
		}
		return util.Select(p[0] < -1563+(5186-p[1])*(1563-1380)/(5186+9000), TCP("1G"), TCP("2G"))
	},
	On: map[TCP]TCP{"1T": "2T", "3T": "1T", "2G": "2T", "1G": "2G", "3G": "1G"},
}

// keyUpBNAAreas is Nashville (BNA ATCT/TRACON SOP 2-1-1 and appendix 5):
// Local 2 has 2R/20L, Local 1 the rest; there is one ground.
var keyUpBNAAreas = KeyUpCabAreas{
	Locals:  []TCP{"1T", "2T"},
	Grounds: []TCP{"1L"},
	LocalOf: map[string]TCP{"2R": "2T", "20L": "2T"},
	On:      map[TCP]TCP{"2T": "1T", "1L": "1T"},
}

// areas are the airport's.
func (cab *KeyUpCab) areas() *KeyUpCabAreas {
	if cab.a == nil {
		cab.a = &KeyUpCabAreas{Locals: []TCP{cab.TowerPos}, Grounds: []TCP{cab.GroundPos}}
		for _, f := range keyUpFacilities {
			if f.Main == cab.Airport && f.CabAreas != nil {
				cab.a = f.CabAreas
			}
		}
	}
	return cab.a
}

func (cab *KeyUpCab) isLocal(pos TCP) bool {
	return pos != "" && slices.Contains(cab.areas().Locals, pos)
}
func (cab *KeyUpCab) isGround(pos TCP) bool {
	return pos != "" && slices.Contains(cab.areas().Grounds, pos)
}

// isCabPos reports whether a position is in the cab.
func (cab *KeyUpCab) isCabPos(pos ControlPosition) bool {
	return cab.isLocal(TCP(pos)) || cab.isGround(TCP(pos))
}

// user reports whether a controller works the position.
func (cab *KeyUpCab) user(pos TCP) bool {
	return cab.UserTower && cab.isLocal(pos) || cab.UserGround && cab.isGround(pos)
}

// cabCover finds out who works each position.
func (s *Sim) cabCover(cab *KeyUpCab) {
	a := cab.areas()
	cover, owner := make(map[TCP]TCP), make(map[TCP]TCW)
	for _, layer := range [][]TCP{a.Locals, a.Grounds} {
		human := util.Select(cab.isLocal(layer[0]), cab.UserTower, cab.UserGround)
		at := make(map[TCW]TCP)
		for _, pos := range layer {
			tcw := TCW("")
			if human {
				tcw = s.State.TCWForPosition(ControlPosition(pos))
			}
			if _, ok := at[tcw]; !ok {
				at[tcw] = pos
			}
			cover[pos], owner[pos] = at[tcw], tcw
		}
	}
	cab.Cover, cab.Owner = cover, owner
}

// open is the position that works pos.
func (cab *KeyUpCab) open(pos TCP) TCP {
	if p, ok := cab.Cover[pos]; ok {
		return p
	}
	return pos
}

// local is the position that works a runway.
func (cab *KeyUpCab) local(runway string) TCP {
	a := cab.areas()
	for _, r := range splitRunways(runway) {
		if pos, ok := a.LocalOf[r]; ok {
			return cab.open(pos)
		}
	}
	return cab.open(a.Locals[0])
}

// ground is the position that works a place on the field.
func (cab *KeyUpCab) ground(p FeetPt) TCP {
	a := cab.areas()
	if a.GroundAt == nil {
		return cab.open(a.Grounds[0])
	}
	return cab.open(a.GroundAt(p))
}

func splitRunways(r string) []string {
	for i := range len(r) {
		if r[i] == '/' {
			return []string{r[:i], r[i+1:]}
		}
	}
	return []string{r}
}

// oneMind reports whether one controller works both positions: then there is
// nothing to coordinate and no frequency to change.
func (cab *KeyUpCab) oneMind(p, q TCP) bool {
	return p == q || cab.Owner[p] != "" && cab.Owner[p] == cab.Owner[q]
}

// posFor is the position to tell something about an aircraft: the one it
// talks to, or the one whose part of the field it is in.
func (cab *KeyUpCab) posFor(ac *Aircraft) TCP {
	if pos := TCP(ac.ControllerFrequency); cab.user(pos) {
		return pos
	}
	if c := ac.Cab; c != nil {
		if pos := cab.ground(c.P); c.onSurface() && cab.user(pos) {
			return pos
		}
		if pos := cab.local(c.Runway); cab.user(pos) {
			return pos
		}
	}
	return cab.userPos()
}

// userPos is the first position a controller works.
func (cab *KeyUpCab) userPos() TCP {
	a := cab.areas()
	return cab.open(util.Select(cab.UserTower, a.Locals[0], a.Grounds[0]))
}

// cabPosOf are the cab positions a controller has, as pilots know them: the
// open local and the open ground, "" for none.
func (cab *KeyUpCab) cabPosOf(tcw TCW) (local, ground TCP) {
	a := cab.areas()
	for _, p := range a.Locals {
		if local == "" && tcw != "" && cab.Owner[p] == tcw {
			local = cab.open(p)
		}
	}
	for _, p := range a.Grounds {
		if ground == "" && tcw != "" && cab.Owner[p] == tcw {
			ground = cab.open(p)
		}
	}
	return
}

// keyUpComputerWorks takes the positions that the sim works out of the
// scenario's consolidation, and reports whether what is left is a TRACON
// next to the tower cab of its main airport.
func keyUpComputerWorks(config *NewSimConfiguration) bool {
	f := keyUpFacilities[config.Facility]
	if config.ControllerConfiguration == nil || f == nil {
		return false
	}
	dc := config.ControllerConfiguration.DefaultConsolidation
	cab := false
	inCab := func(pos TCP) bool {
		return f.CabAreas != nil && (slices.Contains(f.CabAreas.Locals, pos) || slices.Contains(f.CabAreas.Grounds, pos))
	}
	for _, pos := range dc.AllPositions() {
		cab = cab || inCab(pos)
	}
	if len(config.KeyUpComputer) > 0 {
		cc := *config.ControllerConfiguration
		cc.DefaultConsolidation = dc.without(config.KeyUpComputer)
		config.ControllerConfiguration = &cc
		dc = cc.DefaultConsolidation
		config.VirtualControllers = slices.Clone(config.VirtualControllers)
		for _, pos := range config.KeyUpComputer {
			if !slices.Contains(config.VirtualControllers, pos) && !inCab(pos) {
				config.VirtualControllers = append(config.VirtualControllers, pos)
			}
		}
	}
	return cab && slices.ContainsFunc(dc.AllPositions(), func(pos TCP) bool { return !inCab(pos) })
}

// without is the tree with positions taken out; what was combined on one
// of them goes to the one above it, or, for the root, to the first one left.
func (pc PositionConsolidation) without(gone []TCP) PositionConsolidation {
	root, err := pc.RootPosition()
	if err != nil {
		return pc
	}
	out := make(PositionConsolidation)
	top := TCP("")
	var walk func(pos, above TCP)
	walk = func(pos, above TCP) {
		if !slices.Contains(gone, pos) {
			if _, ok := out[pos]; !ok {
				out[pos] = nil
			}
			if above != "" {
				out[above] = append(out[above], pos)
			} else if top == "" {
				top = pos
			} else {
				out[top] = append(out[top], pos)
			}
			above = pos
		}
		for _, child := range pc[pos] {
			walk(child, above)
		}
	}
	walk(root, "")
	return out
}

// KeyUpCabGroundAt is the ground position for a place on a facility's main
// airport, and KeyUpCabLocalOf the local position for a runway.
func KeyUpCabGroundAt(facility string, p FeetPt) TCP {
	f := keyUpFacilities[facility]
	if f == nil || f.CabAreas == nil {
		return ""
	}
	if f.CabAreas.GroundAt == nil {
		return f.CabAreas.Grounds[0]
	}
	return f.CabAreas.GroundAt(p)
}

func KeyUpCabLocalOf(facility, runway string) TCP {
	f := keyUpFacilities[facility]
	if f == nil || f.CabAreas == nil {
		return ""
	}
	if pos, ok := f.CabAreas.LocalOf[runway]; ok {
		return pos
	}
	return f.CabAreas.Locals[0]
}

// Centerline is a taxiway piece's line, end to end.
func (e *SurfaceEdge) Centerline() []FeetPt { return e.pts }
