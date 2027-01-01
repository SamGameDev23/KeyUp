// sim/keyup_cabplan.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: how the sim's own ground keeps aircraft apart (Sam, 1-1: the
// computer must not make them run into each other, and nobody vanishes).
//
// Nobody moves without a plan: a whole way, from where the aircraft is to
// the hold line or the parking position. Wherever two ways come together it
// is settled, when the later of the two gets its plan, who goes first
// (KeyUpCabAC.After); the other stays out of the other's way until it has
// gone by, and so never stands where the first one has to go. A plan that
// would have aircraft wait for each other in a circle is not given: then it
// is another way, another turnoff, or a bit more patience at the gate. So
// there is always somebody who can move.

import (
	"slices"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/util"
)

// cabTrack is the pavement an aircraft still needs: where it stands, and
// its way ahead.
type cabTrack struct {
	ac     *Aircraft
	half   float32
	pts    []FeetPt
	d      []float32 // from the middle of the aircraft
	lo, hi FeetPt
}

const (
	cabTrackStep = 45
	cabPlanGap   = 45 // feet between the nose and the other's way
	cabPushWay   = 200
	cabPastHold  = 20 // how far the tail goes past the hold line of a turnoff
)

// add puts a point on the track.
func (a *cabTrack) add(p FeetPt, d float32) {
	if len(a.pts) == 0 {
		a.lo, a.hi = p, p
	}
	a.pts, a.d = append(a.pts, p), append(a.d, d)
	a.lo = FeetPt{min(a.lo[0], p[0]), min(a.lo[1], p[1])}
	a.hi = FeetPt{max(a.hi[0], p[0]), max(a.hi[1], p[1])}
}

// cabTrackOf is an aircraft's track, or nil if it has no part in this: it is
// parked, in the air or on the runway.
func cabTrackOf(ac *Aircraft) *cabTrack {
	c := ac.Cab
	if c == nil || !c.Planned {
		return nil
	}
	t := &cabTrack{ac: ac, half: c.Half}
	u := headingVec(c.Hdg)
	t.add(c.P.sub(u.scale(c.Half)), -c.Half)
	t.add(c.P.sub(u.scale(c.Half/2)), -c.Half/2)
	t.add(c.P, 0)
	along := func(p *SurfacePath, from, d0 float32) float32 {
		if p == nil {
			return d0
		}
		l := p.length()
		for s := from; s < l; s += cabTrackStep {
			q, _ := p.at(s)
			t.add(q, d0+s-from)
		}
		q, _ := p.at(l)
		end := d0 + max(l-from, 0)
		t.add(q, end)
		for _, up := range p.Up {
			for step := q.dist(up); step > 1; step = q.dist(up) {
				ft := min(step, cabTrackStep)
				q = q.add(up.sub(q).scale(ft / step))
				end += ft
				t.add(q, end)
			}
		}
		return end
	}
	switch c.Phase {
	case CabParked, CabPushing, CabPushed:
		if c.Phase != CabPushed && c.Next != nil {
			// Where its tail comes after the push.
			p, h := c.Next.at(1)
			t.add(p.sub(headingVec(h).scale(c.Half)), cabPushWay)
			t.add(p.sub(headingVec(h).scale(c.Half/2)), cabPushWay)
		}
		along(c.Next, 0, util.Select(c.Phase == CabPushed, float32(0), cabPushWay))
	case CabTaxi, CabHoldShort, CabTaxiIn, CabLineUp:
		t.add(c.P.add(u.scale(c.Half)), c.Half)
		d := along(c.Path, c.S, 0)
		if c.Partial && c.Next != nil {
			along(c.Next, 0, d)
		}
	case CabRollout, CabClear:
		along(c.Next, 0, along(c.Path, c.S, 0))
		if c.Path != nil && c.StraightD > 0 && c.StraightLen == c.Path.length() {
			// Its nose, straight ahead over the hold line.
			at, h := c.Path.at(c.StraightD)
			for d := c.StraightEnd - c.StraightD; d <= c.StraightEnd-c.StraightD+c.Half; d += c.Half / 2 {
				t.add(at.add(headingVec(h).scale(d)), max(c.StraightD-c.S, 0)+d)
			}
		}
	default:
		return nil
	}
	return t
}

