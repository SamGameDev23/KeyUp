// sim/keyup_cabai.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: the position in the tower cab that the controller did not take is
// worked by the sim: ground gives push and taxi and crosses runways when
// they are free; local departs, lands and sequences the VFR traffic.

import (
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/util"
)

// cabStandardVias are the ways ground usually taxis from a ramp to a runway,
// or, arriving, from a runway to a ramp, the best one first. The shortest way
// is always tried too.
func cabStandardVias(airport av.ICAOAirportCode, ramp, runway string, arriving bool) [][]string {
	if airport == "KBNA" {
		if !strings.Contains("BTCDS", ramp) {
			return nil
		}
		// The terminal: out on T2, T4 and T6, in on G4, so that they don't
		// meet. Between concourse C and the satellite out on Y and in on Z.
		past := strings.Contains("CD", ramp)
		if arriving {
			switch runway {
			case "20R", "2L":
				return cabWays(past, "Z", []string{"B", "L", "G4"}, []string{"B", "T1"})
			case "20L", "2R":
				return cabWays(past, "Z", []string{"H", "R", "L", "G4"}, []string{"H", "J", "T6"})
			case "20C", "2C":
				return cabWays(past, "Z", []string{"T4", "L", "G4"}, []string{"T5", "L", "G4"})
			}
			return nil
		}
		if past && runway == "20R" {
			return [][]string{{"Y", "T2", "B"}, {"T2", "B"}, {"T1", "B"}, {"T4", "L", "B"}}
		}
		switch runway {
		case "20R":
			return [][]string{{"T2", "B"}, {"T1", "B"}}
		case "20C":
			return [][]string{{"T4", "S7"}, {"T6", "L", "T5", "S7"}}
		case "2L":
			return [][]string{{"T2", "B"}, {"T4", "K", "B"}}
		case "2R", "20L":
			return [][]string{{"T6", "J", "H"}}
		}
		return nil
	}
	if airport != "KMEM" || arriving {
		return nil
	}
	// Memphis: Sam's MEM training scenarios, and for the ramps in the east
	// (1-1) the way around over Alpha: nothing for local to do. The last one
	// to 36C goes over 36R, which local has it cross itself.
	if strings.Contains("UCME", ramp) {
		var around [][]string
		switch runway {
		case "36L":
			around = [][]string{{"Y", "A", "C", "P", "N", "M1"}, {"Y", "A", "N", "M1"}}
		case "36C":
			around = [][]string{{"Y", "A", "C", "E", "J", "R"}, {"Y", "A", "C", "P", "J", "R"}}
		}
		if around != nil && ramp == "E" {
			// The FBO is at Alpha: from its north side without Yankee.
			around = append(around, around[0][1:], around[1][1:])
		}
		if around != nil {
			if runway == "36C" {
				around = append(around, []string{"Y", "R"})
			}
			return around
		}
	}
	switch ramp + ">" + runway {
	case "B>36C":
		return [][]string{{"J", "R"}}
	case "B>36L":
		return [][]string{{"N"}}
	case "E>36R":
		return [][]string{{"Y", "P"}}
	case "E>27":
		return [][]string{{"A", "A1"}}
	}
	return nil
}

// cabWays are ways as they are, or, for a ramp further on, first with one
// more taxiway at the end.
func cabWays(further bool, twy string, ways ...[]string) [][]string {
	if further {
		return append([][]string{append(slices.Clone(ways[0]), twy)}, ways...)
	}
	return ways
}

// cabWorkOther does what the controller of the other position would.
func (s *Sim) cabWorkOther(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	if c.SwitchTo != "" {
		return
	}
	switch pos := TCP(ac.ControllerFrequency); {
	case cab.isGround(pos):
		if !cab.UserGround {
			s.cabGroundAI(cab, sf, ac)
		}
	case cab.isLocal(pos):
		// A departure on its last piece of taxiway is ground's to sort out with
		// the others, though it is on the tower's frequency already.
		if !cab.UserGround && c.Phase == CabTaxi && c.Planned {
			s.cabPlanUpdate(cab, sf, ac)
		}
		if !cab.UserTower {
			s.cabTowerAI(cab, sf, ac)
		}
	}
}

