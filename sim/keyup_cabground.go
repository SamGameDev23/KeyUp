// sim/keyup_cabground.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: aircraft on the surface in the tower cab: pushback, taxiing,
// holding short, lining up, the takeoff roll, the rollout after landing and
// the turnoff.

import (
	"fmt"
	"math"
	"slices"
	"strings"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

const (
	cabTaxiAccel = 1.3 // knots per second
	cabTaxiBrake = 2.6 // feet per second squared, planned
	cabHoldGap   = 8   // feet between the nose and the hold line
)

// cabMove moves an aircraft by a second.
func (s *Sim) cabMove(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	now := s.State.SimTime
	switch c.Phase {
	case CabParked, CabPushed, CabLinedUp:
		c.V = 0
		s.cabPlace(sf, ac, sf.Elevation, 0)

	case CabArrived:
		c.V = 0
		s.cabPlace(sf, ac, sf.Elevation, 0)
		if now.Sub(c.Since).Seconds() > float64(30+90*cabJitter(ac)) {
			ac.Mode = av.TransponderModeStandby
		}
		if now.Sub(c.Since).Minutes() > float64(8+16*cabJitter(ac)) {
			cab.StandFree[c.Stand] = now
			s.cabRemove(ac, DeleteLanded)
		}

	case CabPushing:
		s.cabPush(sf, ac)
		s.cabPlace(sf, ac, sf.Elevation, 0)

	case CabTaxi, CabHoldShort, CabTaxiIn, CabLineUp, CabClear:
		s.cabTaxi(cab, sf, ac)
		s.cabPlace(sf, ac, sf.Elevation, 0)

	case CabRoll:
		s.cabTakeoffRoll(cab, sf, ac)

	case CabRollout:
		s.cabRollout(cab, sf, ac)
		s.cabPlace(sf, ac, sf.Elevation, 0)

	case CabClimb:
		// vice flies it; when it is far enough away it is gone.
		p := sf.ToFeet(ac.Position())
		c.Alt, c.V = ac.Altitude(), ac.GS()
		c.P = p
		s.cabClimbing(cab, sf, ac)
		if c.OnHeading && (p.len() > 7*6076 || c.Alt > sf.Elevation+4500) {
			c.OnHeading = false
			s.enqueueDepartOnCourse(ac.ADSBCallsign)
		}
		if p.len() > 24*6076 && !cab.Combined {
			s.cabRemove(ac, DeleteCulled)
		}

	case CabFinal, CabGoAround:
		s.cabFlyFinal(cab, sf, ac)

	case CabVFR:
		s.cabFlyVFR(cab, sf, ac)
	}
}

// cabPush pushes an aircraft off its parking position: straight back to the
// ramp line, then around to face along it.
func (s *Sim) cabPush(sf *Surface, ac *Aircraft) {
	c := ac.Cab
	st := sf.stand(c.Stand)
	if st == nil {
		c.setPhase(CabPushed, s.State.SimTime)
		return
	}
	join := sf.Nodes[st.Join]
	if s.KeyUpCab.UserGround && c.V == 0 && c.P.dist(sf.Nodes[st.Node]) < 5 && s.cabPushBlocked(sf, ac) != nil {
		return // the tug waits for them to go; the sim's ground has a plan for it
	}
	c.V = min(c.V+0.5, 4)
	if d := c.P.dist(join); d > 6 {
		// Traffic behind it: the tug waits.
		for _, o := range s.Aircraft {
			if o.Cab == nil || o == ac || slices.Contains(o.Cab.After, ac.ADSBCallsign) || o.Cab.Phase == CabParked || o.Cab.Phase == CabArrived || !o.Cab.onSurface() {
				continue
			}
			if o.Cab.P.dist(join) < c.Half+o.Cab.Half+40 && o.Cab.V > 0 {
				c.V = 0
				return
			}
		}
		step := min(c.V*fpsPerKnot, d)
		c.P = c.P.add(join.sub(c.P).scale(step / d))
		// The tug starts the turn over the last bit of the way.
		if swing := c.Half * 1.1; d < swing {
			c.Hdg = normHdg(c.Hdg + min(max(turnFrom(c.Hdg, c.PushHdg), -1), 1)*2.6*(1-d/swing))
		}
		return
	}
	if t := turnFrom(c.Hdg, c.PushHdg); cabAbs(t) > 0.5 {
		rate := min(2.6, 0.5+cabAbs(t)*0.2)
		c.Hdg = normHdg(c.Hdg + min(max(t, -rate), rate))
		c.V = 2
		return
	}
	c.V = 0
	c.setPhase(CabPushed, s.State.SimTime)
	c.ReadyAt = s.State.SimTime.Add(s.Rand.DurationRange(40e9, 130e9)) // the engines
}

// cabPushBlocked is who would be in the way of a push, or boxed in by it
// (Sam, 1-1: two pushed back nose to tail, and neither could taxi): an
// aircraft where this one comes to stand, one about to taxi by, or one that
// was pushed back and has to come past. nil if the ramp is free.
func (s *Sim) cabPushBlocked(sf *Surface, ac *Aircraft) *Aircraft {
	c := ac.Cab
	st := sf.stand(c.Stand)
	if st == nil {
		return nil
	}
	join := sf.Nodes[st.Join]
	for _, o := range util.SortedMap(s.Aircraft) {
		oc := o.Cab
		if o == ac || oc == nil || !oc.onSurface() {
			continue
		}
		need := c.Half + oc.Half + 50
		at, waits := oc.P, false
		switch oc.Phase {
		case CabPushing:
			ost := sf.stand(oc.Stand)
			if ost == nil {
				continue
			}
			if oc.V == 0 && oc.P.dist(sf.Nodes[ost.Node]) < 5 && (c.Phase != CabPushing ||
				oc.Since.After(c.Since) || oc.Since == c.Since && o.ADSBCallsign > ac.ADSBCallsign) {
				continue // still at its gate, and after this one
			}
			at, waits = sf.Nodes[ost.Join], true
		case CabPushed:
			waits = true
		case CabTaxi, CabTaxiIn:
			if oc.Path == nil {
				break
			}
			for d := oc.S; d < min(oc.S+900, oc.Path.length()); d += 50 {
				if p, _ := oc.Path.at(d); p.dist(join) < (c.Half+oc.Half)*0.85 {
					return o
				}
			}
		default:
			continue
		}
		d := at.dist(join)
		if d < need {
			return o
		}
		// The way its nose points is the way it wants to leave.
		if waits && d < 750 {
			u := headingVec(oc.PushHdg)
			v := join.sub(at)
			if v.dot(u) > 0 && cabAbs(v.dot(FeetPt{u[1], -u[0]})) < (c.Half+oc.Half)*0.6 {
				return o
			}
		}
	}
	return nil
}

func normHdg(h float32) float32 {
	for h >= 360 {
		h -= 360
	}
	for h < 0 {
		h += 360
	}
	return h
}

// cabStartPush begins the pushback, toward the way it will taxi.
func (s *Sim) cabStartPush(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	c.PushHdg = c.Hdg
	if c.Next != nil && c.Next.length() > 0 {
		_, c.PushHdg = c.Next.at(min(60, c.Next.length()))
	} else if st := sf.stand(c.Stand); st != nil {
		if p := sf.Route(RouteRequest{From: sf.Nodes[st.Join], AnyWay: true, Goals: sf.HoldGoals(c.Runway, nil)}); p != nil {
			_, c.PushHdg = p.at(min(60, p.length()))
		}
	}
	c.setPhase(CabPushing, s.State.SimTime)
	cab.StandFree[c.Stand] = s.State.SimTime.Add(3 * 60e9)
}

// cabCompass8 are the directions ground can have a nose or a tail face.
var cabCompass8 = map[string]float32{"N": 0, "NE": 45, "E": 90, "SE": 135, "S": 180, "SW": 225, "W": 270, "NW": 315}

// cabFacings are the headings an aircraft can have after the push: both ways
// along the line behind it.
func (s *Sim) cabFacings(sf *Surface, c *KeyUpCabAC) []float32 {
	st := sf.stand(c.Stand)
	if st == nil {
		return nil
	}
	at := sf.Nodes[st.Join]
	var along float32
	best := float32(1e9)
	for i := range sf.Edges {
		if e := &sf.Edges[i]; e.Runway == "" {
			if _, off, h := e.nearest(at); off < best && cabAbs(cabAbs(turnFrom(h, st.Hdg))-90) < 50 {
				best, along = off, h
			}
		}
	}
	if best > 60 {
		return nil
	}
	return []float32{along, feetHeadingRev(along)}
}

// cabFace is the heading to face after the push: "@N" for north, or a
// taxiway to face. Where the line runs the other way the aircraft can still
// keep the heading it has at the gate: the tug pushes it straight back.
func (s *Sim) cabFace(sf *Surface, ac *Aircraft, face string) (float32, bool) {
	c := ac.Cab
	st := sf.stand(c.Stand)
	if st == nil || face == "" {
		return 0, false
	}
	both := s.cabFacings(sf, c)
	if want, ok := cabCompass8[strings.TrimPrefix(face, "@")]; ok && face[0] == '@' {
		best, off := float32(0), float32(1e9)
		for i, h := range append(slices.Clone(both), st.Hdg) {
			d := cabAbs(turnFrom(h, want))
			if i >= len(both) {
				d += 15 // rather along the line
			}
			if d < off {
				best, off = h, d
			}
		}
		return best, off < 60
	}
	if both == nil {
		return 0, false
	}
	at := sf.Nodes[st.Join]
	along, back := both[0], both[1]
	reach := func(h float32) float32 {
		p := at.add(headingVec(h).scale(200))
		d := float32(1e9)
		for i := range sf.Edges {
			if e := &sf.Edges[i]; e.Name == face {
				_, off, _ := e.nearest(p)
				d = min(d, off)
			}
		}
		return d
	}
	a, b := reach(along), reach(back)
	return util.Select(a < b, along, back), a < 1e8
}

// cabOncoming are the pieces of taxiway other traffic is coming over.
func (s *Sim) cabOncoming(cab *KeyUpCab, sf *Surface, ac *Aircraft) map[PathEdge]bool {
	if cab.UserGround {
		return nil // the controller's to sort out
	}
	m := make(map[PathEdge]bool)
	// Past the terminal November goes one way, with the departures.
	for i := range sf.Edges {
		e := &sf.Edges[i]
		if cab.UserGround || e.Name != "N" || sf.Nodes[e.A][1] > 2700 || sf.Nodes[e.B][1] > 2700 {
			continue
		}
		north := cabAbs(turnFrom(e.startHeading(true), 0)) < 90
		m[PathEdge{Edge: i, Forward: north != cab.North}] = true
	}
	cab.avoidLocalTaxi(sf, m)
	for _, o := range s.Aircraft {
		if o == ac || o.Cab == nil || o.Cab.Path == nil || !o.Cab.onSurface() || o.Cab.Phase == CabArrived {
			continue
		}
		for i, e := range o.Cab.Path.Edges {
			if i+1 == len(o.Cab.Path.Edges) || o.Cab.Path.Edges[i+1].D > o.Cab.S {
				m[PathEdge{Edge: e.Edge, Forward: e.Forward}] = true
			}
		}
	}
	return m
}

// avoidLocalTaxi keeps the sim's ground off the taxiway that is local's.
func (cab *KeyUpCab) avoidLocalTaxi(sf *Surface, m map[PathEdge]bool) {
	z := cab.at().LocalTaxi
	if z == nil {
		return
	}
	for i := range sf.Edges {
		if e := &sf.Edges[i]; e.Name == z.Name && z.In(sf.Nodes[e.A]) && z.In(sf.Nodes[e.B]) {
			m[PathEdge{Edge: i, Forward: true}], m[PathEdge{Edge: i, Forward: false}] = true, true
		}
	}
}

// cabRouteToRunway finds the way to the runway for the taxiways of a
// clearance, and starts the aircraft on it.
func (s *Sim) cabRouteToRunway(cab *KeyUpCab, sf *Surface, ac *Aircraft, runway string, via []string) bool {
	c := ac.Cab
	goals := func(via []string) map[int]float32 { return sf.HoldGoals(runway, via) }
	if len(goals(via)) == 0 {
		return false
	}
	rq := RouteRequest{From: c.P, Heading: c.Hdg, AnyWay: c.V < 2, Sharp: true, Via: via, Against: s.cabOncoming(cab, sf, ac)}
	p := sf.cabFindRoute(rq, goals)
	if p == nil {
		return false
	}
	// The way the tug left it facing, if that is not a detour.
	if _, h := p.at(5); rq.AnyWay && c.Phase == CabPushed && cabAbs(turnFrom(c.Hdg, h)) > 100 {
		rq.AnyWay = false
		if q := sf.cabFindRoute(rq, goals); q != nil && q.length() < p.length()+800 {
			p = q
		} else if cab.UserGround {
			s.keyUpCoachHint(cab.posFor(ac), fmt.Sprintf("%s: it faces %s and has to turn around on the ramp for this route. Have it face %s with the push",
				ac.ADSBCallsign, cabCompass(c.Hdg), cabCompass(h)))
		}
	}
	c.Path, c.S, c.Partial = p, 0, false
	c.Runway, c.Via = runway, via
	return true
}

// cabRoutePartial starts an aircraft on a way that does not go all the way
// to its stand: "taxi via Sierra, hold short of Bravo". short is the taxiway
// to hold short of, "" for the far end of the last one.
func (s *Sim) cabRoutePartial(cab *KeyUpCab, sf *Surface, ac *Aircraft, via []string, short string) bool {
	c := ac.Cab
	if len(via) == 0 {
		return false
	}
	crosses := func(p FeetPt) bool {
		for i := range sf.Edges {
			if e := &sf.Edges[i]; e.Name == short {
				if _, off, _ := e.nearest(p); off < 60 {
					return true
				}
			}
		}
		return false
	}
	goals := func(via []string) map[int]float32 {
		m := make(map[int]float32)
		for i := range sf.Edges {
			e := &sf.Edges[i]
			if e.Name != via[len(via)-1] {
				continue
			}
			for _, n := range []int{e.A, e.B} {
				if short != "" && crosses(sf.Nodes[n]) {
					m[n] = 0
				} else if d := sf.Nodes[n].dist(c.P); short == "" && d > 800 {
					m[n] = max(0, 12000-d) * 2
				}
			}
		}
		return m
	}
	if len(goals(via)) == 0 {
		return false
	}
	p := sf.cabFindRoute(RouteRequest{From: c.P, Heading: c.Hdg, AnyWay: c.V < 2, Sharp: true, Via: via}, goals)
	if p == nil || p.length() < 60 {
		return false
	}
	if _, _, _, gap := cabRouteGap(sf, p, c.P, via); gap {
		return false
	}
	s.cabUnplan(ac)
	c.Path, c.S, c.Via, c.Partial, c.ClearOf, c.ClearS = p, 0, via, true, "", 0
	s.cabPlanPartial(cab, sf, ac)
	return true
}

// cabRouteAcross starts an aircraft on its way over a runway, to where it is
// clear of it on the other side: local has an arrival cross the next
// parallel itself (Sam, 1-1).
func (s *Sim) cabRouteAcross(cab *KeyUpCab, sf *Surface, ac *Aircraft, strip, twy string) bool {
	c := ac.Cab
	var rw *SurfaceRunway
	for i := range sf.Runways {
		if sf.Runways[i].ID == strip {
			rw = &sf.Runways[i]
		}
	}
	if rw == nil {
		return false
	}
	_, here := rw.onStrip(c.P)
	goals := make(map[int]float32)
	for _, h := range sf.Holds {
		if h.Runway != strip {
			continue
		}
		if _, off := rw.onStrip(sf.Nodes[h.Node]); off*here < 0 && (twy == "" || sf.holdTwy[h.Node] == twy) {
			goals[h.Node] = 0
		}
	}
	rq := RouteRequest{From: c.P, Heading: c.Hdg, AnyWay: c.V < 2, Goals: goals}
	if twy != "" {
		rq.Via = []string{twy}
	}
	p := sf.Route(rq)
	if p == nil || p.alongRunway() > 400 || len(p.Holds) < 2 {
		return false
	}
	// The last one is the hold line of those that come the other way.
	p.Holds = p.Holds[:len(p.Holds)-1]
	sf.extendPath(p, c.Half+20)
	s.cabUnplan(ac)
	c.Path, c.S, c.Via, c.Partial, c.ClearOf, c.ClearS = p, 0, nil, true, cab.runwayName(sf, strip), 0
	s.cabPlanPartial(cab, sf, ac)
	return true
}

// cabRouteToStand finds the way to a parking position.
func (s *Sim) cabRouteToStand(cab *KeyUpCab, sf *Surface, ac *Aircraft, via []string) bool {
	c := ac.Cab
	if c.Stand == "" || sf.stand(c.Stand) == nil {
		st := s.cabStandFor(cab, sf, c.Kind, string(ac.ADSBCallsign), c.Size)
		if st == nil {
			st = &sf.Stands[s.Rand.Intn(len(sf.Stands))]
		}
		c.Stand = st.ID
	}
	st := sf.stand(c.Stand)
	p := sf.cabFindRoute(RouteRequest{From: c.P, Heading: c.Hdg, AnyWay: c.V < 2, Sharp: true, Via: via, Stand: true, Against: s.cabOncoming(cab, sf, ac)},
		func([]string) map[int]float32 { return map[int]float32{st.Node: 0} })
	if p == nil {
		return false
	}
	c.Path, c.S, c.Partial = p, 0, false
	c.Via = via
	return true
}

// How much of other taxiways a route may have before the pilot asks: on the
// way off the ramp to the first one of the clearance, and in between.
const (
	cabLeadIn  = 2600
	cabBetween = 450
)

// cabRouteGap finds what does not fit in the taxi route the controller gave,
// once the way over it is found: two taxiways that do not meet, or one that
// does not lead to where the aircraft goes (Sam, 31-12). from and to are the
// taxiways on both sides of it, "" for where the aircraft is and for where it
// goes; between are the taxiways it takes there. A way around is no gap: when
// the short way is taken a controller sends somebody the long way (Sam, 1-1).
func cabRouteGap(sf *Surface, p *SurfacePath, start FeetPt, via []string) (from, to string, between []string, gap bool) {
	from, to, between, gap = cabRouteFits(sf, p, start, via)
	if !gap {
		return
	}
	// One that the way only touches, at a corner: "November, Romeo, Mike one".
	for i := range via {
		if len(via) < 2 || !sf.touches(p, via[i]) {
			continue
		}
		if _, _, _, g := cabRouteFits(sf, p, start, slices.Delete(slices.Clone(via), i, i+1)); !g {
			return "", "", nil, false
		}
	}
	return
}

// touches reports whether a path comes by a taxiway; at the end of the
// runway, where they all come together, it does not have to be so close.
func (sf *Surface) touches(p *SurfacePath, twy string) bool {
	for i := range sf.Edges {
		e := &sf.Edges[i]
		if e.Name != twy {
			continue
		}
		for d := float32(0); d <= p.length(); d += 60 {
			q, _ := p.at(d)
			if _, off, _ := e.nearest(q); off < util.Select(d > p.length()-900, float32(700), cabBetween) {
				return true
			}
		}
	}
	return false
}

// cabRouteFits is cabRouteGap for exactly these taxiways.
func cabRouteFits(sf *Surface, p *SurfacePath, start FeetPt, via []string) (from, to string, between []string, gap bool) {
	if len(via) == 0 {
		return
	}
	type run struct {
		name  string
		l     float32
		at, d float32 // from, to
	}
	var runs []run
	for i, n := range p.Names {
		if n.Name == "" || n.Name == "RWY" || slices.Contains(sf.RampTaxiways, n.Name) && !slices.Contains(via, n.Name) {
			continue
		}
		end := p.length()
		if i+1 < len(p.Names) {
			end = p.Names[i+1].D
		}
		if k := len(runs); k > 0 && runs[k-1].name == n.Name {
			runs[k-1].l += end - n.D
			runs[k-1].d = end
		} else {
			runs = append(runs, run{n.Name, end - n.D, n.D, end})
		}
	}
	// The hold line on the last one may be all there is of it.
	hold := ""
	if n := len(p.Holds); n > 0 && p.Holds[n-1].D > p.length()-5 {
		hold = p.Holds[n-1].Twy
	}
	idx := -1
	at := func(i int) string {
		if i < 0 || i >= len(via) {
			return ""
		}
		return via[i]
	}
	// Whether the aircraft is close to a taxiway already.
	near := func(name string) bool {
		for i := range sf.Edges {
			if e := &sf.Edges[i]; e.Name == name {
				if _, off, _ := e.nearest(start); off < 260 {
					return true
				}
			}
		}
		return false
	}
	var pend []string
	var pendL, lastD float32
	for i, r := range runs {
		k := -1
		for j := max(idx, 0); j < len(via); j++ {
			if via[j] == r.name {
				k = j
				break
			}
		}
		if k < 0 {
			if idx == len(via)-1 && hold == "" && len(pend) == 0 && r.at-lastD > 400 {
				return // on the ramp already, the pilot finds the gate from there
			}
			// A piece of the taxiway it stands on, and the short connectors
			// that carry the taxiway's own name with a number.
			if i == 0 && idx < 0 && r.l < 1600 || r.l <= 160 || strings.TrimRight(r.name, "0123456789") == at(idx) && idx == len(via)-1 {
				continue
			}
			if !slices.Contains(pend, r.name) {
				pend = append(pend, r.name)
			}
			pendL += r.l
			continue
		}
		skipped := k > idx+1 && !(idx < 0 && k == 1 && near(via[0]))
		if len(pend) > 0 && pendL > util.Select(idx < 0, float32(cabLeadIn), cabBetween) || skipped {
			return at(idx), at(idx + 1), pend, true
		}
		idx, pend, pendL, lastD = k, nil, 0, r.d
	}
	if idx == len(via)-2 && hold == via[len(via)-1] && pendL <= cabBetween {
		return
	}
	if idx < len(via)-1 {
		return at(idx), at(idx + 1), pend, true
	}
	if pendL > cabBetween {
		return at(idx), "", pend, true
	}
	return "", "", nil, false
}

// cabFindRoute is the way over the taxiways of a clearance. goals are the
// places it may end at for a list of taxiways.
func (sf *Surface) cabFindRoute(rq RouteRequest, goals func(via []string) map[int]float32) *SurfacePath {
	via := rq.Via
	rq.Goals = goals(via)
	best := sf.Route(rq)
	if len(via) < 2 || best == nil {
		return best
	}
	if _, _, _, gap := cabRouteGap(sf, best, rq.From, via); !gap {
		return best
	}
	// One that the way only touches does not have to be on it.
	for i := range via {
		rq.Via = slices.Delete(slices.Clone(via), i, i+1)
		if rq.Goals = goals(rq.Via); len(rq.Goals) == 0 {
			continue
		}
		if p := sf.Route(rq); p != nil && sf.touches(p, via[i]) {
			if _, _, _, gap := cabRouteFits(sf, p, rq.From, rq.Via); !gap {
				return p
			}
		}
	}
	return best
}

// cabNoSuchTaxiway is what the pilot says to a taxiway the airport does not
// have.
func (s *Sim) cabNoSuchTaxiway(cab *KeyUpCab, sf *Surface, ac *Aircraft, via []string) speech.CommandIntent {
	for _, v := range via {
		if !slices.Contains(sf.names, v) {
			s.keyUpCoachHint(cab.posFor(ac), string(ac.ADSBCallsign)+": there is no taxiway "+v+" at this airport (7110.65 3-7-2)")
			return cabUnable("[there's no taxiway {twy} here|we don't see a taxiway {twy} on our chart], [say again the route|can you confirm the taxi route]", v)
		}
	}
	return nil
}

// cabGapReply is what the pilot says to such a route, with a hint from the
// coach about what is in between.
func (s *Sim) cabGapReply(cab *KeyUpCab, sf *Surface, ac *Aircraft, via []string) speech.CommandIntent {
	from, to, between, gap := cabRouteGap(sf, ac.Cab.Path, ac.Cab.P, via)
	if !gap {
		return nil
	}
	c := ac.Cab
	goal := util.Select(c.Phase == CabTaxiIn || c.Phase == CabClear, "the ramp", "runway "+c.Runway)
	hint := string(ac.ADSBCallsign) + ": taxi route " + strings.Join(via, " ")
	var reply speech.CommandIntent
	const ask = ", [say again the route|can you confirm the taxi route]"
	switch {
	case from == "" && to != "":
		hint += " does not work, it can't get to " + to + " from there"
		reply = cabUnable("[unable, we don't see how to get to {twy} from here|we can't reach {twy} from here]"+ask, to)
	case to != "" && !sf.taxiwaysMeet(from, to):
		hint += " does not work, " + from + " and " + to + " do not meet"
		reply = cabUnable("[unable, {twy} doesn't meet {twy} on our chart|we can't get from {twy} to {twy}]"+ask, from, to)
	default:
		if to == "" {
			to = from
		}
		hint += " does not work, " + to + " does not lead to " + goal
		reply = cabUnable("[unable, {twy} doesn't take us there|we can't get there on {twy}]"+ask, to)
	}
	if len(between) > 0 {
		hint += "; the way goes over " + strings.Join(between, ", ")
	}
	s.keyUpCoachHint(cab.posFor(ac), hint+" (7110.65 3-7-2)")
	return reply
}

// taxiwaysMeet reports whether two taxiways cross or run into each other.
func (sf *Surface) taxiwaysMeet(a, b string) bool {
	for i := range sf.Edges {
		ea := &sf.Edges[i]
		if ea.Name != a {
			continue
		}
		for _, n := range []int{ea.A, ea.B} {
			for j := range sf.Edges {
				if eb := &sf.Edges[j]; eb.Name == b {
					if _, off, _ := eb.nearest(sf.Nodes[n]); off < 420 {
						return true
					}
				}
			}
		}
	}
	return false
}

// cabTwyClear is how far from the centerline of a crossing taxiway an
// aircraft holds short of it: room for the wing of the widest that comes by
// (a 777 has 106 ft to a side) and some more. Around an intersection that
// makes a square, with a line across each of the four ways in (Sam, 31-12).
const cabTwyClear = 130

// holdShortOf is where on a path the nose stops to hold short of a taxiway,
// from a distance on.
func (sf *Surface) holdShortOf(path *SurfacePath, twy string, from float32) (float32, bool) {
	var edges []*SurfaceEdge
	for i := range sf.Edges {
		if sf.Edges[i].Name == twy {
			edges = append(edges, &sf.Edges[i])
		}
	}
	if len(edges) == 0 {
		return 0, false
	}
	near := func(d float32) float32 {
		p, _ := path.at(d)
		off := float32(1e9)
		for _, e := range edges {
			_, o, _ := e.nearest(p)
			off = min(off, o)
		}
		return off
	}
	from = max(from, 0)
	// One that is on the taxiway now leaves it first.
	on := near(from) < 40
	for d := from; d < path.length(); d += 10 {
		o := near(d)
		if on {
			on = o < cabTwyClear+20
			continue
		}
		if o <= cabTwyClear {
			return d, true
		}
	}
	return 0, false
}

// crossingCleared reports whether the aircraft may pass the hold line.
func (c *KeyUpCabAC) crossingCleared(strip string) bool { return slices.Contains(c.Cross, strip) }

// nextHold is the next hold line on its path, and whether it is the one of
// its departure runway.
func (c *KeyUpCabAC) nextHold(sf *Surface) (h PathHold, last, ok bool) {
	if c.Path == nil {
		return
	}
	for i, h := range c.Path.Holds {
		if h.D > c.S+c.Half-cabHoldGap-4 {
			departing := c.Phase == CabTaxi || c.Phase == CabHoldShort
			return h, departing && i == len(c.Path.Holds)-1 && h.Runway == sf.StripOf(c.Runway), true
		}
	}
	return
}

// cabTaxi moves an aircraft along its path.
func (s *Sim) cabTaxi(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	if c.Path == nil {
		c.V = 0
		return
	}
	now := s.State.SimTime
	stop := c.Path.length()
	c.trimCross(sf)
	for _, h := range c.across {
		s.cabCrossed(cab, h.Runway, h.Twy)
	}
	c.across = nil
	if h, last, ok := c.nextHold(sf); ok {
		if last {
			stop = min(stop, h.D-c.Half-cabHoldGap)
			if (c.LUAW || c.Takeoff) && c.S > stop-400 && s.cabMayLineUp(ac) {
				s.cabLineUp(sf, ac)
				stop = c.Path.length()
			}
		} else {
			// Every hold line up to the first one it is not cleared to pass.
			for _, h := range c.Path.Holds {
				if h.D > c.S+c.Half-cabHoldGap-4 && (!c.crossingCleared(h.Runway) || h.D-c.S < 500 && !s.cabRoomBeyond(sf, ac, h)) {
					stop = min(stop, h.D-c.Half-cabHoldGap)
					break
				}
			}
		}
	}
	if c.HoldTwy != "" {
		if c.holdPath != c.Path {
			c.holdPath = c.Path
			c.HoldTwyD = -1
			if d, ok := sf.holdShortOf(c.Path, c.HoldTwy, c.S+c.Half-40); ok {
				c.HoldTwyD = d
			}
		}
		if c.HoldTwyD >= 0 {
			stop = min(stop, max(c.HoldTwyD-c.Half, c.S))
		}
	}
	by := av.ADSBCallsign("")
	if d, o := s.cabTraffic(sf, ac); d < stop {
		stop, by = d, o
	}
	if c.HoldPos {
		stop = min(stop, c.S)
	}
	if c.Phase == CabClear && c.ClearS > 0 && cab.isLocal(TCP(ac.ControllerFrequency)) && cab.UserTower {
		// Off the runway, and not a foot further until it is ground's: it has
		// no taxi clearance yet (Sam, 1-1).
		stop = min(stop, max(c.ClearS, c.S))
	}

	limit := float32(18)
	if c.Kind == "GA" {
		limit = 15
	} else if stop-c.S > 1500 {
		// Faster on a long straight.
		_, here := c.Path.at(c.S + 5)
		straight := true
		for d := float32(150); d <= 1000 && straight; d += 170 {
			_, h := c.Path.at(c.S + d)
			straight = cabAbs(turnFrom(here, h)) < 12
		}
		if straight {
			limit = 22
		}
	}
	if c.Path.nameAt(c.S) == "" {
		limit = 10 // on the ramp
	}
	if c.Phase == CabLineUp {
		limit = 12
	} else if c.Phase == CabTaxiIn && c.Path.length()-c.S < 300 {
		limit = 10
	}
	// Slower through a turn.
	_, h0 := c.Path.at(c.S + 5)
	for _, ahead := range []float32{60, 130, 200} {
		if _, h1 := c.Path.at(c.S + ahead); cabAbs(turnFrom(h0, h1)) > 30 {
			limit = min(limit, 8.5+ahead/25)
		}
	}
	if c.Phase == CabClear && c.ClearS == 0 {
		limit = max(limit, min(c.V, 30))
	}
	if cabAbs(turnFrom(c.Hdg, h0)) > 60 {
		limit = 4 // it has to come around first
	}
	left := max(stop-c.S, 0)
	want := min(limit, float32(math.Sqrt(2*cabTaxiBrake*float64(left)))/fpsPerKnot)
	if left < 1.5 {
		want = 0
	}
	switch {
	case want > c.V:
		c.V = min(c.V+cabTaxiAccel, want)
	case want < c.V:
		c.V = max(c.V-4, want)
	}
	step := min(c.V*fpsPerKnot, left)
	c.S += step
	p, h := c.Path.at(c.S)
	p, h, ahead := c.cabStraight(p, h)
	c.P = p
	if c.V > 0.3 {
		// The nose follows the line a little behind.
		if _, h2 := c.Path.at(c.S + c.Half*0.5); !ahead {
			h += turnFrom(h, h2) * 0.5
		}
		t := turnFrom(c.Hdg, h)
		rate := min(16, 2+c.V*1.8)
		c.Hdg = normHdg(c.Hdg + min(max(t, -rate), rate))
	}
	if by != "" && c.V < 0.5 {
		c.Blocked++
		c.BlockedBy = by
	} else {
		c.Blocked, c.BlockedBy = 0, ""
	}

	switch c.Phase {
	case CabTaxi:
		if _, last, ok := c.nextHold(sf); ok && last && c.V < 1 && c.S > c.Path.length()-c.Half-cabHoldGap-25 {
			c.setPhase(CabHoldShort, now)
		}
	case CabLineUp:
		if c.S > c.Path.length()-60 && c.Takeoff {
			c.setPhase(CabRoll, now)
		} else if c.Path.length()-c.S < 2 {
			_, thr, far, _ := sf.RunwayEnd(c.Runway)
			c.Hdg = feetHeading(far.sub(thr))
			c.setPhase(CabLinedUp, now)
		}
	case CabTaxiIn:
		if c.Partial {
			if c.Path.length()-c.S < 2 {
				c.Partial, c.Path, c.V = false, nil, 0
				c.setPhase(CabClear, now)
			}
		} else if c.Path.length()-c.S < 2 {
			if st := sf.stand(c.Stand); st != nil && cabAbs(turnFrom(c.Hdg, st.Hdg)) < 100 {
				c.Hdg = st.Hdg
			}
			c.setPhase(CabArrived, now)
		}
	}
}

// cabRoomBeyond reports whether there is room for the aircraft on the other
// side of a runway: a pilot does not start across without.
func (s *Sim) cabRoomBeyond(sf *Surface, ac *Aircraft, h PathHold) bool {
	c := ac.Cab
	far := h.D
	for i := range sf.Runways {
		if sf.Runways[i].ID != h.Runway {
			continue
		}
		in := false
		for d := h.D; d < h.D+2500 && d < c.Path.length(); d += 40 {
			p, _ := c.Path.at(d)
			on := sf.Runways[i].contains(p, 0)
			if in = in || on; in && !on {
				far = d
				break
			}
		}
	}
	for _, o := range s.Aircraft {
		if o == ac || o.Cab == nil || !o.Cab.onSurface() || o.Cab.Phase == CabParked || o.Cab.Phase == CabArrived || o.Cab.V > 6 {
			continue
		}
		for d := far; d < far+2*c.Half+260 && d < c.Path.length(); d += 60 {
			if p, _ := c.Path.at(d); p.dist(o.Cab.P) < o.Cab.Half+60 {
				return false
			}
		}
	}
	return true
}

// trimCross drops the crossing clearances that were used: one is good for
// one crossing.
func (c *KeyUpCabAC) trimCross(sf *Surface) {
	if c.Path == nil || len(c.Cross) == 0 {
		return
	}
	for _, h := range c.Path.Holds {
		if c.S > h.D+260 {
			if i := slices.Index(c.Cross, h.Runway); i >= 0 {
				ahead := slices.ContainsFunc(c.Path.Holds, func(o PathHold) bool { return o.Runway == h.Runway && o.D > c.S })
				if !ahead {
					c.Cross = slices.Delete(c.Cross, i, i+1)
					c.across = append(c.across, h)
				}
			}
		}
	}
}

// cabTraffic is how far along its path the aircraft may go for other
// aircraft on the surface, and which one is in the way.
func (s *Sim) cabTraffic(sf *Surface, ac *Aircraft) (float32, av.ADSBCallsign) {
	c := ac.Cab
	if c.Planned && s.KeyUpCab.cabGroundWorks() {
		return s.cabPlanStop(sf, ac)
	}
	stop, by := float32(1e9), av.ADSBCallsign("")
	inFront := false // by stands on our own path
	ahead := c.S + 900
	for _, cs := range util.SortedMapKeys(s.Aircraft) {
		o := s.Aircraft[cs]
		if o == ac || o.Cab == nil || !o.Cab.onSurface() || o.Cab.Phase == CabParked || o.Cab.Phase == CabArrived || o.Cab.Phase == CabRoll {
			continue
		}
		oc := o.Cab
		if oc.P.dist(c.P) > 1100 {
			continue
		}
		if c.Ignore == cs {
			if oc.P.dist(c.P) > c.Half+oc.Half+250 {
				c.Ignore = ""
			}
			continue
		}
		wide := oc.Half*0.85 + c.Half*0.55
		d, off := c.Path.project(oc.P, c.S)
		if off < wide && d > c.S+2 && d < ahead {
			if lim := d - c.Half - oc.Half - 45; lim < stop {
				stop, by, inFront = max(lim, c.S), cs, true
			}
			continue
		}
		if oc.V < 1 && !sf.OnApron(oc.P) {
			// One that holds beside the way, with its tail or its nose in it.
			u, clips := headingVec(oc.Hdg).scale(oc.Half), false
			for _, end := range []FeetPt{oc.P.sub(u), oc.P.add(u)} {
				if d, off := c.Path.project(end, c.S); off < c.Half*0.55+15 && d > c.S+c.Half && d < ahead {
					if lim := d - c.Half - 45; lim < stop {
						stop, by, inFront = max(lim, c.S), cs, true
					}
					clips = true
				}
			}
			if clips {
				continue
			}
		}
		// Paths that cross: the one who gets there first goes, unless told
		// to give way.
		told := c.GiveWayTo == cs || c.Follow == cs
		if oc.Path == nil || oc.Phase == CabLinedUp || oc.Phase == CabPushing || oc.Phase == CabPushed ||
			(oc.V < 0.5 && !told) || oc.GiveWayTo == ac.ADSBCallsign || oc.Follow == ac.ADSBCallsign || told {
			continue
		}
		i, hit := c.meets(oc, 420, 420)
		if hit < 0 {
			continue
		}
		if priority := hit < i-10 || (cabAbs(hit-i) <= 10 && cs < ac.ADSBCallsign); priority && i > c.Half*0.6 {
			if lim := c.S + i - c.Half*0.6 - 30; lim < stop {
				stop, by, inFront = max(lim, c.S), cs, false
			}
		}
	}
	// The ones it was told to let go first, or to follow: it waits short of
	// the place where their ways meet until they are past it.
	for _, t := range []*av.ADSBCallsign{&c.GiveWayTo, &c.Follow} {
		o, ok := s.Aircraft[*t]
		if *t == "" {
			continue
		}
		if !ok || o.Cab == nil || !o.Cab.onSurface() || o.Cab.Phase == CabArrived || o.Cab.P.dist(c.P) > 6500 {
			*t = ""
			continue
		}
		oc := o.Cab
		if d, off := c.Path.project(oc.P, c.S); off < oc.Half*0.85+c.Half*0.55 && d > c.S+2 {
			continue // it is in front already
		}
		if t == &c.GiveWayTo && c.Blocked > 600 {
			*t = "" // it never came
			continue
		}
		if oc.Path == nil {
			// Still off the gate: it waits for it to come by.
			if t == &c.GiveWayTo && oc.P.dist(c.P) < 1800 && (oc.Phase == CabPushing || oc.Phase == CabPushed) {
				stop, by, inFront = c.S, *t, false
			}
			continue
		}
		i, hit := c.meets(oc, 3500, 3500)
		if hit < 0 {
			if t == &c.GiveWayTo {
				*t = "" // past
			}
			continue
		}
		if t == &c.Follow && i < 45 && hit < 45 {
			continue // right behind it
		}
		if lim := c.S + i - c.Half*0.6 - 30; i > c.Half*0.3 && lim < stop {
			stop, by, inFront = max(lim, c.S), *t, false
		}
	}
	// Two that wait for each other sort it out after a while.
	if c.BlockedBy != "" && c.Blocked > 90 {
		if o, ok := s.Aircraft[c.BlockedBy]; ok && o.Cab != nil {
			if (o.Cab.BlockedBy == ac.ADSBCallsign && ac.ADSBCallsign < c.BlockedBy) || c.Blocked > 420 && !inFront {
				c.Ignore = c.BlockedBy
			}
		}
	}
	return stop, by
}

// meets finds where the ways of two aircraft meet: how far ahead for the
// first, within its reach, and for the other, -1 if they do not.
func (c *KeyUpCabAC) meets(oc *KeyUpCabAC, reach, theirs float32) (float32, float32) {
	near := (c.Half + oc.Half) * 0.75
	for i := float32(0); i < reach && c.S+i <= c.Path.length(); i += 45 {
		mine, _ := c.Path.at(c.S + i)
		for j := float32(0); j < theirs && oc.S+j <= oc.Path.length(); j += 45 {
			if p, _ := oc.Path.at(oc.S + j); p.dist(mine) < near {
				return i, j
			}
		}
	}
	return 0, -1
}

// cabUpPoints is the way from a hold line on to the runway.
func (sf *Surface) cabUpPoints(path *SurfacePath, runway string, half float32) []FeetPt {
	rw, thr, far, ok := sf.RunwayEnd(runway)
	if !ok || len(path.Holds) == 0 {
		return nil
	}
	u := far.sub(thr).scale(1 / rw.length())
	p, h := path.at(path.Holds[len(path.Holds)-1].D - 1)
	// Where the way ahead meets the centerline.
	dir := headingVec(h)
	n := FeetPt{u[1], -u[0]}
	off := p.sub(thr).dot(n)
	k := -dir.dot(n)
	var q FeetPt
	if cabAbs(k) > 0.3 && off/k > 0 {
		q = p.add(dir.scale(off / k))
	} else {
		q = p.sub(n.scale(off))
	}
	if a := q.sub(thr).dot(u); a < 40 {
		q = thr.add(u.scale(40))
	}
	return []FeetPt{p, q, q.add(u.scale(half + 130))}
}

// cabLineUp takes the aircraft from the hold line on to the runway.
func (s *Sim) cabLineUp(sf *Surface, ac *Aircraft) {
	c := ac.Cab
	up := sf.cabUpPoints(c.Path, c.Runway, c.Half)
	if up == nil {
		return
	}
	hold := c.Path.Holds[len(c.Path.Holds)-1]
	pts := []FeetPt{c.P}
	for i, x := range c.Path.Pts {
		if c.Path.Cum[i] >= c.S && c.Path.Cum[i] < hold.D-5 {
			pts = append(pts, x)
		}
	}
	np := &SurfacePath{Pts: roundCorners(append(pts, up...))}
	np.computeCum()
	np.Names = []PathName{{D: 0, Name: hold.Twy}}
	c.Path, c.S = np, 0
	c.setPhase(CabLineUp, s.State.SimTime)
}

// cabRotate is the speed at which it leaves the ground, and how fast it
// gets there in knots per second.
func cabRotate(ac *Aircraft) (float32, float32) {
	perf := db.DB.AircraftPerformance[ac.AircraftType]
	v := perf.Speed.V2
	if v < 40 {
		v = max(perf.Speed.Min*1.1, 55)
	}
	switch perf.Engine.AircraftType {
	case "J":
		if ac.Cab.Size >= 4 {
			return v, 3.6
		}
		return v, 4.3
	case "T":
		return v, 3.6
	}
	return v, 2.9
}

// cabTakeoffRoll accelerates down the runway and into the air.
func (s *Sim) cabTakeoffRoll(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	now := s.State.SimTime
	rw, thr, far, ok := sf.RunwayEnd(c.Runway)
	if !ok {
		return
	}
	u := far.sub(thr).scale(1 / rw.length())
	vr, acc := cabRotate(ac)
	age := now.Sub(c.Since).Seconds()
	if c.Abort {
		c.V = max(c.V-6, 0)
		if c.V == 0 {
			c.Abort, c.Takeoff = false, false
			c.LUAW = true
			c.setPhase(CabLinedUp, now)
		}
	} else if age < 3 {
		c.V = min(c.V+1, 12) // engines spool up
	} else {
		c.V += acc * util.Select(age < 6, float32(0.5), 1)
	}
	// Straighten out on the centerline.
	along := c.P.sub(thr).dot(u)
	off := c.P.sub(thr.add(u.scale(along)))
	along += c.V * fpsPerKnot
	c.P = thr.add(u.scale(along)).add(off.scale(0.6))
	hdg := feetHeading(u)
	c.Hdg = normHdg(c.Hdg + min(max(turnFrom(c.Hdg, hdg), -12), 12))
	if c.V < vr && along < rw.length()-300 {
		s.cabPlace(sf, ac, sf.Elevation, c.V)
		return
	}
	// Off the ground.
	c.Departed = true
	c.Takeoff, c.LUAW = false, false
	perf := db.DB.AircraftPerformance[ac.AircraftType]
	cab.Counts.Departed++
	cab.LastDeparture[rw.ID] = CabDeparted{Callsign: ac.ADSBCallsign, Time: now, CWT: perf.Category.CWT, Course: hdg}
	c.Hdg = hdg
	c.Alt = sf.Elevation + 15
	s.cabPlace(sf, ac, c.Alt, max(c.V, vr))
	if ac.FlightRules == av.FlightRulesIFR {
		if sf.StripOf(c.Runway) == sf.StripOf(cab.at().Crossing) && c.Air.Hdg == 0 {
			// Those get runway heading and not the RNAV departure.
			c.Air.Hdg, c.Air.Turn = s.cabTrueToMag(hdg), av.TurnClosest
		}
		s.cabHandToNav(sf, ac, hdg)
		c.setPhase(CabClimb, now)
	} else {
		c.setPhase(CabVFR, now)
		c.Air.takeoff(c)
	}
}

///////////////////////////////////////////////////////////////////////////
// After landing

type cabExit struct {
	path  *SurfacePath
	leave float32 // where it turns off, along the path
	hold  float32 // where the hold line is
	angle float32
	right bool
	twy   string
}

// cabExits are the turnoffs ahead of an aircraft on the runway.
func (s *Sim) cabExits(sf *Surface, ac *Aircraft) []cabExit {
	c := ac.Cab
	rw, thr, far, ok := sf.RunwayEnd(c.Runway)
	if !ok {
		return nil
	}
	u := far.sub(thr).scale(1 / rw.length())
	n := FeetPt{u[1], -u[0]}
	hdg := feetHeading(u)
	var exits []cabExit
	for _, h := range sf.Holds {
		if h.Runway != rw.ID {
			continue
		}
		at := sf.Nodes[h.Node]
		if at.sub(c.P).dot(u) < 60 {
			continue
		}
		p := sf.Route(RouteRequest{From: c.P, Heading: hdg, OnRunway: true, Goals: map[int]float32{h.Node: 0}})
		if p == nil {
			continue
		}
		e := cabExit{path: p, hold: p.length(), right: at.sub(thr).dot(n) > 0, leave: -1}
		clean := true
		for _, nm := range p.Names {
			if nm.Name != "RWY" && nm.Name != "" && e.twy == "" {
				e.twy = nm.Name
			}
		}
		for d := float32(0); d < p.length(); d += 20 {
			q, _ := p.at(d)
			_, off := rw.onStrip(q)
			if e.leave < 0 && cabAbs(off) > 25 {
				e.leave = max(d-60, 0)
			}
			if o := cabAbs(off); o > 25 {
				_, hh := p.at(d)
				e.angle = max(e.angle, cabAbs(turnFrom(hdg, hh)))
			}
			// Not back over the runway to the other side.
			if e.leave >= 0 && d > e.leave+120 && cabAbs(off) < 10 {
				clean = false
			}
		}
		if e.leave < 0 || !clean || e.angle > 118 {
			continue
		}
		// Nor by another turnoff and along the parallel taxiway to this one.
		if slices.ContainsFunc(sf.Holds, func(o SurfaceHold) bool {
			if o.Runway != h.Runway || o.Node == h.Node {
				return false
			}
			d, off := p.project(sf.Nodes[o.Node], 0)
			return off < 10 && d > e.leave && d < p.length()-60
		}) {
			continue
		}
		exits = append(exits, e)
	}
	slices.SortFunc(exits, func(a, b cabExit) int { return int(a.leave - b.leave) })
	return exits
}

func (e cabExit) speed() float32 {
	if e.angle < 50 {
		return 38
	}
	return 16
}

// cabPlanExit chooses the turnoff: the one the controller named, or the
// first it can make, on the side it parks if that costs little.
func (s *Sim) cabPlanExit(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	exits := s.cabExits(sf, ac)
	brake := float32(6.8) // feet per second squared
	if c.Kind == "GA" {
		brake = 6
	}
	var parking FeetPt
	if c.Stand == "" {
		if st := s.cabStandFor(cab, sf, c.Kind, string(ac.ADSBCallsign), c.Size); st != nil {
			c.Stand = st.ID
		}
	}
	if st := sf.stand(c.Stand); st != nil {
		parking = sf.Nodes[st.Node]
	}
	best, bestCost := -1, float32(1e9)
	type choice struct {
		i    int
		cost float32
	}
	var choices []choice
	for i, e := range exits {
		v, ve := c.V*fpsPerKnot, e.speed()*fpsPerKnot
		if v > ve && (v*v-ve*ve)/(2*brake) > e.leave {
			continue
		}
		cost := e.leave
		if s.cabExitBlocked(sf, ac, e) {
			cost += 15000
		}
		if s.cabExitWanted(ac, e) {
			cost += 15000
		}
		end, _ := e.path.at(e.path.length())
		cost += end.dist(parking) * 0.35
		if rw, _, _, ok := sf.RunwayEnd(c.Runway); ok && cab.cabGroundWorks() && c.Stand != "" {
			_, side := rw.onStrip(parking)
			if _, off := rw.onStrip(end); off*side < 0 {
				cost += 9000 // it would have to come back over the runway
			}
		}
		if c.ExitTwy != "" && e.twy != c.ExitTwy {
			cost += 20000
		}
		if c.ExitSide == "R" && !e.right || c.ExitSide == "L" && e.right {
			cost += 12000
		}
		choices = append(choices, choice{i, cost})
		if cost < bestCost {
			best, bestCost = i, cost
		}
	}
	if cab.cabGroundWorks() && len(exits) > 0 {
		slices.SortStableFunc(choices, func(a, b choice) int { return int(a.cost - b.cost) })
		for _, ch := range choices[:min(len(choices), 12)] {
			if s.cabTakeExit(cab, sf, ac, exits[ch.i], false) {
				return
			}
		}
		s.cabTakeExit(cab, sf, ac, exits[util.Select(best >= 0, best, len(exits)-1)], true)
		return
	}
	if best < 0 {
		if len(exits) == 0 {
			return
		}
		best = len(exits) - 1
	}
	e := exits[best]
	// On past the hold line until the tail is clear of it, and no further:
	// where it goes from there is ground's to say (Sam, 1-1).
	sf.extendPath(e.path, c.Half+cabPastHold)
	e.path.Holds = []PathHold{{D: e.hold, Runway: sf.StripOf(c.Runway), Twy: e.twy}}
	c.Path, c.S = e.path, 0
	c.ExitTwy = util.Select(e.twy != "", e.twy, c.ExitTwy)
}

// cabExitBlocked reports whether other traffic is in the way on a turnoff.
func (s *Sim) cabExitBlocked(sf *Surface, ac *Aircraft, e cabExit) bool {
	c := ac.Cab
	for _, o := range s.Aircraft {
		if o == ac || o.Cab == nil || !o.Cab.onSurface() || o.Cab.Phase == CabParked || o.Cab.Phase == CabArrived || o.Cab.Phase == CabRoll {
			continue
		}
		if o.Cab.P.dist(c.P) > 9000 {
			continue
		}
		for d := e.leave + 60; d < e.path.length()+c.Half*2+40; d += 60 {
			p, _ := e.path.at(d)
			if p.dist(o.Cab.P) < o.Cab.Half+c.Half*0.6+30 {
				return true
			}
		}
	}
	return false
}

// cabExitWanted reports whether a departure is about to hold short where a
// turnoff comes off the runway: nose to nose, neither could go on.
func (s *Sim) cabExitWanted(ac *Aircraft, e cabExit) bool {
	at, _ := e.path.at(e.hold)
	for _, o := range s.Aircraft {
		if o == ac || o.Cab == nil || o.Cab.Path == nil || o.Cab.Phase != CabTaxi && o.Cab.Phase != CabHoldShort {
			continue
		}
		l := o.Cab.Path.length()
		if end, _ := o.Cab.Path.at(l); l-o.Cab.S < 2500 && end.dist(at) < o.Cab.Half*2+120 {
			return true
		}
	}
	return false
}

// extendPath carries a path on over the straightest way ahead, but not over
// another hold line.
func (sf *Surface) extendPath(p *SurfacePath, more float32) {
	end := p.Pts[len(p.Pts)-1]
	node, best := -1, float32(30)
	for i, q := range sf.Nodes {
		if d := q.dist(end); d < best {
			node, best = i, d
		}
	}
	_, hdg := p.at(p.length() - 5)
	target := p.length() + more
	for node >= 0 && p.length() < target {
		next, turn, fwd := -1, float32(80), false
		for _, l := range sf.adj[node] {
			e := &sf.Edges[l.edge]
			if e.Runway != "" {
				continue
			}
			if rw, ok := sf.holdAt[node]; ok && sf.leadsOn(rw, node, e, l.forward) {
				continue
			}
			if t := cabAbs(turnFrom(hdg, e.startHeading(l.forward))); t < turn {
				next, turn, fwd = l.edge, t, l.forward
			}
		}
		if next < 0 {
			break
		}
		e := &sf.Edges[next]
		pts := slices.Clone(e.pts)
		if !fwd {
			slices.Reverse(pts)
		}
		left := target - p.length()
		for i := 1; i < len(pts) && left > 0; i++ {
			l := pts[i].dist(pts[i-1])
			if l > left {
				p.Pts = append(p.Pts, pts[i-1].lerp(pts[i], left/l))
				left = 0
				break
			}
			p.Pts = append(p.Pts, pts[i])
			left -= l
		}
		p.computeCum()
		if left <= 0 {
			break
		}
		node, hdg = e.endNode(fwd), e.endHeading(fwd)
		if _, ok := sf.holdAt[node]; ok {
			break
		}
	}
	p.Pts = roundCorners(p.Pts)
	p.computeCum()
}

// cabStraight is where an aircraft is that leaves a runway: straight ahead
// over the hold line until its tail is clear of it, and not in the turn to
// the taxiway behind it, which it has no clearance for yet (Sam, 1-1). From
// there on it gets back to its path. ahead is set while it goes straight.
func (c *KeyUpCabAC) cabStraight(p FeetPt, h float32) (FeetPt, float32, bool) {
	l := c.Path.length()
	over, stop := c.S-c.StraightD, c.StraightEnd-c.StraightD
	if c.StraightD <= 0 || c.StraightLen != l || over <= 0 {
		return p, h, false
	}
	at, hdg := c.Path.at(c.StraightD)
	if over <= stop+1 {
		return at.add(headingVec(hdg).scale(over)), hdg, true
	}
	from, _ := c.Path.at(c.StraightD + stop)
	back := min(220, l-c.StraightD-stop)
	if back <= 1 || over-stop >= back {
		return p, h, false
	}
	off := at.add(headingVec(hdg).scale(stop)).sub(from)
	return p.add(off.scale(1 - (over-stop)/back)), h, false
}

// cabStraightTaken reports whether another aircraft is where the nose comes
// of one that goes straight ahead over the hold line.
func (s *Sim) cabStraightTaken(ac *Aircraft) bool {
	c := ac.Cab
	at, hdg := c.Path.at(c.StraightD)
	u := headingVec(hdg)
	for _, o := range s.Aircraft {
		if o == ac || o.Cab == nil || !o.Cab.onSurface() || o.Cab.Phase == CabParked || o.Cab.Phase == CabArrived || o.Cab.P.dist(at) > 600 {
			continue
		}
		for d := c.StraightEnd - c.StraightD; d <= c.StraightEnd-c.StraightD+c.Half; d += c.Half / 2 {
			if at.add(u.scale(d)).dist(o.Cab.P) < o.Cab.Half+45 {
				return true
			}
		}
	}
	return false
}

// cabRollout slows down on the runway and turns off.
func (s *Sim) cabRollout(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	now := s.State.SimTime
	rw, thr, far, ok := sf.RunwayEnd(c.Runway)
	if !ok {
		return
	}
	if c.Path == nil {
		s.cabPlanExit(cab, sf, ac)
	}
	if c.Path == nil || len(c.Path.Holds) == 0 {
		// No turnoff: straight ahead to the end.
		u := far.sub(thr).scale(1 / rw.length())
		c.V = max(c.V-4, 8)
		c.P = c.P.add(u.scale(c.V * fpsPerKnot))
		if along, _ := rw.onStrip(c.P); along < 200 || along > rw.length()-200 {
			s.cabRemove(ac, DeleteLanded)
		}
		return
	}
	hold := c.Path.Holds[0].D
	// The speed it can turn off with, and where the turn is.
	leave := hold
	_, h0 := c.Path.at(c.S)
	runway := feetHeading(far.sub(thr))
	for d := c.S; d < hold; d += 25 {
		if _, h := c.Path.at(d); cabAbs(turnFrom(runway, h)) > 12 {
			leave = d
			break
		}
	}
	turn := float32(0)
	for d := leave; d < hold; d += 25 {
		_, h := c.Path.at(d)
		turn = max(turn, cabAbs(turnFrom(runway, h)))
	}
	ve := util.Select(turn < 45, float32(36), 15)
	brake := util.Select(c.Kind == "GA", float32(5), 6.8)
	left := max(leave-c.S-30, 0)
	limit := float32(math.Sqrt(float64(ve*ve*fpsPerKnot*fpsPerKnot+2*brake*left))) / fpsPerKnot
	coast := util.Select(c.Kind == "GA", float32(32), 65) // keeps rolling to the turnoff
	want := min(limit, coast)
	if cabAbs(turnFrom(runway, h0)) > 12 || leave <= c.S {
		want = ve
		end := c.Path.length()
		if cab.UserTower {
			end = min(end, hold+c.Half+cabPastHold)
		}
		if end-c.S < 400 {
			want = max(8, float32(math.Sqrt(2*cabTaxiBrake*float64(max(end-c.S, 0))))/fpsPerKnot)
		}
	}
	if c.V > want {
		c.V = max(c.V-util.Select(c.V > limit, float32(5.5), 3.8), want)
	} else {
		c.V = min(c.V+1.5, want)
	}
	// Behind someone who hasn't cleared the turnoff.
	if d, by := s.cabTraffic(sf, ac); d-c.S < 500 {
		c.BlockedBy = by
		c.V = min(c.V, float32(math.Sqrt(2*6*float64(max(d-c.S, 0))))/fpsPerKnot)
		_, off := rw.onStrip(c.P)
		if c.Blocked++; c.Blocked > 6 && c.V < 5 && (c.S < leave || cabAbs(off) < 45 && c.Blocked%8 == 0) {
			// Takes the next one instead: also when it has just begun to turn
			// and somebody holds short there, who cannot go before it does.
			c.Blocked, c.ExitTwy, c.ExitSide = 0, "", ""
			s.cabPlanExit(cab, sf, ac)
			c.V = 5
			return
		}
	}
	c.S = min(c.S+c.V*fpsPerKnot, c.Path.length())
	if c.StraightLen != c.Path.length() {
		// From where the turnoff is at its full angle: some already bend to
		// the next taxiway before the hold line.
		c.StraightD, c.StraightEnd, c.StraightLen = hold, hold+c.Half+cabPastHold, c.Path.length()
		most := float32(-1)
		for d := max(hold-120, 0); d <= hold; d += 10 {
			if _, h := c.Path.at(d); cabAbs(turnFrom(runway, h)) >= most {
				c.StraightD, most = d, cabAbs(turnFrom(runway, h))
			}
		}
	}
	if c.StraightD > 0 && c.S < c.StraightD+40 && s.cabStraightTaken(ac) {
		c.StraightD = 0 // somebody stands where its nose would be: around with its path
	}
	if old := c.S - c.V*fpsPerKnot; old < c.StraightEnd {
		c.S = min(c.S, c.StraightEnd) // it stops there, if nobody has told it more
	}
	p, h := c.Path.at(c.S)
	p, h, _ = c.cabStraight(p, h)
	c.P = p
	c.Hdg = normHdg(c.Hdg + min(max(turnFrom(c.Hdg, h), -14), 14))
	if c.S > hold+c.Half+15 || c.S >= c.Path.length()-1 {
		c.ClearS = hold + c.Half + cabPastHold
		c.setPhase(CabClear, now)
		c.Path.Holds = nil
	}
}

// cabOnRunway lists the aircraft on the pavement of a strip.
func (s *Sim) cabOnRunway(sf *Surface, strip string) []*Aircraft {
	var on []*Aircraft
	for i := range sf.Runways {
		rw := &sf.Runways[i]
		if rw.ID != strip {
			continue
		}
		for _, cs := range util.SortedMapKeys(s.Aircraft) {
			ac := s.Aircraft[cs]
			if ac.Cab == nil || !ac.Cab.onSurface() {
				continue
			}
			c := ac.Cab
			nose := c.P.add(headingVec(c.Hdg).scale(c.Half))
			tail := c.P.sub(headingVec(c.Hdg).scale(c.Half))
			if rw.contains(c.P, 15) || rw.contains(nose, 15) || rw.contains(tail, 15) {
				on = append(on, ac)
			}
		}
	}
	return on
}
