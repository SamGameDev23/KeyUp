// sim/keyup_cabair.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: aircraft in the air near the airport in the tower cab: IFR
// arrivals on final, go-arounds, and VFR aircraft inbound, outbound and in
// the traffic pattern, with what a tower tells them (7110.65 3-8, 3-10):
// pattern entries, extended legs, short approaches, 360s, S-turns, and
// following other traffic.

import (
	"math"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	vmath "github.com/mmp/vice/math"
	"github.com/mmp/vice/util"
)

// CabLeg is what a VFR aircraft is flying.
type CabLeg int

const (
	LegInbound   CabLeg = iota // toward the airport
	LegOutside                 // waits outside the Class B
	LegEntry                   // on its way to the pattern
	LegUpwind                  // runway heading after takeoff
	LegCrosswind               //
	LegDownwind                //
	LegBase                    //
	LegFinal                   //
	LegTouch                   // on the runway in a touch-and-go
	LegOnCourse                // departing the area
	LegHeading                 // on an assigned heading
	LegHeliIn                  // a helicopter on its way to the ramp
	LegHeliOut                 // a helicopter leaving the ramp
)

// CabAir is the state of an aircraft in the air.
type CabAir struct {
	Leg       CabLeg
	Laps      int     // touch-and-goes it still wants
	Course    float32 // true course of a VFR departure
	CruiseAlt float32

	Bravo   bool   // cleared into the Class B
	Entry   string // DW, BASE, XW, STR
	Right   bool   // right traffic
	Made    bool   // told a pattern
	Extend  bool
	Short   bool
	TurnNow bool // told to turn its next leg now
	Circle  float32
	STurn   int
	Hdg     float32 // assigned, magnetic; 0 for none
	Turn    av.TurnDirection
	Alt     float32 // assigned
	Slow    bool
	Fast    bool
	Follow  av.ADSBCallsign
	Number  int
	Sight   bool // reports traffic in sight
	OnWay   bool // cleared on course
	Transit bool // only wants to go through the Class B
	Touch   int  // seconds on the runway
	Via     []FeetPt
	Report  string // where it was asked to report
	Ramp    bool   // a helicopter lands at the ramp
}

func (s *Sim) cabTrueToMag(h float32) float32 {
	return normHdg(float32(vmath.TrueToMagnetic(vmath.TrueHeading(h), s.State.MagneticVariation)))
}

func (s *Sim) cabMagToTrue(h float32) float32 {
	return normHdg(float32(vmath.MagneticToTrue(vmath.MagneticHeading(h), s.State.MagneticVariation)))
}

func cabCruise(perf av.AircraftPerformance) float32 {
	if perf.Category.CWT == "" && perf.Speed.CruiseTAS == 0 {
		return 100
	}
	return min(max(perf.Speed.CruiseTAS*0.85, 90), 160)
}

func isHelicopter(ac *Aircraft) bool {
	return db.DB.AircraftPerformance[ac.AircraftType].Engine.AircraftType == "H"
}

///////////////////////////////////////////////////////////////////////////
// IFR arrivals on final

const feetPerNM = 6076.12

// cabFinalSpeed is an arrival's speed d nm from the threshold.
func (s *Sim) cabFinalSpeed(ac *Aircraft, d float32) float32 {
	perf := db.DB.AircraftPerformance[ac.AircraftType]
	ref := max(perf.Speed.Landing, 60)
	top := float32(180)
	if perf.Engine.AircraftType != "J" {
		top = min(max(perf.Speed.CruiseTAS*0.8, ref+15), 160)
	}
	if ac.Cab != nil && ac.Cab.Air.Slow {
		return max(ref, min(top, ref+max(d-4, 0)*4))
	}
	switch {
	case d > 7:
		return max(top, ref)
	case d > 5:
		return max(min(top, 170), ref)
	case d > 3.5:
		return ref + (max(min(top, 170), ref)-ref)*(d-3.5)/1.5
	}
	return ref
}

func cabGlideAlt(sf *Surface, d float32) float32 {
	return sf.Elevation + 50 + max(d, 0)*318
}