func (s *Sim) cabGroundAI(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	now := s.State.SimTime
	stand := sf.stand(c.Stand)
	switch c.Phase {
	case CabParked:
		if now.Before(c.ReadyAt) || stand == nil || cab.UserGround || s.cabQueueFull() || s.cabHeldUp() >= 4 ||
			ac.FlightRules == av.FlightRulesVFR && s.cabVFRFull(ac) {
			return
		}
		if stand.Push {
			if !s.cabMayPush(cab, sf, ac) {
				return
			}
			s.cabTransponderOn(ac)
			s.cabStartPush(cab, sf, ac)
			return
		}
		s.cabAITaxi(cab, sf, ac, stand)

	case CabPushed:
		if !now.Before(c.ReadyAt.Add(12 * time.Second)) {
			s.cabAITaxi(cab, sf, ac, stand)
		}

	case CabTaxi, CabTaxiIn:
		if c.Partial {
			// Local sent it over on its way: from here to the stand. On
			// local's own taxiway it first goes to where ground begins
			// (Sam, 1-1: not back over 36C).
			if z := cab.at().LocalTaxi; z != nil && z.In(c.P) && c.HoldTwy != "" && c.HoldTwyD >= 0 && c.HoldTwyD-c.S-c.Half > 250 {
				return
			}
			if now.Before(c.PlanAt) {
				return
			}
			c.PlanAt = now.Add(5 * time.Second)
			old, oldS := c.Path, c.S
			phase := c.Phase
			c.Path, c.S, c.Phase = nil, 0, CabClear // from where it is, as after landing
			ok := s.cabPlanStand(cab, sf, ac, c.P, c.Hdg, cabStopFeet(c))
			if c.Phase = phase; ok {
				c.Path, c.S, c.Next, c.Partial, c.HoldTwy = c.Next, 0, nil, false, ""
			} else {
				c.Path, c.S = old, oldS
			}
			return
		}
		s.cabPlanUpdate(cab, sf, ac)
		if s.cabUntangle(cab, sf, ac) {
			return
		}
		h, last, ok := c.nextHold(sf)
		if ok && last && c.Phase == CabTaxi && h.D-c.S-c.Half < 1700 && (c.V > 1 || c.Blocked > 3) {
			s.cabToTower(cab, sf, ac) // the last piece: the tower can have it
			return
		}
		if !ok || last || c.crossingCleared(h.Runway) || h.D-c.S > 700 {
			return
		}
		if c.Planned {
			// Only if it can go all the way across.
			if stop, by := s.cabPlanStop(sf, ac); stop < h.D {
				c.Held, c.BlockedBy = c.Held+1, by
				return
			}
			c.Held = 0
		}
		if c.Phase == CabTaxi && s.cabIntoLocalTaxi(cab, sf, c, h) {
			if h.D-c.S-c.Half < 150 {
				s.cabSwitch(ac, cab.local(cab.runwayName(sf, h.Runway)))
			}
			return
		}
		s.cabGroundCrosses(cab, sf, ac, h)

	case CabHoldShort:
		if now.Sub(c.Since) > 4*time.Second && c.SwitchTo == "" {
			s.cabToTower(cab, sf, ac)
		}

	case CabClear:
		if now.Sub(c.Since) < 9*time.Second || c.Path != nil && c.Path.length()-c.S > 3 {
			return
		}
		if c.Planned && c.Next != nil {
			c.Path, c.S, c.Next = c.Next, 0, nil
			c.setPhase(CabTaxiIn, now)
		} else if !now.Before(c.PlanAt) {
			c.PlanAt = now.Add(8 * time.Second)
			c.Path = nil
			if s.cabPlanStand(cab, sf, ac, c.P, c.Hdg, 0) {
				c.Path, c.S, c.Next = c.Next, 0, nil
				c.setPhase(CabTaxiIn, now)
			}
		}
	}
}

// cabToTower sends a departure to the tower. With five in line for the
// runway already it only monitors it (Sam, 1-1).
func (s *Sim) cabToTower(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	if s.cabInLine(sf, ac) >= 5 {
		ac.Cab.Told["MONITOR"] = s.State.SimTime
	}
	s.cabSwitch(ac, cab.local(ac.Cab.Runway))
}