// cabConflict is where two tracks come together: from and to along each.
type cabConflict struct {
	aIn, aOut, bIn, bOut float32
	same                 bool // the same way
	aBody, bBody         bool // one stands where the other has to go
}

func cabClearance(a, b *cabTrack) float32 { return max((a.half+b.half)*0.93, 70) }

func (a *cabTrack) meets(b *cabTrack) (cabConflict, bool) {
	clr := cabClearance(a, b)
	if a.lo[0] > b.hi[0]+clr || b.lo[0] > a.hi[0]+clr || a.lo[1] > b.hi[1]+clr || b.lo[1] > a.hi[1]+clr {
		return cabConflict{}, false
	}
	k := cabConflict{aIn: 1e9, bIn: 1e9, aOut: -1e9, bOut: -1e9}
	found := false
	var firstB, lastB float32
	for i, p := range a.pts {
		if p[0] < b.lo[0]-clr || p[0] > b.hi[0]+clr || p[1] < b.lo[1]-clr || p[1] > b.hi[1]+clr {
			continue
		}
		near := float32(1e9)
		for j, q := range b.pts {
			dx, dy := p[0]-q[0], p[1]-q[1]
			if dx*dx+dy*dy >= clr*clr {
				continue
			}
			bodyA, bodyB := a.d[i] <= a.half, b.d[j] <= b.half
			if bodyA && bodyB {
				continue // they just stand close together
			}
			found = true
			k.aIn, k.aOut = min(k.aIn, a.d[i]), max(k.aOut, a.d[i])
			k.bIn, k.bOut = min(k.bIn, b.d[j]), max(k.bOut, b.d[j])
			k.aBody = k.aBody || bodyA && dx*dx+dy*dy < clr*clr*0.8
			k.bBody = k.bBody || bodyB && dx*dx+dy*dy < clr*clr*0.8
			if d := dx*dx + dy*dy; d < near {
				near = d
				lastB = b.d[j]
				if a.d[i] == k.aIn {
					firstB = b.d[j]
				}
			}
		}
	}
	k.same = lastB >= firstB
	return k, found
}

// cabTaxiETA is about how many seconds from now an aircraft gets d feet
// along its track.
func (s *Sim) cabTaxiETA(ac *Aircraft, d float32) float32 {
	c := ac.Cab
	t := max(d, 0) / 22
	switch c.Phase {
	case CabParked, CabPushing:
		t += 130
	case CabPushed:
		t += float32(max(c.ReadyAt.Sub(s.State.SimTime).Seconds(), 0)) + 15
	case CabClear:
		t += util.Select(s.KeyUpCab.isGround(TCP(ac.ControllerFrequency)), float32(10), 60)
	case CabHoldShort:
		t += 60
	case CabTaxi, CabTaxiIn:
		if c.V < 1 {
			t += util.Select(c.Blocked > 5, float32(50), 15)
		}
	}
	return t
}

// cabUnplan takes an aircraft out of everybody's plans.
func (s *Sim) cabUnplan(ac *Aircraft) {
	ac.Cab.Planned, ac.Cab.After, ac.Cab.Next = false, nil, nil
	for _, o := range s.Aircraft {
		if o.Cab != nil {
			o.Cab.After = slices.DeleteFunc(o.Cab.After, func(cs av.ADSBCallsign) bool { return cs == ac.ADSBCallsign })
		}
	}
}

// cabPlanKeep remembers an aircraft's plan; the function it returns puts it
// back.
func (s *Sim) cabPlanKeep(ac *Aircraft) func() {
	c := ac.Cab
	planned, next, after := c.Planned, c.Next, slices.Clone(c.After)
	var behind []*KeyUpCabAC
	for _, o := range util.SortedMap(s.Aircraft) {
		if o.Cab != nil && slices.Contains(o.Cab.After, ac.ADSBCallsign) {
			behind = append(behind, o.Cab)
		}
	}
	return func() {
		s.cabUnplan(ac)
		c.Planned, c.Next, c.After = planned, next, after
		for _, o := range behind {
			o.After = append(o.After, ac.ADSBCallsign)
		}
	}
}