func (s *Sim) cabPlaceFinal(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	rw, thr, far, ok := sf.RunwayEnd(c.Runway)
	if !ok {
		return
	}
	u := far.sub(thr).scale(1 / rw.length())
	n := FeetPt{u[1], -u[0]}
	c.P = thr.sub(u.scale(c.D * feetPerNM)).add(n.scale(c.Lat))
	c.Hdg = feetHeading(u)
	alt := min(cabGlideAlt(sf, c.D), 5000)
	if c.Level > 0 {
		alt = min(alt, c.Level)
	}
	alt += c.AltOff
	if c.D < 0 {
		alt = max(sf.Elevation, sf.Elevation+50+c.D*feetPerNM*0.05)
	}
	s.cabPlace(sf, ac, alt, c.V)
}

// cabFlyFinal flies an arrival down the final, or around.
func (s *Sim) cabFlyFinal(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	now := s.State.SimTime
	if c.Phase == CabGoAround && c.Flown {
		c.Alt, c.V, c.P = ac.Altitude(), ac.GS(), sf.ToFeet(ac.Position())
		c.Hdg = s.cabMagToTrue(float32(ac.Heading()))
		s.cabClimbing(cab, sf, ac)
		if !cab.isCabPos(ac.ControllerFrequency) && c.Alt > sf.Elevation+400 {
			ac.Cab = nil // the TRACON's again
		}
		return
	}
	if c.Phase == CabGoAround {
		s.cabFlyGoAround(cab, sf, ac)
		return
	}
	want := s.cabFinalSpeed(ac, c.D)
	if c.TopV > 0 {
		want = min(want, c.TopV)
	}
	if c.V > want {
		c.V = max(c.V-1.2, want)
	} else {
		c.V = min(c.V+1.2, want)
	}
	c.D -= c.V / 3600
	if c.Lat != 0 {
		// Sidestepping to a parallel runway.
		step := min(cabAbs(c.Lat), 90)
		c.Lat -= util.Select(c.Lat > 0, step, -step)
	}
	if c.AltOff != 0 {
		step := min(cabAbs(c.AltOff), 14)
		c.AltOff -= util.Select(c.AltOff > 0, step, -step)
	}
	s.cabPlaceFinal(cab, sf, ac)

	if c.D < 0.47 && c.Land == "" || // 200 feet: its decision altitude
		c.D < 0.33 && c.D > 0 && s.cabNotSafeToLand(sf, ac) {
		s.cabGoAround(cab, sf, ac, util.Select(c.Land == "", "", "TFC"))
		return
	}
	if c.D*feetPerNM < -1150 {
		c.V = max(c.V-6, 50)
		c.Alt = sf.Elevation
		c.Path, c.S = nil, 0
		c.setPhase(CabRollout, now)
		cab.Counts.Landed++
		if fp := ac.FlightPlan; fp != nil {
			// The track drops, as at touchdown on a real scope.
			fp = ac.DisassociateFlightPlan()
			fp.DeleteTime = now.Add(4 * 60e9)
			s.STARSComputer.FlightPlans = append(s.STARSComputer.FlightPlans, fp)
		}
	}
}

// cabNotSafeToLand reports whether the pilot sees that the runway is not
// clear: 7110.65 3-10-3, same runway separation.
func (s *Sim) cabNotSafeToLand(sf *Surface, ac *Aircraft) bool {
	c := ac.Cab
	rw, thr, far, ok := sf.RunwayEnd(c.Runway)
	if !ok {
		return false
	}
	u := far.sub(thr).scale(1 / rw.length())
	for _, o := range s.cabOnRunway(sf, rw.ID) {
		if o == ac {
			continue
		}
		oc := o.Cab
		if oc.Phase == CabRollout && cabAbs(oc.P.sub(thr).dot(FeetPt{u[1], -u[0]})) > rw.Width/2 {
			continue // its nose is off already
		}
		gap := oc.P.sub(thr).dot(u)
		if oc.Phase == CabRollout && oc.Path != nil && len(oc.Path.Holds) > 0 {
			// Turning off, and gone by the time this one is over the numbers.
			left := max(-c.P.sub(thr).dot(u), 0) / (max(c.V, 50) * fpsPerKnot)
			if (oc.Path.Holds[0].D+oc.Half-oc.S)/(max(oc.V, 12)*fpsPerKnot) < left {
				continue
			}
		}
		cabDebug("%s: %s on the runway, phase %d, at %.0f, %.0f kt", ac.ADSBCallsign, o.ADSBCallsign, oc.Phase, gap, oc.V)
		if oc.V < 25 && oc.Phase != CabRoll {
			return true // it does not get out of the way
		}
		small := c.Size == 1 && oc.Size == 1
		if small && gap > 3000 || c.Size <= 2 && oc.Size <= 2 && gap > 4500 {
			continue
		}
		if oc.Phase == CabRoll && gap > 4500 && oc.V > 90 {
			continue
		}
		return true
	}
	return false
}