// cabIntoLocalTaxi reports whether a crossing brings an aircraft on to the
// taxiway that is local's.
func (s *Sim) cabIntoLocalTaxi(cab *KeyUpCab, sf *Surface, c *KeyUpCabAC, h PathHold) bool {
	z := cab.at().LocalTaxi
	if z == nil || c.Path == nil {
		return false
	}
	for d := sf.cabFarSide(c.Path, h); d < h.D+900 && d < c.Path.length(); d += 50 {
		if p, _ := c.Path.at(d); z.In(p) && !sf.onRunway(p) {
			return !z.In(c.P)
		}
	}
	return false
}

// cabTowerTaxi is the sim's local with an aircraft that taxis on its
// frequency: it crosses the runways when they are free, and sends an arrival
// to ground once it is clear of them or nearly at the taxiway where ground
// begins.
func (s *Sim) cabTowerTaxi(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	if h, last, ok := c.nextHold(sf); ok && !last && !c.crossingCleared(h.Runway) {
		if h.D-c.S-c.Half > 120 {
			return
		}
		if c.Planned {
			if stop, _ := s.cabPlanStop(sf, ac); stop < h.D {
				return // not all the way across yet
			}
		}
		if !cab.cabReserved(h.Runway, s.State.SimTime) && s.cabRunwayFree(sf, h.Runway, 2.8, ac) {
			c.Cross = append(c.Cross, h.Runway)
		}
		return
	}
	if c.Partial && c.HoldTwy != "" && (c.HoldTwyD-c.S < 900 || c.V < 1) {
		s.cabSwitch(ac, cab.ground(c.P))
	}
}

// cabUntangle takes an aircraft away that stood still behind another for
// most of half an hour. With the plans of keyup_cabplan.go that does not
// happen; it is there so that the field never stays jammed.
func (s *Sim) cabUntangle(cab *KeyUpCab, sf *Surface, ac *Aircraft) bool {
	if ac.Cab.Blocked < 1500 {
		return false
	}
	cab.Counts.Removed++
	s.cabRemove(ac, DeleteCulled)
	return true
}

func (s *Sim) cabAITaxi(cab *KeyUpCab, sf *Surface, ac *Aircraft, stand *SurfaceStand) {
	c := ac.Cab
	now := s.State.SimTime
	if isHelicopter(ac) {
		s.cabTransponderOn(ac)
		s.setControllerFrequency(ac, ControlPosition(cab.local(c.Runway)))
		return
	}
	if !c.Planned || c.Next == nil {
		if now.Before(c.PlanAt) {
			return
		}
		c.PlanAt = now.Add(time.Duration(6+s.Rand.Intn(5)) * time.Second)
		if c.Phase == CabParked && !s.cabRoomOnTaxiways(ac) || !s.cabPlanRunway(cab, sf, ac, c.P, c.Hdg, true) {
			return
		}
	}
	s.cabTransponderOn(ac)
	cab.StandFree[c.Stand] = now.Add(2 * time.Minute)
	c.Path, c.S, c.Next = c.Next, 0, nil
	c.Cross = nil
	c.setPhase(CabTaxi, now)
}

// cabVFRRunway is the runway VFR traffic gets by default.
func (s *Sim) cabVFRRunway(cab *KeyUpCab, ac *Aircraft) string {
	c := ac.Cab
	return cab.at().VFRRunway(cab.North, c.P, !c.onSurface(), c.Air.Laps > 0)
}

// rightTraffic reports whether a runway has right traffic.
func (cab *KeyUpCab) rightTraffic(rwy string) bool {
	return slices.Contains(cab.at().RightTraffic, rwy)
}