// cabWaiting lists who waits for whom: for each aircraft the ones that go
// after it.
func (s *Sim) cabWaiting() map[av.ADSBCallsign][]av.ADSBCallsign {
	w := make(map[av.ADSBCallsign][]av.ADSBCallsign)
	for cs, o := range util.SortedMap(s.Aircraft) {
		if o.Cab != nil {
			for _, a := range o.Cab.After {
				w[a] = append(w[a], cs)
			}
		}
	}
	return w
}

// cabReach is everybody who waits for one of from, directly or by way of
// others, with from itself.
func cabReach(w map[av.ADSBCallsign][]av.ADSBCallsign, from ...av.ADSBCallsign) map[av.ADSBCallsign]bool {
	in := make(map[av.ADSBCallsign]bool)
	todo := slices.Clone(from)
	for len(todo) > 0 {
		cs := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if in[cs] {
			continue
		}
		in[cs] = true
		todo = append(todo, w[cs]...)
	}
	return in
}

// cabStopFeet is what an aircraft needs to stop.
func cabStopFeet(c *KeyUpCabAC) float32 {
	v := c.V * fpsPerKnot
	return v*v/(2*cabTaxiBrake) + v + 20
}

// cabPlan settles who goes first between an aircraft, whose way is set, and
// everybody else with a plan. committed is how far along its track it goes
// in any case (a landing aircraft up to where it is clear of the runway). It
// reports false, and changes nothing but that the aircraft has no plan, if
// that can't be done without a circle; with force it takes the plan that
// comes closest.
func (s *Sim) cabPlan(ac *Aircraft, next *SurfacePath, committed float32, force bool) bool {
	c := ac.Cab
	back := s.cabPlanKeep(ac)
	s.cabUnplan(ac)
	for _, o := range s.Aircraft {
		if o.Cab != nil && len(o.Cab.After) > 0 {
			o.Cab.After = slices.DeleteFunc(o.Cab.After, func(cs av.ADSBCallsign) bool {
				a, ok := s.Aircraft[cs]
				return !ok || cabTrackOf(a) == nil
			})
		}
	}
	c.Planned, c.Next = true, next
	me := cabTrackOf(ac)
	if me == nil {
		back()
		return false
	}
	const (
		free = iota
		mine
		theirs
	)
	type rel struct {
		cs     av.ADSBCallsign
		forced int
		want   bool
	}
	var rels []rel
	byCS := make(map[av.ADSBCallsign]*rel)
	fail := false
	for cs, o := range util.SortedMap(s.Aircraft) {
		if o == ac {
			continue
		}
		t := cabTrackOf(o)
		if t == nil {
			continue
		}
		k, ok := me.meets(t)
		if !ok {
			continue
		}
		r := rel{cs: cs}
		pushing := o.Cab.Phase <= CabPushed
		iMust := k.aBody || k.aIn < max(committed, 0)+c.Half+5 || c.Phase <= CabPushing && k.aIn < cabPushWay+c.Half
		theyMust := k.bBody || k.bIn < o.Cab.Half+5 || pushing && k.bIn < cabPushWay+o.Cab.Half ||
			!pushing && k.bIn-o.Cab.Half-cabPlanGap < cabStopFeet(o.Cab) && o.Cab.V > 0.5 ||
			o.Cab.Phase == CabLineUp || o.Cab.Phase == CabHoldShort && (o.Cab.LUAW || o.Cab.Takeoff) && !iMust ||
			o.Cab.Phase == CabRollout && o.Cab.Path != nil && !(k.aBody && o.Cab.V < 2) && k.bIn < o.Cab.Path.length()-o.Cab.S+o.Cab.Half
		switch {
		case iMust && theyMust:
			fail = true
			r.forced = util.Select(k.aBody && c.V < 1 && !(k.bBody && o.Cab.V < 1), mine, theirs)
		case iMust:
			r.forced = mine
		case theyMust:
			r.forced = theirs
		case k.same:
			r.want = s.cabTaxiETA(ac, k.aIn)+10 < s.cabTaxiETA(o, k.bIn)
		default:
			r.want = s.cabTaxiETA(ac, k.aOut+2*c.Half)+15 < s.cabTaxiETA(o, k.bIn)
		}
		rels = append(rels, r)
	}
	for i := range rels {
		byCS[rels[i].cs] = &rels[i]
	}
	w := s.cabWaiting()
	first := make(map[av.ADSBCallsign]bool)
	try := func(add ...av.ADSBCallsign) bool {
		var from []av.ADSBCallsign
		for cs := range first {
			from = append(from, cs)
		}
		from = append(from, add...)
		reach := cabReach(w, from...)
		for cs := range reach {
			if r := byCS[cs]; r != nil && r.forced == theirs {
				return false
			}
		}
		for cs := range reach {
			if byCS[cs] != nil {
				first[cs] = true
			}
		}
		return true
	}
	var forced []av.ADSBCallsign
	for _, r := range rels {
		if r.forced == mine {
			forced = append(forced, r.cs)
		}
	}
	if fail || !try(forced...) {
		if !force {
			back()
			return false
		}
		for _, cs := range forced {
			first[cs] = true
		}
	}
	for _, r := range rels {
		if r.forced == free && r.want && !first[r.cs] {
			// Only if those that wait for it can wait for this one, too.
			ok := true
			for cs := range cabReach(w, r.cs) {
				if q := byCS[cs]; q != nil && !first[cs] && !(q.forced == free && q.want) {
					ok = false
				}
			}
			if ok {
				try(r.cs)
			}
		}
	}
	cabDebug("PLAN %s phase %d at %.0f,%.0f S %.0f V %.0f committed %.0f force %v fail %v rels %+v first %v", ac.ADSBCallsign, c.Phase, c.P[0], c.P[1], c.S, c.V, committed, force, fail, rels, first)
	for _, r := range rels {
		if first[r.cs] {
			o := s.Aircraft[r.cs].Cab
			o.After = append(o.After, ac.ADSBCallsign)
		} else {
			c.After = append(c.After, r.cs)
		}
	}
	return true
}