// cabGoAround sends an aircraft around. why is "" without a landing
// clearance, "TFC" for traffic on the runway, and "TWR" if the tower said
// so.
func (s *Sim) cabGoAround(cab *KeyUpCab, sf *Surface, ac *Aircraft, why string) {
	c := ac.Cab
	cabDebug("AROUND %s phase %d why %q land %q at %.0f,%.0f", ac.ADSBCallsign, c.Phase, why, c.Land, c.P[0], c.P[1])
	c.Land = ""
	c.Info = c.Info[:min(1, len(c.Info))]
	ac.WentAround = true
	cab.Counts.GoArounds++
	if ac.FlightRules == av.FlightRulesVFR {
		c.Air.Leg = LegUpwind
		c.Air.Extend, c.Air.Short, c.Air.TurnNow, c.Air.Follow = false, false, false, ""
		c.Air.Laps = max(c.Air.Laps, 0)
	} else {
		c.setPhase(CabGoAround, s.State.SimTime)
		s.cabHoldReleases(cab)
		if cab.Combined {
			s.cabBackToNav(cab, ac)
		}
	}
	if why != "TWR" {
		text := "going around"
		if why == "TFC" {
			text = "going around, traffic on the runway"
		}
		s.cabSay(ac, "GA", 0, text)
		if why == "" {
			s.cabAsked(cab, ac, "went around: it had no landing clearance")
		}
	}
}

func (s *Sim) cabFlyGoAround(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	perf := db.DB.AircraftPerformance[ac.AircraftType]
	c.V = min(c.V+2, max(perf.Speed.Landing+45, 170))
	target := cab.at().GoAround
	if c.Air.Alt > 0 {
		target = c.Air.Alt
	}
	c.Alt = min(c.Alt+min(max(perf.Rate.Climb*0.75, 700), 2600)/60, max(target, c.Alt))
	hdg := c.Hdg
	if _, thr, far, ok := sf.RunwayEnd(c.Runway); ok {
		hdg = feetHeading(far.sub(thr)) // runway heading, as both SOPs say
	}
	if c.Air.Hdg > 0 {
		hdg = s.cabMagToTrue(c.Air.Hdg)
	}
	if c.Alt > sf.Elevation+400 || c.Air.Hdg == 0 {
		c.Hdg = turnToward(c.Hdg, hdg, c.Air.Turn, 3)
	}
	c.P = c.P.add(headingVec(c.Hdg).scale(c.V * fpsPerKnot))
	s.cabPlace(sf, ac, c.Alt, c.V)
	if !cab.isCabPos(ac.ControllerFrequency) && c.P.len() > 9*feetPerNM || c.P.len() > 25*feetPerNM {
		s.cabRemove(ac, DeleteCulled)
	}
}

// turnToward turns from h to want by at most rate, the way that is said.
func turnToward(h, want float32, turn av.TurnDirection, rate float32) float32 {
	d := turnFrom(h, want)
	if turn == av.TurnLeft && d > 3 {
		d -= 360
	} else if turn == av.TurnRight && d < -3 {
		d += 360
	}
	return normHdg(h + min(max(d, -rate), rate))
}

