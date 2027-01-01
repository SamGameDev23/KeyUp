// sim/keyup_multi.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: several controllers in one sim (Sam, 1-1). Who works which
// position is settled in the lobby (server/keyup_lobby.go) and can change
// while the sim runs; each controller's own position is the highest one of
// theirs in the scenario's order.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mmp/vice/math"
)

// Order lists the positions of a consolidation from the highest down: each
// one followed by what is combined on it first.
func (pc PositionConsolidation) Order() []TCP {
	root, err := pc.RootPosition()
	if err != nil {
		return pc.AllPositions()
	}
	var out []TCP
	var walk func(p TCP)
	walk = func(p TCP) {
		if slices.Contains(out, p) {
			return
		}
		out = append(out, p)
		for _, c := range pc[p] {
			walk(c)
		}
	}
	walk(root)
	return out
}

// Under lists a position and everything that is combined on it, directly
// or not.
func (pc PositionConsolidation) Under(pos TCP) []TCP {
	out := []TCP{pos}
	for i := 0; i < len(out); i++ {
		for _, c := range pc[out[i]] {
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// Without is the consolidation with positions taken out of it.
func (pc PositionConsolidation) Without(gone []TCP) PositionConsolidation { return pc.without(gone) }

// KeyUpCabLayers are the local and the ground positions of a facility's
// tower cab, nil if KeyUp has none.
func KeyUpCabLayers(facility string) (locals, grounds []TCP) {
	if f := keyUpFacilities[facility]; f != nil && f.CabAreas != nil {
		return f.CabAreas.Locals, f.CabAreas.Grounds
	}
	return nil, nil
}

// KeyUpAssign gives each position to a workstation. Positions that are not
// in owners stay where they are.
func (s *Sim) KeyUpAssign(owners map[TCP]TCW) {
	at := make(map[TCW][]TCP)
	for _, pos := range s.ScenarioDefaultConsolidation.Order() {
		tcw, ok := owners[pos]
		if !ok {
			tcw = s.State.TCWForPosition(pos)
		}
		if _, ok := s.State.CurrentConsolidation[tcw]; !ok {
			s.lg.Errorf("%s: no such workstation", tcw)
			return
		}
		at[tcw] = append(at[tcw], pos)
	}
	for tcw, cons := range s.State.CurrentConsolidation {
		cons.PrimaryTCP, cons.SecondaryTCPs = "", nil
		for i, pos := range at[tcw] {
			if i == 0 {
				cons.PrimaryTCP = pos
			} else {
				cons.SecondaryTCPs = append(cons.SecondaryTCPs, SecondaryTCP{TCP: pos, Type: ConsolidationFull})
			}
		}
	}
	// The tracks go along with their position.
	own := func(fp *FlightPlan) {
		if fp == nil || !s.ScenarioDefaultConsolidation.IsHumanPosition(fp.TrackingController) {
			return
		}
		fp.OwningTCW = s.State.TCWForPosition(fp.TrackingController)
		if fp.HandoffController != "" && s.State.TCWControlsPosition(fp.OwningTCW, fp.HandoffController) {
			fp.HandoffController, fp.HandoffWasAutomatic = "", false
		}
	}
	for _, ac := range s.Aircraft {
		own(ac.FlightPlan)
	}
	for _, fp := range s.STARSComputer.FlightPlans {
		own(fp)
	}
	if s.KeyUpCab != nil {
		s.cabCover(s.KeyUpCab)
	}
	s.publish()
}

// KeyUpSetShared says that more than one controller works the sim: then it
// does not stop for a loss of separation (Sam, 1-1).
func (s *Sim) KeyUpSetShared(on bool) { s.KeyUpShared = on }

// keyUpLOSHint tells a controller about a loss of separation or a runway
// mistake without stopping the sim.
func (s *Sim) keyUpLOSHint(pos TCP, los KeyUpLOS) {
	if los.Title != "" {
		s.keyUpCoachHint(pos, fmt.Sprintf("%s and %s: %s. %s (%s)", los.A, los.B, strings.ToLower(los.Title[:1])+los.Title[1:], los.Detail, los.Rule))
		return
	}
	s.keyUpCoachHint(pos, fmt.Sprintf("%s and %s: loss of separation, %.1f NM and %.0f ft apart (%s, %s)", los.A, los.B, los.Dist,
		math.Round(los.Vert/100)*100, los.Required, los.Rule))
}

// KeyUpAlone has one controller work everything, at the workstation of the
// highest position.
func (s *Sim) KeyUpAlone() {
	if !s.KeyUpShared && s.KeyUpCab == nil {
		return
	}
	s.KeyUpShared = false
	root := TCW(s.ScenarioRootPosition())
	owners := make(map[TCP]TCW)
	for _, pos := range s.AllScenarioPositions() {
		owners[pos] = root
	}
	s.KeyUpAssign(owners)
}