// cabPlanStop is how far along its path a planned aircraft may go, and for
// whom it waits.
func (s *Sim) cabPlanStop(sf *Surface, ac *Aircraft) (float32, av.ADSBCallsign) {
	c := ac.Cab
	stop, by := float32(1e9), av.ADSBCallsign("")
	me := cabTrackOf(ac)
	if me == nil {
		return stop, by
	}
	c.After = slices.DeleteFunc(c.After, func(cs av.ADSBCallsign) bool {
		o, ok := s.Aircraft[cs]
		if !ok || o.Cab == nil {
			return true
		}
		t := cabTrackOf(o)
		if t == nil {
			return true
		}
		clr := cabClearance(me, t)
		for i, p := range me.pts {
			if me.d[i] <= 0 || p[0] < t.lo[0]-clr || p[0] > t.hi[0]+clr || p[1] < t.lo[1]-clr || p[1] > t.hi[1]+clr {
				continue
			}
			for _, q := range t.pts {
				if dx, dy := p[0]-q[0], p[1]-q[1]; dx*dx+dy*dy < clr*clr {
					if lim := c.S + me.d[i] - c.Half - cabPlanGap; lim < stop {
						stop, by = max(lim, c.S), cs
					}
					return false
				}
			}
		}
		return true // gone by
	})
	// The others on the surface without a plan, and the ones on the runway.
	for cs, o := range util.SortedMap(s.Aircraft) {
		if o == ac || o.Cab == nil || !o.Cab.onSurface() || o.Cab.Phase == CabParked || o.Cab.Phase == CabArrived || o.Cab.Phase == CabRoll {
			continue
		}
		if o.Cab.Planned {
			// Whatever the plans say, never into one that stands in front.
			if (o.Cab.V < 2 || o.Cab.Phase == CabPushing) && o.Cab.P.dist(c.P) < 700 && c.Path != nil {
				if d, off := c.Path.project(o.Cab.P, c.S); off < (c.Half+o.Cab.Half)*0.8 && d > c.S+2 {
					if lim := d - c.Half - o.Cab.Half - 20; lim < stop {
						stop, by = max(lim, c.S), cs
					}
				}
			}
			continue
		}
		if o.Cab.P.dist(c.P) > 1100 || c.Path == nil {
			continue
		}
		if d, off := c.Path.project(o.Cab.P, c.S); off < (c.Half+o.Cab.Half)*0.65 && d > c.S+2 && d < c.S+900 {
			if lim := d - c.Half - o.Cab.Half - 45; lim < stop {
				stop, by = max(lim, c.S), cs
			}
		}
	}
	// Nobody waits on a runway: before it, then.
	if c.Path != nil && (c.Phase == CabTaxi || c.Phase == CabTaxiIn) {
		for _, h := range c.Path.Holds {
			if at := h.D - c.Half - cabHoldGap; at > c.S-3 && stop > at && stop < sf.cabFarSide(c.Path, h)+c.Half+20 {
				stop = max(at, c.S)
			}
		}
	}
	return stop, by
}