// cabHandToNav gives a departure that just left the ground to vice's
// navigation, which flies its SID or heading.
func (s *Sim) cabHandToNav(sf *Surface, ac *Aircraft, hdg float32) {
	fs := &ac.Nav.FlightState
	fs.InitialDepartureClimb = true
	u := headingVec(hdg)
	for len(ac.Nav.Waypoints) > 1 {
		if sf.ToFeet(ac.Nav.Waypoints[0].Location).sub(ac.Cab.P).dot(u) > 0 {
			break
		}
		ac.Nav.Waypoints = ac.Nav.Waypoints[1:]
	}
}

// cabClimbing gives a departure the heading of its takeoff clearance once
// it is high enough to turn.
func (s *Sim) cabClimbing(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	// Straight ahead counts from the ground: else it turns toward its SID
	// first, and then back (Sam, 1-1: runway 27).
	straight := cabAbs(turnFrom(s.cabMagToTrue(c.Air.Hdg), c.Hdg)) < 5
	if c.Air.Hdg > 0 && (straight || ac.Altitude() > sf.Elevation+400) {
		ac.AssignHeading(int(c.Air.Hdg+0.5), util.Select(c.Air.Turn == av.TurnLeft || c.Air.Turn == av.TurnRight, c.Air.Turn, av.TurnClosest),
			s.State.SimTime, 0)
		c.Air.Hdg = 0
	}
	if c.Air.Alt > 0 {
		ac.AssignAltitude(int(c.Air.Alt), false, s.State.SimTime, 0)
		c.Air.Alt = 0
	}
}

///////////////////////////////////////////////////////////////////////////
// VFR

// cabPattern is the runway frame of an aircraft in the pattern: x along the
// landing direction from the threshold, y to the right.
type cabPattern struct {
	thr, u, n FeetPt
	length    float32
	hdg       float32
	side      float32 // +1 for right traffic
	width     float32 // downwind, from the centerline
	base      float32 // where to turn base, before the threshold
	alt       float32
}

func (s *Sim) cabPatternFor(sf *Surface, ac *Aircraft) (cabPattern, bool) {
	c := ac.Cab
	rw, thr, far, ok := sf.RunwayEnd(c.Runway)
	if !ok {
		return cabPattern{}, false
	}
	u := far.sub(thr).scale(1 / rw.length())
	p := cabPattern{thr: thr, u: u, n: FeetPt{u[1], -u[0]}, length: rw.length(), hdg: feetHeading(u),
		side: util.Select(c.Air.Right, float32(1), -1), width: 5000, base: 4600, alt: s.KeyUpCab.at().PatternProp}
	perf := db.DB.AircraftPerformance[ac.AircraftType]
	switch {
	case isHelicopter(ac):
		p.width, p.base = 3200, 2600
	case perf.Engine.AircraftType == "J":
		p.width, p.base, p.alt = 9000, 10500, s.KeyUpCab.at().PatternJet
	case perf.Engine.AircraftType == "T":
		p.width, p.base = 7000, 7000
	}
	if c.Air.Short {
		p.base *= 0.5
	}
	return p, true
}

func (p cabPattern) frame(q FeetPt) (x, y float32) {
	d := q.sub(p.thr)
	return d.dot(p.u), d.dot(p.n)
}

func (p cabPattern) point(x, y float32) FeetPt {
	return p.thr.add(p.u.scale(x)).add(p.n.scale(y))
}

// takeoff starts a VFR aircraft's climbout.
func (a *CabAir) takeoff(c *KeyUpCabAC) {
	a.Leg = LegUpwind
	a.Touch = 0
	a.Bravo = true
	c.Land = ""
}

// inPattern reports whether the aircraft is flying the pattern.
func (a *CabAir) inPattern() bool { return a.Leg >= LegUpwind && a.Leg <= LegTouch }