// cabRunwayFree reports whether a runway can be crossed or used: nobody on
// it, or about to go, and nobody landing within miles of it.
func (s *Sim) cabRunwayFree(sf *Surface, strip string, miles float32, me *Aircraft) bool {
	for _, o := range s.cabOnRunway(sf, strip) {
		if o != me && o.Cab.Phase != CabTaxi && o.Cab.Phase != CabTaxiIn {
			return false
		}
	}
	for _, o := range s.Aircraft {
		if o == me || o.Cab == nil || sf.StripOf(o.Cab.Runway) != strip {
			continue
		}
		oc := o.Cab
		if oc.Phase == CabFinal && oc.D < miles && oc.D > -0.3 {
			return false
		}
		if oc.Phase == CabHoldShort && oc.Takeoff || oc.Phase == CabLineUp {
			return false
		}
	}
	for _, o := range s.Aircraft {
		if o == me || o.Cab == nil {
			continue
		}
		oc := o.Cab
		// One that local has cross it.
		if (oc.Phase == CabTaxi || oc.Phase == CabTaxiIn) && slices.Contains(oc.Cross, strip) && s.KeyUpCab.isLocal(TCP(o.ControllerFrequency)) {
			if slices.ContainsFunc(oc.pathHolds(), func(h PathHold) bool {
				return h.Runway == strip && h.D-oc.S-oc.Half < 400 && oc.S-h.D < 700
			}) {
				return false
			}
		}
		if sf.StripOf(oc.Runway) != strip {
			continue
		}
		if oc.Phase == CabVFR && (oc.Air.Leg == LegFinal || oc.Air.Leg == LegBase) && oc.P.sub(cabThreshold(sf, oc.Runway)).len() < miles*0.6*feetPerNM {
			return false
		}
	}
	return true
}

// cabNextArrival is how far out the next arrival for a strip is, nm.
func (s *Sim) cabNextArrival(sf *Surface, strip string) float32 {
	d := float32(99)
	for _, o := range s.Aircraft {
		if o.Cab == nil || sf.StripOf(o.Cab.Runway) != strip {
			continue
		}
		if o.Cab.Phase == CabFinal && o.Cab.D > 0 {
			d = min(d, o.Cab.D)
		} else if o.Cab.Phase == CabVFR && (o.Cab.Air.Leg == LegFinal || o.Cab.Air.Leg == LegBase) {
			d = min(d, o.Cab.P.dist(cabThreshold(sf, o.Cab.Runway))/feetPerNM)
		}
	}
	return d
}

// cabDirection is the direction a runway is used in.
func (s *Sim) cabDirection(sf *Surface, rwy string) FeetPt {
	_, thr, far, ok := sf.RunwayEnd(rwy)
	if !ok {
		return FeetPt{0, 1}
	}
	return far.sub(thr).scale(1 / far.dist(thr))
}

func cabThreshold(sf *Surface, rwy string) FeetPt {
	_, thr, _, _ := sf.RunwayEnd(rwy)
	return thr
}