// cabMayLineUp reports whether the way on to the runway is free of those
// that go first. One that holds short beside this one, and is not in the
// way, lets it by.
func (s *Sim) cabMayLineUp(ac *Aircraft) bool {
	c := ac.Cab
	if !c.Planned || s.KeyUpCab.UserGround {
		return true
	}
	me := cabTrackOf(ac)
	if me == nil {
		return true
	}
	for _, cs := range slices.Clone(c.After) {
		o, ok := s.Aircraft[cs]
		if !ok || o.Cab == nil {
			continue
		}
		t := cabTrackOf(o)
		if t == nil {
			continue
		}
		k, ok := me.meets(t)
		if !ok {
			continue
		}
		if o.Cab.Phase == CabLineUp || o.Cab.Phase == CabRollout || o.Cab.Phase == CabHoldShort && (o.Cab.LUAW || o.Cab.Takeoff) ||
			k.aBody || k.bBody || k.bIn < o.Cab.Half+5 || k.bIn-o.Cab.Half-cabPlanGap < cabStopFeet(o.Cab) && o.Cab.V > 0.5 || !s.cabGoFirst(ac, o) {
			return false
		}
	}
	return true
}

// cabFarSide is where a path that goes over a runway comes off it again.
func (sf *Surface) cabFarSide(p *SurfacePath, h PathHold) float32 {
	for i := range sf.Runways {
		if sf.Runways[i].ID != h.Runway {
			continue
		}
		in := false
		for d := h.D; d < h.D+2500 && d < p.length(); d += 40 {
			q, _ := p.at(d)
			on := sf.Runways[i].contains(q, 0)
			if in = in || on; in && !on {
				return d
			}
		}
	}
	return h.D
}

// cabPlanSwap lets an aircraft that waits for one that itself stands still,
// or is far off, go first after all, if nobody then waits in a circle.
func (s *Sim) cabPlanSwap(ac *Aircraft) {
	c := ac.Cab
	o, ok := s.Aircraft[c.BlockedBy]
	if !ok || o.Cab == nil || !slices.Contains(c.After, c.BlockedBy) {
		return
	}
	me, t := cabTrackOf(ac), cabTrackOf(o)
	if me == nil || t == nil {
		return
	}
	k, ok := me.meets(t)
	if !ok || k.aBody || k.bBody || k.bIn-o.Cab.Half-cabPlanGap < cabStopFeet(o.Cab) ||
		o.Cab.Phase == CabRollout || o.Cab.Phase == CabLineUp {
		return
	}
	mine, theirs := s.cabTaxiETA(ac, k.aOut+2*c.Half)-50, s.cabTaxiETA(o, k.bIn)
	if k.same {
		mine = s.cabTaxiETA(ac, k.aIn) - 50
	}
	if max(mine, 0)+15 > theirs {
		return
	}
	if s.cabGoFirst(ac, o) {
		c.Blocked, c.Held = 0, 0
	}
}

// cabGoFirst has an aircraft go before one it was to wait for, unless it
// waits for that one by way of somebody else, too.
func (s *Sim) cabGoFirst(ac, o *Aircraft) bool {
	w := s.cabWaiting()
	w[o.ADSBCallsign] = slices.DeleteFunc(w[o.ADSBCallsign], func(cs av.ADSBCallsign) bool { return cs == ac.ADSBCallsign })
	if cabReach(w, o.ADSBCallsign)[ac.ADSBCallsign] {
		return false
	}
	cabDebug("FIRST %s before %s", ac.ADSBCallsign, o.ADSBCallsign)
	ac.Cab.After = slices.DeleteFunc(ac.Cab.After, func(cs av.ADSBCallsign) bool { return cs == o.ADSBCallsign })
	o.Cab.After = append(o.Cab.After, ac.ADSBCallsign)
	return true
}