// cabFlyVFR flies a VFR aircraft for a second.
func (s *Sim) cabFlyVFR(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	a := &c.Air
	now := s.State.SimTime
	perf := db.DB.AircraftPerformance[ac.AircraftType]
	heli := isHelicopter(ac)
	ref := max(perf.Speed.Landing, 55)
	if heli {
		ref = 60
	}
	cruise := cabCruise(perf)
	pattern := min(cruise, ref*1.55)
	if perf.Engine.AircraftType == "P" {
		// A light single or twin: 90 to 100 knots on downwind, 65 to 80 on
		// final.
		ref = min(ref, 80)
		pattern = min(cruise, ref*1.5, 105)
	}
	climb := min(max(perf.Rate.Climb, 600), 1500)

	want, wantHdg, alt := cruise, c.Hdg, c.Alt
	pt, havePattern := s.cabPatternFor(sf, ac)
	x, y := pt.frame(c.P)
	fromAirport := c.P.len() / feetPerNM
	// steer to a line through the point on the heading.
	track := func(off, course, gain float32) float32 {
		return course - min(max(off*gain, -50), 50)
	}
	// How fast it turns: three degrees a second, and tighter when it is slow,
	// at 25 degrees of bank.
	rate := min(max(508/max(c.V, 60), 3), 6)
	radius := c.V * fpsPerKnot / (rate * 0.01745)

	switch a.Leg {
	case LegInbound, LegOutside:
		wantHdg = feetHeading(c.P.scale(-1))
		alt = a.CruiseAlt
		if a.Transit {
			if a.Bravo {
				a.Leg, a.OnWay = LegOnCourse, true
				break
			}
			wantHdg = a.Course
		}
		if a.Leg == LegOutside || !a.Bravo && fromAirport < 9.6 {
			a.Leg = LegOutside
			// Circles where it is.
			wantHdg = normHdg(c.Hdg - 30)
			if a.Bravo {
				a.Leg = LegInbound
			} else if fromAirport < 8.8 && cabAbs(turnFrom(c.Hdg, feetHeading(c.P))) > 40 {
				wantHdg = feetHeading(c.P) // drifting in: away again
			}
		} else if fromAirport < 4.5 {
			// In the Bravo without a runway: stays over the field.
			wantHdg = normHdg(c.Hdg - 30)
			if fromAirport > 3 {
				wantHdg = feetHeading(c.P.scale(-1)) - 60
			}
			alt = 2000
		}
		if a.Entry != "" && a.Bravo && havePattern {
			a.Leg = LegEntry
			a.Via = nil
		}

	case LegEntry:
		alt = pt.alt
		if a.Via == nil {
			a.Via = s.cabEntryPoints(pt, a.Entry, x, y)
		}
		wantHdg = feetHeading(a.Via[0].sub(c.P))
		if len(a.Via) > 1 && cabAbs(y) < 9000 && x > -4000 {
			alt = pt.alt + 700 // over the field
		}
		if fromAirport < 3 {
			want = pattern
		}
		reach := max(radius*0.9, 2200)
		if d := a.Via[0].dist(c.P); d < reach {
			if a.Via = a.Via[1:]; len(a.Via) == 0 {
				switch a.Entry {
				case "BASE":
					a.Leg = LegBase
				case "STR":
					a.Leg = LegFinal
				case "XW":
					a.Leg = LegCrosswind
				default:
					a.Leg = LegDownwind
				}
				a.Entry = ""
			}
		}
		if a.Leg == LegEntry && fromAirport < 5 {
			want = pattern
		}

	case LegUpwind:
		want, alt = min(pattern, ref*1.4), pt.alt
		wantHdg = track(y, pt.hdg, 0.02)
		if a.Hdg > 0 && c.Alt > sf.Elevation+400 {
			a.Leg = LegHeading
			break
		}
		if a.Laps > 0 || ac.IsArrival() || a.Made {
			ready := x > min(pt.length, 8000)+300 && c.Alt > pt.alt-350
			if a.TurnNow && c.Alt > sf.Elevation+400 || ready && !a.Extend {
				a.TurnNow, a.Extend = false, false
				a.Leg = LegCrosswind
			}
		} else {
			alt = a.CruiseAlt
			if a.OnWay && c.Alt > sf.Elevation+500 {
				a.Leg = LegOnCourse
			}
		}

	case LegCrosswind:
		want, alt = pattern, pt.alt
		wantHdg = pt.hdg + 90*pt.side
		if out := y * pt.side; out > pt.width-radius || a.TurnNow {
			if !a.Extend || a.TurnNow {
				a.Leg, a.TurnNow, a.Extend = LegDownwind, false, false
			}
		}

	case LegDownwind:
		want, alt = pattern, pt.alt
		wantHdg = track(-(y - pt.side*pt.width), pt.hdg+180, 0.02)
		if a.Short {
			// Slow and down while it is still beside the runway, or it comes
			// over the numbers much too fast.
			if x < pt.length*0.75 {
				want = ref * 1.15
			}
			if left := max(x+pt.base, 0) + cabAbs(y) + pt.base; x < pt.length*0.4 {
				alt = min(pt.alt, sf.Elevation+60+left*0.085)
			}
		} else if x < 0 && !a.Extend && a.Follow == "" {
			// Down from abeam the numbers.
			alt = min(pt.alt, sf.Elevation+(cabAbs(y)+(pt.base+x)*1.0+pt.base)*0.085)
			want = ref * 1.3
		}
		turn := x < -pt.base+radius*0.6 && !a.Extend
		if a.Follow != "" {
			turn = turn && s.cabFollowClear(sf, ac, pt, ref*1.15)
			if x < 0 {
				want = ref * 1.25
			}
		}
		if turn || a.TurnNow {
			a.Leg, a.TurnNow, a.Extend = LegBase, false, false
		}

	case LegBase:
		want = util.Select(a.Short, ref*1.05, ref*1.2)
		wantHdg = pt.hdg - 90*pt.side
		alt = min(pt.alt, sf.Elevation+(max(-x, 0)+cabAbs(y))*0.075)
		if y*pt.side < radius*0.95 {
			a.Leg = LegFinal
		}

	case LegFinal:
		d := max(-x, 0)
		want = ref
		if d > 3*feetPerNM {
			want = pattern
		} else if d > 9000 {
			want = ref * 1.2
		}
		if a.Slow {
			want = min(want, ref)
		} else if a.Fast {
			want = pattern
		} else if a.Follow != "" && !s.cabFollowClear(sf, ac, pt, ref*1.05) {
			want = ref * 0.95 // closing in on the one it follows
		}
		if heli {
			want = min(want, 25+d/120)
		}
		// Intercepts the centerline from where it is.
		// The turn on to it starts while there is still room for it at three
		// degrees a second.
		most := util.Select(cabAbs(y) > radius*1.4, float32(70), 45)
		room := 180 / math.Pi * float32(math.Acos(float64(max(1-cabAbs(y)/(radius*1.25), 0))))
		cut := min(room, cabAbs(y)*0.05, most)
		if y < 0 {
			cut = -cut
		}
		wantHdg = pt.hdg - cut
		if a.STurn > 0 && d > 5000 {
			a.STurn--
			wantHdg = pt.hdg + util.Select((a.STurn/12)%2 == 0, float32(38), -38)
		}
		alt = min(pt.alt, sf.Elevation+40+d*0.066)

	case LegOnCourse:
		alt = a.CruiseAlt
		wantHdg = a.Course
		if a.Hdg > 0 {
			a.Leg = LegHeading
		}

	case LegHeading:
		alt = a.CruiseAlt
		if a.Laps > 0 || ac.IsArrival() {
			alt = pt.alt
		}
		wantHdg = s.cabMagToTrue(a.Hdg)
		if a.Entry != "" && a.Bravo && havePattern {
			a.Leg, a.Hdg, a.Via = LegEntry, 0, nil
		} else if a.OnWay {
			a.Leg, a.Hdg = LegOnCourse, 0
		}

	case LegTouch:
		s.cabTouchAndGo(cab, sf, ac, pt)
		return

	case LegHeliOut:
		alt = util.Select(a.OnWay, a.CruiseAlt, 1000)
		want = min(max((c.Alt-sf.Elevation)*0.5, 5), cruise)
		wantHdg = a.Course
		if a.Hdg > 0 {
			wantHdg = s.cabMagToTrue(a.Hdg)
		}

	case LegHeliIn:
		if st := sf.stand(c.Stand); st != nil {
			to := sf.Nodes[st.Node]
			d := to.dist(c.P)
			wantHdg = feetHeading(to.sub(c.P))
			alt = min(1000, sf.Elevation+d*0.1)
			want = min(cruise, d/60)
			if d < 60 {
				c.P, c.Hdg, c.Alt, c.V = to, st.Hdg, sf.Elevation, 0
				s.cabPlace(sf, ac, c.Alt, 0)
				c.setPhase(CabArrived, now)
				cab.Counts.Landed++
				ac.Mode = av.TransponderModeStandby
				return
			}
		}
	}

	if a.Alt > 0 && a.Leg != LegFinal && a.Leg != LegBase && a.Leg != LegHeliIn {
		alt = a.Alt
	}
	if a.Circle != 0 {
		// A 360 or a 270, for spacing.
		step := min(cabAbs(a.Circle), rate)
		c.Hdg = normHdg(c.Hdg + util.Select(a.Circle > 0, step, -step))
		a.Circle -= util.Select(a.Circle > 0, step, -step)
		if alt = c.Alt; a.Alt > 0 {
			alt = a.Alt
		}
	} else {
		turn := av.TurnClosest
		if a.Leg == LegHeading {
			turn = a.Turn
			if cabAbs(turnFrom(c.Hdg, wantHdg)) < 4 {
				a.Turn = av.TurnClosest
			}
		}
		if a.Leg == LegHeliIn || c.V < 45 {
			rate = 8
		}
		c.Hdg = turnToward(c.Hdg, normHdg(wantHdg), turn, rate)
	}
	c.V += min(max(want-c.V, -1.6), 1.6)
	if c.Alt < alt {
		c.Alt = min(c.Alt+climb/60, alt)
	} else {
		c.Alt = max(c.Alt-util.Select(a.Leg == LegFinal || a.Leg == LegBase, float32(1000), 700)/60, alt)
	}
	c.P = c.P.add(headingVec(c.Hdg).scale(c.V * fpsPerKnot))
	s.cabPlace(sf, ac, c.Alt, c.V)

	switch a.Leg {
	case LegFinal:
		x, y = pt.frame(c.P)
		if x > -2300 && c.Land == "" || x > -1900 && x < 0 && s.cabNotSafeToLand(sf, ac) || x > -1500 && cabAbs(y) > 250 {
			s.cabGoAround(cab, sf, ac, util.Select(c.Land != "" && cabAbs(y) <= 250, "TFC", ""))
			return
		}
		if c.Land == "LOW" && x > 200 {
			a.Laps = max(a.Laps-1, 0)
			c.Land = ""
			a.Leg = LegUpwind
			return
		}
		if x > util.Select(c.Size <= 1, float32(450), 700) {
			c.Alt = sf.Elevation
			if c.Land == "LAND" || a.Laps == 0 {
				c.Path, c.S = nil, 0
				c.setPhase(CabRollout, now)
				cab.Counts.Landed++
			} else {
				a.Leg, a.Touch = LegTouch, 0
			}
			a.Follow = ""
		}
	case LegOnCourse, LegHeading, LegUpwind, LegHeliOut:
		if fromAirport > 13 || fromAirport > 7 && !cab.isCabPos(ac.ControllerFrequency) {
			s.cabRemove(ac, DeleteCulled)
		}
	}
}