func (s *Sim) cabTowerAI(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	a := &c.Air
	now := s.State.SimTime
	strip, crossing := sf.StripOf(c.Runway), cab.crossing(sf, c.Runway)
	switch c.Phase {
	case CabParked:
		if isHelicopter(ac) && now.Sub(c.Since) > 20*time.Second && !now.Before(c.ReadyAt) {
			s.cabHeliLeaves(cab, ac)
			a.OnWay = true
		}

	case CabHoldShort, CabLinedUp:
		if c.Takeoff || now.Sub(c.Since) < 5*time.Second || cab.cabReserved(strip, now) ||
			c.Phase == CabHoldShort && !s.cabMayLineUp(ac) {
			return
		}
		// The longest waiting one goes first; someone lined up already goes
		// before everybody.
		for _, o := range s.Aircraft {
			if o != ac && o.Cab != nil && sf.StripOf(o.Cab.Runway) == strip {
				if o.Cab.Phase == CabLinedUp || o.Cab.Phase == CabLineUp || o.Cab.Phase == CabRoll ||
					c.Phase == CabHoldShort && o.Cab.Phase == CabHoldShort && cab.isLocal(TCP(o.ControllerFrequency)) && o.Cab.Since.Before(c.Since) && s.cabMayLineUp(o) {
					return
				}
			}
		}
		if c.Phase == CabHoldShort && !c.LUAW {
			// On to the runway behind the one that lands or departs.
			on := s.cabOnRunway(sf, strip)
			behind := len(on) == 1 && (on[0].Cab.Phase == CabRollout || on[0].Cab.Phase == CabRoll) &&
				on[0].Cab.P.sub(c.P).dot(s.cabDirection(sf, c.Runway)) > 3000 && s.cabNextArrival(sf, strip) > 4.5 &&
				s.cabDepartureWait(cab, sf, ac) < 25*time.Second && cab.cabReleased(ac) &&
				(crossing == "" || s.cabRunwayFree(sf, crossing, 6, ac))
			if behind {
				c.LUAW = true
				return
			}
		}
		if crossing == "" && !s.cabClearOfCrossing(cab, sf, c.Runway) {
			return
		}
		if !s.cabRunwayFree(sf, strip, util.Select(c.Phase == CabLinedUp, float32(2.2), 3.5), ac) || crossing != "" && !s.cabRunwayFree(sf, crossing, 2, ac) {
			return
		}
		if s.cabDepartureWait(cab, sf, ac) > 0 || !cab.cabReleased(ac) {
			return
		}
		if ac.FlightRules == av.FlightRulesVFR {
			a.OnWay = true
		}
		c.Takeoff = true
		if c.Phase == CabLinedUp {
			c.setPhase(CabRoll, now)
		}

	case CabFinal:
		if s.cabConverging(cab, sf, ac) {
			return
		}
		// Cleared once it is the next one.
		if c.Land == "" && c.D < 5 {
			for _, o := range s.Aircraft {
				if o == ac || o.Cab == nil || o.Cab.Runway != c.Runway {
					continue
				}
				if o.Cab.Phase == CabFinal && o.Cab.D < c.D {
					return
				}
				// No landing clearance with one in position, without the
				// safety logic of an ASDE-X (7110.65 3-9-4).
				if sf.SAID && (o.Cab.Phase == CabLineUp || o.Cab.Phase == CabLinedUp) {
					return
				}
			}
			c.Land = "LAND"
		}

	case CabTaxi, CabTaxiIn:
		s.cabTowerTaxi(cab, sf, ac)

	case CabClear:
		if now.Sub(c.Since) < 6*time.Second {
			return
		}
		if z := cab.at().LocalTaxi; z != nil && z.In(c.P) && cab.UserGround {
			// Its own piece of taxiway: across the next runway, or, when that
			// takes long, along it to where ground begins.
			strip := sf.StripOf(z.Across)
			if !cab.cabReserved(strip, now) && s.cabRunwayFree(sf, strip, 2.8, ac) && s.cabRouteAcross(cab, sf, ac, strip, "") {
				c.Cross = []string{strip}
				c.setPhase(CabTaxiIn, now)
				c.SwitchTo, c.SwitchAt = cab.ground(c.Path.Pts[len(c.Path.Pts)-1]), now // once it is across
				return
			}
			if now.Sub(c.Since) < 60*time.Second {
				return
			}
			if s.cabRoutePartial(cab, sf, ac, []string{z.Name}, z.Short) {
				c.HoldTwy = z.Short
				c.setPhase(CabTaxiIn, now)
				return
			}
		}
		s.cabSwitch(ac, cab.ground(c.P))

	case CabGoAround:
		if now.Sub(c.Since) > 60*time.Second {
			c.SwitchTo, c.SwitchAt = "DEP", now
		}

	case CabVFR:
		s.cabTowerVFR(cab, sf, ac)
	}
	if c.Phase == CabClimb && ac.Altitude() > sf.Elevation+900 && !c.told("CTC") {
		c.Told["CTC"] = now
		c.SwitchTo, c.SwitchAt = "DEP", now.Add(3*time.Second)
	}
}

// cabClearOfCrossing reports whether nobody who takes off from, or is about
// to land on, the parallels would meet a departure on the crossing runway.
func (s *Sim) cabClearOfCrossing(cab *KeyUpCab, sf *Surface, rwy string) bool {
	a := cab.at()
	if sf.StripOf(rwy) != sf.StripOf(a.Crossing) {
		return true
	}
	for _, o := range s.Aircraft {
		c := o.Cab
		if c == nil || !slices.Contains(a.CrossedBy, c.Runway) && !slices.Contains(a.InUse[cab.flow()], c.Runway) || sf.StripOf(c.Runway) == sf.StripOf(rwy) {
			continue
		}
		switch c.Phase {
		case CabRoll, CabLineUp:
			return false
		case CabLinedUp:
			if c.Takeoff {
				return false
			}
		case CabClimb, CabGoAround:
			if c.P.len() < 3*feetPerNM {
				return false
			}
		case CabFinal:
			if c.D < 1.5 {
				return false // it might go around
			}
		}
	}
	return true
}