// cabPlanned is the way for an aircraft to the runway or to its stand that
// fits with everybody else's: the usual one, or the next best.
func (s *Sim) cabPlanned(cab *KeyUpCab, sf *Surface, ac *Aircraft, from FeetPt, hdg float32, anyWay bool, vias [][]string, goals map[int]float32, stand bool, committed float32) bool {
	c := ac.Cab
	against := s.cabOncoming(cab, sf, ac)
	avoid := make(map[PathEdge]bool)
	cab.avoidLocalTaxi(sf, avoid)
	local := len(avoid)
	var closed map[int]bool
	for round := range 4 {
		if round >= 2 {
			closed = s.cabStandingOn(sf, ac, from)
		}
		if round == 3 {
			// Turned around by a marshaller, if it stands on the taxiways.
			if committed > 0 || anyWay {
				break
			}
			anyWay = true
		}
		for _, via := range vias {
			// An aircraft at its gate can wait for its plan: not too many of
			// them in one second.
			if c.Phase == CabParked {
				if now := s.State.SimTime; cab.planned != now {
					cab.planned, cab.plans = now, 0
				}
				if cab.plans++; cab.plans > 6 {
					return false
				}
			}
			p := sf.Route(RouteRequest{From: from, Heading: hdg, AnyWay: anyWay, Via: via, Goals: goals, Stand: stand, Against: against, Closed: closed})
			if p == nil || p.alongRunway() > 400 {
				continue // across a runway, but not down it
			}
			if !stand {
				p.Up = sf.cabUpPoints(p, c.Runway, c.Half)
			}
			if s.cabPlan(ac, p, committed, c.Phase == CabClear && s.State.SimTime.Sub(c.Since) > 300*time.Second) {
				c.Via = via
				return true
			}
			// Not over the same pieces again, past the first ones.
			for i, e := range p.Edges {
				if i > 1 && i+2 < len(p.Edges) {
					avoid[PathEdge{Edge: e.Edge, Forward: !e.Forward}] = true
				}
			}
		}
		against = util.Select(len(avoid) > local, avoid, against)
	}
	return false
}

// alongRunway is how much of a path is on the centerline of a runway, feet.
func (sp *SurfacePath) alongRunway() float32 {
	d := float32(0)
	for i, n := range sp.Names {
		if n.Name == "RWY" {
			end := sp.length()
			if i+1 < len(sp.Names) {
				end = sp.Names[i+1].D
			}
			d += end - n.D
		}
	}
	return d
}

// cabStandingOn are the pieces of taxiway others stand still on.
func (s *Sim) cabStandingOn(sf *Surface, ac *Aircraft, from FeetPt) map[int]bool {
	closed := make(map[int]bool)
	for _, o := range s.Aircraft {
		if o == ac || o.Cab == nil || !o.Cab.onSurface() || o.Cab.V > 1 || o.Cab.Phase == CabParked || o.Cab.Phase == CabArrived || o.Cab.P.dist(from) > 4000 {
			continue
		}
		for i := range sf.Edges {
			if _, off, _ := sf.Edges[i].nearest(o.Cab.P); off < 50 {
				closed[i] = true
			}
		}
	}
	return closed
}

// cabPlanRunway plans the way to the runway.
func (s *Sim) cabPlanRunway(cab *KeyUpCab, sf *Surface, ac *Aircraft, from FeetPt, hdg float32, anyWay bool) bool {
	c := ac.Cab
	if c.Runway == "" {
		c.Runway = s.cabVFRRunway(cab, ac)
	}
	vias := [][]string{nil}
	goals := sf.HoldGoals(c.Runway, nil)
	if st := sf.stand(c.Stand); st != nil {
		if std := cabStandardVias(cab.Airport, st.Ramp, c.Runway, false); len(std) > 0 {
			if g := sf.HoldGoals(c.Runway, std[0]); len(g) > 0 {
				goals = g
				vias = append(std, nil)
			}
		}
	}
	return s.cabPlanned(cab, sf, ac, from, hdg, anyWay, vias, goals, false, 0)
}