// cabEntryPoints is the way to the pattern for the entry the controller
// gave.
func (s *Sim) cabEntryPoints(pt cabPattern, entry string, x, y float32) []FeetPt {
	side := pt.side
	switch entry {
	case "STR":
		if x > -3*feetPerNM {
			return []FeetPt{pt.point(-4*feetPerNM, side*1.5*feetPerNM), pt.point(-3.5*feetPerNM, 0)}
		}
		return []FeetPt{pt.point(max(x*0.55, -6*feetPerNM), 0)}
	case "BASE":
		return []FeetPt{pt.point(-pt.base-900, side*max(1.6*feetPerNM, pt.width+3000))}
	case "XW":
		return []FeetPt{pt.point(pt.length+1500, -side*3000)}
	}
	mid := pt.point(pt.length*0.5, side*pt.width)
	if y*side < pt.width*0.5 {
		// From the other side: over the middle of the field.
		return []FeetPt{pt.point(pt.length*0.5, 0), pt.point(pt.length*0.75, side*pt.width)}
	}
	if x < -4000 {
		// From behind: out first, to come in at 45 degrees.
		return []FeetPt{pt.point(pt.length*0.9, side*(pt.width+6500)), mid}
	}
	return []FeetPt{mid}
}

// cabFollowClear reports whether an aircraft can turn base, or keep coming,
// behind the traffic it follows: when it gets to the runway the other one is
// off it again, and not much later than that (Sam, 1-1: tight, and not the
// whole pattern once more).
func (s *Sim) cabFollowClear(sf *Surface, ac *Aircraft, pt cabPattern, speed float32) bool {
	c := ac.Cab
	o, ok := s.Aircraft[c.Air.Follow]
	if !ok || o.Cab == nil || o.Cab.onSurface() || o.Cab.Phase == CabGoAround || o.Cab.Phase == CabClimb ||
		o.Cab.Phase == CabVFR && o.Cab.Air.Leg == LegUpwind {
		c.Air.Follow = ""
		return true
	}
	// What is left to fly to the threshold: down the final, from a base, or
	// around from the downwind.
	left := func(c *KeyUpCabAC, x, y float32) float32 {
		y = cabAbs(y)
		if c.Phase == CabVFR && c.Air.Leg == LegDownwind {
			return max(x+pt.base, 0) + y + max(-x, pt.base)
		}
		return max(y-800, 0) + max(-x, 0)
	}
	ox, oy := pt.frame(o.Cab.P)
	x, y := pt.frame(c.P)
	theirs := left(o.Cab, ox, oy) / (max(o.Cab.V, 55) * fpsPerKnot)
	mine := (cabAbs(y) + max(-x, 0)) / (max(speed, 50) * fpsPerKnot)
	// The time it is on the runway, and room behind a large one: a pilot who
	// follows visually stays above its path and a little back (AIM 7-4-6).
	runway := float32(55)
	switch {
	case o.Cab.Size <= 1 && o.Cab.Air.Laps > 0:
		runway = 25
	case o.Cab.Size <= 1:
		runway = 40
	case c.Size <= 1 && o.Cab.Size >= 5:
		runway = 110
	case c.Size <= 1:
		runway = 50
	}
	return mine > theirs+runway
}