// cabConverging sends one around of two that would get to the runway
// together: the VFR aircraft, unless it is nearly there.
func (s *Sim) cabConverging(cab *KeyUpCab, sf *Surface, ac *Aircraft) bool {
	c := ac.Cab
	thr := cabThreshold(sf, c.Runway)
	mine := c.D * 3600 / max(c.V*0.9, 110)
	if mine > 90 || c.D < 0.5 {
		return false
	}
	for _, o := range util.SortedMap(s.Aircraft) {
		if o == ac || o.Cab == nil || o.Cab.Phase != CabVFR || o.Cab.Runway != c.Runway || o.Cab.Air.Leg != LegFinal && o.Cab.Air.Leg != LegBase {
			continue
		}
		d := o.Cab.P.dist(thr)
		theirs := d / (max(o.Cab.V, 50) * fpsPerKnot)
		if gap := mine - theirs; gap > 32 || gap < -32 {
			continue
		}
		if d > 1.3*feetPerNM {
			s.cabGoAround(cab, sf, o, "TWR")
			return false
		}
		if mine > theirs {
			s.cabGoAround(cab, sf, ac, "TWR")
			return true
		}
	}
	return false
}

// cabPatternBusy reports whether another VFR aircraft for the runway is in
// the pattern or on its way there, and not on its base leg yet.
func (s *Sim) cabPatternBusy(ac *Aircraft, runway string) bool {
	for _, o := range s.Aircraft {
		if o == ac || o.Cab == nil || o.Cab.Phase != CabVFR || o.Cab.Runway != runway {
			continue
		}
		switch a := &o.Cab.Air; a.Leg {
		case LegEntry, LegCrosswind, LegDownwind:
			return true
		case LegUpwind:
			if (a.Laps > 0 || o.IsArrival()) && ac.Cab.Air.Leg != LegUpwind {
				return true
			}
		}
	}
	return false
}

// cabRoomToCircle reports whether nobody is in the way of a 360 around a
// place.
func (s *Sim) cabRoomToCircle(ac *Aircraft, around FeetPt) bool {
	for _, o := range s.Aircraft {
		if o != ac && o.Cab != nil && !o.Cab.onSurface() && o.Cab.Phase != CabFinal && o.Cab.P.dist(around) < 5500 && cabAbs(o.Cab.Alt-ac.Cab.Alt) < 600 {
			return false
		}
	}
	return true
}