// cabPlanStand plans the way to the stand.
func (s *Sim) cabPlanStand(cab *KeyUpCab, sf *Surface, ac *Aircraft, from FeetPt, hdg, committed float32) bool {
	c := ac.Cab
	for range 4 {
		if sf.stand(c.Stand) == nil {
			st := s.cabStandFor(cab, sf, c.Kind, string(ac.ADSBCallsign), c.Size)
			if st == nil {
				st = &sf.Stands[s.Rand.Intn(len(sf.Stands))]
			}
			c.Stand = st.ID
		}
		st := sf.stand(c.Stand)
		vias := append(cabStandardVias(cab.Airport, st.Ramp, c.Runway, true), nil)
		if s.cabPlanned(cab, sf, ac, from, hdg, false, vias, map[int]float32{st.Node: 0}, true, committed) {
			return true
		}
		c.Stand = ""
	}
	return false
}

// cabPlanPartial plans the way on of an arrival that local sent a part of
// the way, over a runway for instance. Without it the sim's ground, which
// gets it on the other side, would in the meantime send somebody the other
// way down the same taxiway.
func (s *Sim) cabPlanPartial(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	if cab.UserGround || c.Path == nil {
		return
	}
	end, hdg := c.Path.at(c.Path.length())
	if !s.cabPlanStand(cab, sf, ac, end, hdg, c.Path.length()) {
		s.cabPlan(ac, nil, c.Path.length(), true)
	}
}

// cabMayPush plans the whole way of an aircraft before its push, and holds
// it at the gate while somebody is about to come by.
func (s *Sim) cabMayPush(cab *KeyUpCab, sf *Surface, ac *Aircraft) bool {
	c := ac.Cab
	now := s.State.SimTime
	if now.Before(c.PlanAt) {
		return false
	}
	c.PlanAt = now.Add(time.Duration(6+s.Rand.Intn(5)) * time.Second)
	st := sf.stand(c.Stand)
	if st == nil || !s.cabRoomOnTaxiways(ac) {
		return false
	}
	join := sf.Nodes[st.Join]
	for _, o := range s.Aircraft {
		if o == ac || o.Cab == nil {
			continue
		}
		t := cabTrackOf(o)
		if t == nil {
			continue
		}
		clr := (c.Half + o.Cab.Half) * 0.85
		for i, p := range t.pts {
			if (p.dist(join) < clr+c.Half*0.5 || p.dist(c.P) < clr*1.25) && (t.d[i] <= o.Cab.Half || s.cabTaxiETA(o, t.d[i]) < 165) {
				return false
			}
		}
	}
	back := s.cabPlanKeep(ac)
	if !s.cabPlanRunway(cab, sf, ac, join, c.Hdg, true) {
		return false
	}
	// Not if two or more that taxi already would have to wait for its push
	// and its engines: a little later, then.
	behind := 0
	for _, o := range s.Aircraft {
		if o.Cab != nil && o.Cab.Phase != CabParked && slices.Contains(o.Cab.After, ac.ADSBCallsign) {
			behind++
		}
	}
	if c.PushHeld < 40 && behind >= 2 {
		c.PushHeld++
		back()
		return false
	}
	return true
}

// cabRoomOnTaxiways reports whether the taxiways can hold another departure
// for the runway.
func (s *Sim) cabRoomOnTaxiways(ac *Aircraft) bool {
	n := 0
	for _, o := range s.Aircraft {
		if o != ac && o.Cab != nil && o.Cab.Runway == ac.Cab.Runway && o.Cab.Runway != "" &&
			o.Cab.Phase >= CabPushing && o.Cab.Phase <= CabHoldShort {
			n++
		}
	}
	return n < 7
}