// cabTouchAndGo is the time on the runway in a touch-and-go or a
// stop-and-go.
func (s *Sim) cabTouchAndGo(cab *KeyUpCab, sf *Surface, ac *Aircraft, pt cabPattern) {
	c := ac.Cab
	a := &c.Air
	a.Touch++
	vr, acc := cabRotate(ac)
	roll := 5
	if c.Land == "SNG" {
		roll = 32
	}
	if a.Touch <= roll {
		c.V = max(c.V-3, util.Select(c.Land == "SNG", float32(0), vr*0.65))
	} else {
		c.V += acc
	}
	x, y := pt.frame(c.P)
	c.P = pt.point(x+c.V*fpsPerKnot, y*0.7)
	c.Hdg = pt.hdg
	c.Alt = sf.Elevation
	if a.Touch > roll && c.V >= vr {
		a.Laps--
		a.Leg, a.Touch = LegUpwind, 0
		c.Land = ""
		c.Alt = sf.Elevation + 10
		cab.Counts.TouchGoes++
		cab.LastDeparture[sf.StripOf(c.Runway)] = CabDeparted{Callsign: ac.ADSBCallsign, Time: s.State.SimTime, CWT: "I", Course: pt.hdg}
	}
	s.cabPlace(sf, ac, c.Alt, c.V)
}

// cabWhere says where a VFR aircraft is from the airport: "8 miles
// southeast".
func cabWhere(p FeetPt) (int, string) {
	dirs := []string{"north", "northeast", "east", "southeast", "south", "southwest", "west", "northwest"}
	return int(math.Round(float64(p.len() / feetPerNM))), dirs[int(feetHeading(p)/45+0.5)%8]
}

func cabCompass(course float32) string {
	_, d := cabWhere(headingVec(course).scale(10000))
	return strings.TrimSpace(d)
}