func (s *Sim) cabTowerVFR(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	a := &c.Air
	now := s.State.SimTime
	// Two close together in the pattern: one of them, and always the same
	// one, stays 500 feet above the other.
	around := func(x *KeyUpCabAC) bool {
		switch x.Air.Leg {
		case LegEntry, LegUpwind, LegCrosswind, LegDownwind:
			return true
		}
		return false
	}
	if around(c) && c.Runway != "" {
		a.Alt = 0
		for _, o := range s.Aircraft {
			if o != ac && o.Cab != nil && o.Cab.Phase == CabVFR && around(o.Cab) && o.ADSBCallsign < ac.ADSBCallsign && o.Cab.P.dist(c.P) < 1.7*feetPerNM {
				if pt, ok := s.cabPatternFor(sf, ac); ok {
					a.Alt = pt.alt + 500
				}
			}
		}
	}
	switch a.Leg {
	case LegInbound, LegOutside:
		if !a.Transit && !isHelicopter(ac) && s.cabPatternBusy(ac, s.cabVFRRunway(cab, ac)) {
			return // it waits outside until the one before it is on its way in
		}
		if c.P.len() < 11*feetPerNM && !a.Bravo {
			if a.Leg == LegInbound && c.told("SEEN") && now.Sub(c.Told["SEEN"]) > 15*time.Second || a.Leg == LegOutside {
				a.Bravo = true
				s.cabVFRPlan(ac, util.Select(a.Transit, av.FlightTypeOverflight, av.FlightTypeArrival))
				if a.Transit {
					return
				}
				if isHelicopter(ac) {
					s.cabInstruction(cab, sf, ac, "LAND", nil)
					return
				}
				c.Runway = s.cabVFRRunway(cab, ac)
				a.Right = cab.rightTraffic(c.Runway)
				a.Entry, a.Made = "DW", true
				if pt, ok := s.cabPatternFor(sf, ac); ok {
					if x, _ := pt.frame(c.P); x < -3*feetPerNM {
						a.Entry = "BASE"
					}
				}
			} else if !c.told("SEEN") {
				c.Told["SEEN"] = now
			}
		}

	case LegUpwind:
		if a.Laps == 0 && !ac.IsArrival() {
			a.OnWay = true
		} else {
			a.Made = true
			a.Right = cab.rightTraffic(c.Runway)
			if pt, ok := s.cabPatternFor(sf, ac); ok {
				x, _ := pt.frame(c.P)
				a.Extend = x < 3.5*feetPerNM && s.cabPatternBusy(ac, c.Runway)
			}
		}

	case LegDownwind:
		// Between the arrivals: behind the last one that would be on the
		// runway, or close to it, when this one gets there.
		pt, ok := s.cabPatternFor(sf, ac)
		if !ok {
			return
		}
		x, y := pt.frame(c.P)
		if x > pt.length*0.6 {
			return
		}
		way := cabAbs(y) + max(-x, pt.base) + max(x+pt.base, 0)
		mine := way / (max(c.V, 60) * 0.85 * fpsPerKnot)
		var ahead *Aircraft // that it has to wait for
		for _, cs := range util.SortedMapKeys(s.Aircraft) {
			o := s.Aircraft[cs]
			if o == ac || o.Cab == nil || o.Cab.Runway != c.Runway {
				continue
			}
			theirs := float32(-1)
			if o.Cab.Phase == CabFinal && o.Cab.D > 0.3 {
				theirs = o.Cab.D * 3600 / max(o.Cab.V, 110)
			} else if o.Cab.Phase == CabVFR && (o.Cab.Air.Leg == LegBase || o.Cab.Air.Leg == LegFinal) {
				theirs = o.Cab.P.dist(cabThreshold(sf, c.Runway)) / (max(o.Cab.V, 60) * fpsPerKnot)
			}
			if theirs < 0 || theirs < mine-75 || theirs > mine+50 {
				continue
			}
			if ahead == nil || o.Cab.P.dist(cabThreshold(sf, c.Runway)) > ahead.Cab.P.dist(cabThreshold(sf, c.Runway)) {
				ahead = o
			}
		}
		a.Extend, a.Follow = ahead != nil, ""
		// Somebody close in front of it on the same downwind.
		close := false
		for _, o := range s.Aircraft {
			if o == ac || o.Cab == nil || o.Cab.Phase != CabVFR || o.Cab.Air.Leg != LegDownwind || o.Cab.Runway != c.Runway || o.Cab.Air.Right != a.Right {
				continue
			}
			if ox, _ := pt.frame(o.Cab.P); ox < x && x-ox < 5500 || ox == x && o.ADSBCallsign < ac.ADSBCallsign {
				close = true
			}
		}
		if a.Circle != 0 || ahead == nil && !close || x < 0 && !close && x > -2000 && now.Sub(c.Told["ORBIT"]) < 20*time.Second {
			return
		}
		out := util.Select(a.Right, float32(1), -1)
		if x < -2*feetPerNM {
			// Rather than miles and miles of downwind and a final under the
			// arrivals it comes around again.
			a.Leg, a.Entry, a.Via, a.Extend = LegEntry, "DW", nil, false
		} else if s.cabRoomToCircle(ac, c.P.add(pt.n.scale(out*2000))) {
			// A 360 away from the runway.
			c.Told["ORBIT"] = now
			a.Circle = -360 * out
			if headingVec(c.Hdg-90).dot(pt.n)*out < 0 {
				a.Circle = 360 * out
			}
		}

	case LegBase, LegFinal:
		a.Alt = 0
		if c.Land == "" && c.P.dist(cabThreshold(sf, c.Runway)) < 2*feetPerNM {
			c.Land = util.Select(a.Laps > 0, "TNG", "LAND")
		}

	case LegOnCourse:
		if c.P.len() > 6*feetPerNM {
			s.setControllerFrequency(ac, "")
		}
	}
}