// cabPlanUpdate lets aircraft that wait go first if that is better, and
// finds another way for one that waits long.
func (s *Sim) cabPlanUpdate(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	if !c.Planned || c.Path == nil || c.Phase != CabTaxi && c.Phase != CabTaxiIn {
		return
	}
	wait := max(c.Blocked, c.Held)
	if wait >= 12 && wait%6 == 0 {
		s.cabPlanSwap(ac)
	}
	if wait >= 150 && wait%40 == 0 {
		old, oldS, stand, via, phase := c.Path, c.S, c.Stand, c.Via, c.Phase
		back := s.cabPlanKeep(ac)
		// It stands still: from here, along the way it faces.
		c.Path, c.Phase = nil, CabPushed
		ok := false
		if st := sf.stand(c.Stand); phase == CabTaxiIn && st != nil {
			ok = s.cabPlanned(cab, sf, ac, c.P, c.Hdg, false, [][]string{nil}, map[int]float32{st.Node: 0}, true, 0)
		} else if phase == CabTaxi {
			ok = s.cabPlanRunway(cab, sf, ac, c.P, c.Hdg, false)
		}
		c.Phase = phase
		if ok {
			c.Path, c.S, c.Next, c.Blocked, c.Held, c.Cross = c.Next, 0, nil, 0, 0, nil
			return
		}
		c.Path, c.S, c.Stand, c.Via = old, oldS, stand, via
		back()
	}
}

// cabTakeExit gives a landing aircraft a turnoff and the way on from there.
func (s *Sim) cabTakeExit(cab *KeyUpCab, sf *Surface, ac *Aircraft, e cabExit, force bool) bool {
	c := ac.Cab
	p := *e.path
	p.Pts, p.Holds = slices.Clone(p.Pts), nil
	p.computeCum()
	oldPath, oldS := c.Path, c.S
	c.Path, c.S = &p, 0
	end, hdg := p.at(p.length())
	// On past the hold line, until the tail is clear of it, along its way to
	// the stand.
	past := 2*c.Half + 45
	ok := s.cabPlanStand(cab, sf, ac, end, hdg, p.length()+past)
	if ok {
		if n := c.Next; len(n.Holds) > 0 {
			past = min(past, max(n.Holds[0].D-c.Half-cabHoldGap, 20))
		}
		c.Next = p.take(c.Next, past)
	} else {
		sf.extendPath(&p, past)
	}
	p.Holds = []PathHold{{D: e.hold, Runway: sf.StripOf(c.Runway), Twy: e.twy}}
	if !ok && force {
		cab.Counts.Unplanned++
		ok = s.cabPlan(ac, nil, p.length(), true)
	}
	if !ok {
		c.Path, c.S = oldPath, oldS
		return false
	}
	c.ExitTwy = util.Select(e.twy != "", e.twy, c.ExitTwy)
	return true
}

// take moves the first d feet of a path to the end of this one, and returns
// the rest.
func (sp *SurfacePath) take(next *SurfacePath, d float32) *SurfacePath {
	l := next.length()
	if d = min(d, l); d <= 0 {
		return next
	}
	at, _ := next.at(d)
	rest := &SurfacePath{Pts: []FeetPt{at}, Up: next.Up}
	for i, p := range next.Pts {
		if next.Cum[i] < d-0.5 {
			sp.Pts = append(sp.Pts, p)
		} else if next.Cum[i] > d+0.5 {
			rest.Pts = append(rest.Pts, p)
		}
	}
	if len(rest.Pts) == 1 {
		rest.Pts = append(rest.Pts, at)
	}
	base := sp.length()
	sp.Pts = append(sp.Pts, at)
	sp.computeCum()
	rest.computeCum()
	for _, n := range next.Names {
		if n.D < d {
			sp.Names = append(sp.Names, PathName{D: base + n.D, Name: n.Name})
			rest.Names = []PathName{{D: 0, Name: n.Name}}
		}
	}
	for _, n := range next.Names {
		if n.D >= d {
			rest.Names = append(rest.Names, PathName{D: n.D - d, Name: n.Name})
		}
	}
	for _, h := range next.Holds {
		if h.D >= d {
			rest.Holds = append(rest.Holds, PathHold{D: h.D - d, Runway: h.Runway, Twy: h.Twy})
		}
	}
	for _, e := range next.Edges {
		rest.Edges = append(rest.Edges, PathEdge{D: max(e.D-d, 0), Edge: e.Edge, Forward: e.Forward})
	}
	return rest
}

// cabGroundWorks reports whether the sim's ground works, and aircraft move
// by plans.
func (cab *KeyUpCab) cabGroundWorks() bool { return !cab.UserGround }
