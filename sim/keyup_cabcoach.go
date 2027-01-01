// sim/keyup_cabcoach.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: what the coach watches in the tower cab (Sam, 31-12). These pause
// the sim, as a loss of separation does (keyup_separation.go), with a
// rewind or Continue:
//
//   - two aircraft head to head on a taxiway with no way out between them.
//     Continue takes one of them away, an arrival if there is one;
//   - two aircraft that touch on the ground; the same;
//   - the runway alerts of the ASDE-X's safety logic: an arrival close in
//     with somebody on the runway (Continue sends it around), a takeoff
//     toward somebody on the runway (Continue stops it);
//   - a loss of separation in the air (Continue goes on).
//
// The rest are hints in the coach window: aircraft that will meet head to
// head while there is still a way out, traffic that was not given with a
// line up and wait, wake turbulence, and what the SOP wants after a
// go-around and at a crossing (keyup_cabline.go).

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/util"
)

// CabResolve is what Continue does.
type CabResolve struct {
	Do       string // "REMOVE", "GOAROUND", "ABORT"
	Callsign av.ADSBCallsign
}

// cabPause pauses the sim and tells the client what happened.
func (s *Sim) cabPause(cab *KeyUpCab, a, b *Aircraft, los KeyUpLOS, resolve *CabResolve) {
	los.A, los.B = string(a.ADSBCallsign), string(b.ADSBCallsign)
	los.When = s.State.SimTime.Time().UTC().Format("1504:05") + "z"
	los.RewindTo = float32(s.KeyUpRewindAvailable(2*time.Minute) / time.Second)
	cab.Resolve = resolve
	text, _ := json.Marshal(los)
	if s.cabCheckOnly != nil {
		s.cabCheckOnly(los)
		return
	}
	if s.KeyUpShared {
		cab.Resolve = nil
		if key := los.Title + los.A + los.B; !cab.Warned[key] {
			cab.Warned[key] = true
			s.keyUpLOSHint(cab.posFor(a), los)
		}
		return
	}
	s.State.Paused = true
	s.keyUpLOSActive = true
	s.eventStream.Post(Event{
		Type:         KeyUpLossOfSeparationEvent,
		ADSBCallsign: a.ADSBCallsign,
		ToController: cab.posFor(a),
		WrittenText:  string(text),
		WaypointInfo: []math.Point2LL{a.Position(), b.Position()},
	})
}

// cabResolve does what Continue promised.
func (s *Sim) cabResolve() {
	cab, sf := s.KeyUpCab, s.cabSurface()
	if cab == nil || sf == nil || cab.Resolve == nil {
		return
	}
	r := cab.Resolve
	cab.Resolve = nil
	ac, ok := s.Aircraft[r.Callsign]
	if !ok || ac.Cab == nil {
		return
	}
	switch r.Do {
	case "REMOVE":
		s.cabRemove(ac, DeleteCulled)
	case "GOAROUND":
		if ac.Cab.Phase == CabFinal || ac.Cab.Phase == CabVFR && ac.Cab.Air.Leg == LegFinal {
			s.cabGoAround(cab, sf, ac, "TWR")
			s.cabSay(ac, "GA", 0, "[going around|on the go]")
		}
	case "ABORT":
		if ac.Cab.Phase == CabRoll && ac.Cab.V < 100 {
			ac.Cab.Abort = true
			s.cabSay(ac, "ABORT", 0, "[aborting takeoff|rejecting the takeoff], runway {rwy}", ac.Cab.Runway)
		}
	}
}

// cabGoes is the one of two aircraft that Continue takes away: preferably an
// arrival, which is nearly done (Sam, 31-12), else the one that came last.
func cabGoes(a, b *Aircraft) *Aircraft {
	aa, ba := a.IsArrival(), b.IsArrival()
	if aa != ba {
		return util.Select(aa, a, b)
	}
	return util.Select(a.Cab.Since.After(b.Cab.Since), a, b)
}

// cabCheck runs once a second.
func (s *Sim) cabCheck(cab *KeyUpCab, sf *Surface) {
	if s.keyUpLOSActive || s.State.Paused || s.prespawn || !cab.UserGround && !cab.UserTower && s.cabCheckOnly == nil {
		return
	}
	if cab.Facing == nil {
		cab.Facing = make(map[string]Time)
	}
	if cab.Warned == nil {
		cab.Warned = make(map[string]bool)
	}
	var acs []*Aircraft
	for _, ac := range util.SortedMap(s.Aircraft) {
		if ac.Cab != nil && ac.Cab.Phase != CabParked && ac.Cab.Phase != CabArrived {
			acs = append(acs, ac)
		}
	}
	all := s.cabCheckOnly != nil
	if cab.UserTower || cab.UserGround || all {
		if s.cabRunwayAlert(cab, sf, acs) {
			return
		}
	}
	facing := make(map[string]Time)
	// Two aircraft that both belong to the sim's controllers are none of the
	// controller's business (Sam, 1-1).
	mine := func(ac *Aircraft) bool {
		return all || cab.user(TCP(ac.ControllerFrequency)) || cab.user(ac.Cab.SwitchTo)
	}
	for i, a := range acs {
		for _, b := range acs[i+1:] {
			if !mine(a) && !mine(b) {
				continue
			}
			if a.Cab.onSurface() && b.Cab.onSurface() {
				if s.cabTouching(sf, a, b) && (cab.UserGround || all || sf.onRunway(a.Cab.P) || sf.onRunway(b.Cab.P)) {
					goes := cabGoes(a, b)
					s.cabPause(cab, a, b, KeyUpLOS{Title: "Collision on the ground", Surface: true,
						Detail: fmt.Sprintf("On %s.", cabPlaceName(sf, a)), Kind: "Ground", Rule: "7110.65 3-1-3, 3-7-1",
						Go: "Continue removes " + string(goes.ADSBCallsign)}, &CabResolve{"REMOVE", goes.ADSBCallsign})
					return
				}
				if (cab.UserGround || all) && s.cabHeadOn(cab, sf, a, b, facing) {
					return
				}
			} else if !a.Cab.onSurface() && !b.Cab.onSurface() && (cab.UserTower || all) && s.cabAirCheck(cab, sf, a, b, facing) {
				return
			}
		}
	}
	cab.Facing = facing
	if !all {
		s.cabHints(cab, sf, acs)
	}
}

func (sf *Surface) onRunway(p FeetPt) bool {
	return slices.ContainsFunc(sf.Runways, func(r SurfaceRunway) bool { return r.contains(p, 0) })
}

func cabPlaceName(sf *Surface, ac *Aircraft) string {
	c := ac.Cab
	if c.Path != nil {
		if n := c.Path.nameAt(c.S); n != "" && n != "RWY" {
			return "taxiway " + n
		}
	}
	for i := range sf.Runways {
		if sf.Runways[i].contains(c.P, 0) {
			return "runway " + sf.Runways[i].ID
		}
	}
	return "the ramp"
}

// cabTouching reports whether two aircraft on the surface touch, off the
// parking positions.
func (s *Sim) cabTouching(sf *Surface, a, b *Aircraft) bool {
	ac, bc := a.Cab, b.Cab
	if ac.P.dist(bc.P) > (ac.Half+bc.Half)*0.5 || ac.V < 3 && bc.V < 3 ||
		ac.Ignore == b.ADSBCallsign || bc.Ignore == a.ADSBCallsign {
		return false
	}
	pushing := func(c *KeyUpCabAC) bool { return c.Phase == CabPushing || c.Phase == CabPushed }
	return !pushing(ac) && !pushing(bc) && !sf.OnApron(ac.P)
}

// cabFacing reports whether a and b are on their way through each other on
// a taxiway, how far apart they are, and at which taxiways one of them can
// still turn off.
func (s *Sim) cabFacing(sf *Surface, a, b *Aircraft) (gap float32, ways []string, facing bool) {
	c, o := a.Cab, b.Cab
	if c.Path == nil || c.P.dist(o.P) > 3000 {
		return
	}
	d, off := c.Path.project(o.P, c.S)
	if off > 45 || d <= c.S+20 || d-c.S > 3200 {
		return
	}
	if _, h := c.Path.at(d); cabAbs(turnFrom(h, o.Hdg)) < 125 {
		return
	}
	if o.Path != nil && o.S < o.Path.length()-60 {
		if back, off := o.Path.project(c.P, o.S); off > 45 || back <= o.S+20 {
			return
		}
	} else if o.V > 1 {
		return
	}
	mid := (c.S + d) / 2
	if n := c.Path.nameAt(mid); n == "" || n == "RWY" {
		return // the ramps sort it out themselves
	}
	// The taxiways that leave the way between them.
	for i := range sf.Nodes {
		if len(sf.adj[i]) < 3 {
			continue
		}
		nd, noff := c.Path.project(sf.Nodes[i], c.S)
		if noff > 8 || nd <= c.S || nd >= d {
			continue
		}
		_, h := c.Path.at(nd + 1)
		forA := nd > c.S+35 && nd < d-o.Half-c.Half*0.55-60
		forB := nd < d-35 && nd > c.S+c.Half+o.Half*0.55+60
		for _, l := range sf.adj[i] {
			e := &sf.Edges[l.edge]
			end := sf.Nodes[e.endNode(l.forward)]
			if e.Runway != "" || len(sf.adj[e.endNode(l.forward)]) < 2 {
				continue
			}
			if _, eoff := c.Path.project(end, 0); eoff < 70 {
				continue
			}
			if rw, ok := sf.holdAt[i]; ok && sf.leadsOn(rw, i, e, l.forward) {
				continue
			}
			t := e.startHeading(l.forward)
			if forA && cabAbs(turnFrom(h, t)) <= 110 || forB && cabAbs(turnFrom(feetHeadingRev(h), t)) <= 110 {
				name := e.Name
				for _, l2 := range sf.adj[e.endNode(l.forward)] {
					if name == "" {
						name = sf.Edges[l2.edge].Name
					}
				}
				if name != "" && !slices.Contains(ways, name) {
					ways = append(ways, name)
				}
			}
		}
	}
	return d - c.S - c.Half - o.Half, ways, true
}

// cabHeadOn looks at two aircraft that taxi toward each other.
func (s *Sim) cabHeadOn(cab *KeyUpCab, sf *Surface, a, b *Aircraft, facing map[string]Time) bool {
	now := s.State.SimTime
	taxi := func(c *KeyUpCabAC) bool {
		return c.Phase == CabTaxi || c.Phase == CabTaxiIn || c.Phase == CabHoldShort || c.Phase == CabClear
	}
	if !taxi(a.Cab) || !taxi(b.Cab) || a.Cab.V < 1 && b.Cab.V < 1 && a.Cab.BlockedBy != b.ADSBCallsign && b.Cab.BlockedBy != a.ADSBCallsign {
		return false
	}
	gap, ways, ok := s.cabFacing(sf, a, b)
	if !ok {
		if gap, ways, ok = s.cabFacing(sf, b, a); !ok {
			return false
		}
	}
	key := string(a.ADSBCallsign) + "|" + string(b.ADSBCallsign)
	since, seen := cab.Facing[key]
	if !seen {
		since = now
	}
	facing[key] = since
	where := cabPlaceName(sf, util.Select(a.Cab.Path != nil, a, b))
	if len(ways) > 0 {
		if now.Sub(since) > 6*time.Second && !cab.Warned[key] {
			cab.Warned[key] = true
			slices.Sort(ways)
			s.cabHint(cab, a, fmt.Sprintf("%s and %s: head to head on %s, one of them can still turn off at %s", a.ADSBCallsign, b.ADSBCallsign, where,
				strings.Join(ways[:min(len(ways), 4)], ", ")))
		}
		return false
	}
	if now.Sub(since) < 3*time.Second {
		return false
	}
	goes := cabGoes(a, b)
	s.cabPause(cab, a, b, KeyUpLOS{Title: "Head to head", Surface: true, Kind: "Ground", Rule: "7110.65 3-7-2",
		Detail: fmt.Sprintf("On %s, %d ft apart. No taxiway between them to turn off.", where, max(int(gap/50)*50, 0)),
		Go:     "Continue removes " + string(goes.ADSBCallsign)}, &CabResolve{"REMOVE", goes.ADSBCallsign})
	return true
}

func (s *Sim) cabHint(cab *KeyUpCab, ac *Aircraft, text string) {
	if s.cabCheckOnly != nil {
		s.cabCheckOnly(KeyUpLOS{Title: "hint", Detail: text})
		return
	}
	s.keyUpCoachHint(cab.posFor(ac), text)
}

// cabRunwayAlert is the safety logic of the ASDE-X, for what the controller
// answers for. It is a little slower than the display: someone who will be
// off the runway in time does not stop the sim.
func (s *Sim) cabRunwayAlert(cab *KeyUpCab, sf *Surface, acs []*Aircraft) bool {
	mine := func(occ *Aircraft) bool {
		// With the sim as local only a crossing of the controller's counts.
		return cab.UserTower || s.cabCheckOnly != nil || (occ.Cab.Phase == CabTaxi || occ.Cab.Phase == CabTaxiIn) && cab.user(TCP(occ.ControllerFrequency))
	}
	for _, ac := range acs {
		c := ac.Cab
		rw, thr, far, ok := sf.RunwayEnd(c.Runway)
		if !ok {
			continue
		}
		u := far.sub(thr).scale(1 / rw.length())
		final := c.Phase == CabFinal || c.Phase == CabVFR && c.Air.Leg == LegFinal
		switch {
		case final:
			out := -c.P.sub(thr).dot(u)
			if out > 3460 || out < 0 || c.V < 30 {
				c.Alert = 0
				continue
			}
			left := out / (c.V * fpsPerKnot)
			var occ *Aircraft
			for _, o := range s.cabOnRunway(sf, rw.ID) {
				oc := o.Cab
				if o == ac || !mine(o) || oc.Phase == CabRoll && oc.V > 40 {
					continue
				}
				if oc.Phase == CabRollout && oc.Path != nil && len(oc.Path.Holds) > 0 &&
					(oc.Path.Holds[0].D+oc.Half-oc.S)/(max(oc.V, 12)*fpsPerKnot) < left+1 {
					continue // off in time
				}
				if (oc.Phase == CabTaxi || oc.Phase == CabTaxiIn) && oc.V > 6 && s.cabClearIn(rw, oc) < left-3 {
					continue
				}
				occ = o
			}
			if occ == nil {
				c.Alert = 0
				continue
			}
			if c.Alert++; c.Alert < 3 {
				continue
			}
			c.Alert = 0
			s.cabPause(cab, ac, occ, KeyUpLOS{Title: "Runway " + c.Runway + " occupied", Surface: true, Kind: "Safety logic", Rule: "7110.65 3-10-3",
				Detail: fmt.Sprintf("%s was %.1f NM from the threshold with %s on the runway.", ac.ADSBCallsign, out/feetPerNM, occ.ADSBCallsign),
				Go:     "Continue sends " + string(ac.ADSBCallsign) + " around"}, &CabResolve{"GOAROUND", ac.ADSBCallsign})
			return true

		case c.Phase == CabRoll && c.V > 30 && !c.Abort:
			for _, o := range s.cabOnRunway(sf, rw.ID) {
				oc := o.Cab
				ahead := oc.P.sub(c.P).dot(u)
				if o == ac || !mine(o) || ahead < 0 || oc.Phase == CabRoll && oc.V > c.V ||
					(oc.Phase == CabTaxi || oc.Phase == CabTaxiIn) && oc.V > 6 && s.cabClearIn(rw, oc) < ahead/(max(c.V, 80)*fpsPerKnot)-3 {
					continue
				}
				if c.Alert++; c.Alert < 3 {
					break
				}
				c.Alert = 0
				los := KeyUpLOS{Title: "Runway " + c.Runway + " occupied", Surface: true, Kind: "Safety logic", Rule: "7110.65 3-9-6",
					Detail: fmt.Sprintf("%s was taking off with %s on the runway ahead of it.", ac.ADSBCallsign, o.ADSBCallsign),
					Go:     "Continue stops the takeoff"}
				s.cabPause(cab, ac, o, los, &CabResolve{"ABORT", ac.ADSBCallsign})
				return true
			}
		}
	}
	return false
}

// cabClearIn is how many seconds a crossing aircraft still needs to be off
// the runway.
func (s *Sim) cabClearIn(rw *SurfaceRunway, c *KeyUpCabAC) float32 {
	if c.Path == nil {
		return 99
	}
	for d := c.S; d < c.S+900 && d < c.Path.length(); d += 20 {
		if p, _ := c.Path.at(d); !rw.contains(p, c.Half) {
			return (d - c.S) / (max(c.V, 8) * fpsPerKnot)
		}
	}
	return 99
}

///////////////////////////////////////////////////////////////////////////
// In the air

// cabAirCheck is the tower's separation in the air. In visual conditions
// the tower separates what it sees (7110.65 7-2-1): then only aircraft that
// nearly meet count, and what departure gets has to have radar separation.
func (s *Sim) cabAirCheck(cab *KeyUpCab, sf *Surface, a, b *Aircraft, facing map[string]Time) bool {
	ac, bc := a.Cab, b.Cab
	dist := ac.P.dist(bc.P) / feetPerNM
	vert := math.Abs(ac.Alt - bc.Alt)
	if dist > 4 || !cab.user(TCP(a.ControllerFrequency)) && !cab.user(TCP(b.ControllerFrequency)) && s.cabCheckOnly == nil {
		return false
	}
	if ac.Air.Follow == b.ADSBCallsign || bc.Air.Follow == a.ADSBCallsign || keyUpVisualSeparated(a, b) {
		return false
	}
	parallel := ac.Runway != "" && bc.Runway != "" && sf.StripOf(ac.Runway) != sf.StripOf(bc.Runway) && cabAbs(turnFrom(ac.Hdg, bc.Hdg)) < 35
	same := ac.Runway != "" && sf.StripOf(ac.Runway) == sf.StripOf(bc.Runway)
	aIFR, bIFR := a.FlightRules == av.FlightRulesIFR, b.FlightRules == av.FlightRulesIFR
	m := keyUpSepMinima{lat: 0.12, vert: 350, required: "visual separation", rule: "7110.65 7-2-1, 7-9-4",
		kind: util.Select(aIFR, "IFR", "VFR") + "/" + util.Select(bIFR, "IFR", "VFR")}
	low := ac.P.len() < 2.5*feetPerNM || bc.P.len() < 2.5*feetPerNM
	vmc := s.cabVMC(cab)
	leaves := func(c *KeyUpCabAC) bool { return c.Phase == CabClimb || c.Phase == CabGoAround }
	switch {
	case parallel && ac.Phase == CabFinal && bc.Phase == CabFinal, parallel && low:
		return false // each on its own final or climbing out

	case aIFR && bIFR && leaves(ac) && leaves(bc) && (!vmc || !low) && ac.P.len() < 6*feetPerNM && bc.P.len() < 9*feetPerNM:
		if math.HeadingDifference(ac.Hdg, bc.Hdg) >= 15 {
			m = keyUpSepMinima{lat: 1, vert: 1000, required: "1 NM diverging by 15 degrees, or 1,000 ft", rule: "7110.65 5-8-3", kind: "IFR/IFR"}
		} else {
			m = keyUpSepMinima{lat: 3, vert: 1000, required: "3 NM or 1,000 ft", rule: "7110.65 5-5-4", kind: "IFR/IFR"}
		}

	case aIFR && bIFR && same && ac.Phase == CabFinal && bc.Phase == CabFinal:
		if vmc {
			return false // the runway separation counts
		}
		m = keyUpSepMinima{lat: 2.5, required: "2.5 NM on final", rule: "7110.65 5-5-4", kind: "IFR/IFR"}

	case aIFR && bIFR && !vmc && (ac.Phase == CabFinal && leaves(bc) || bc.Phase == CabFinal && leaves(ac)):
		m = keyUpSepMinima{lat: 2, vert: 1000, required: "2 NM between an arrival and a departure", rule: "7110.65 5-8-4", kind: "IFR/IFR"}
	}
	if dist >= m.lat || m.vert != 0 && vert >= m.vert {
		return false
	}
	key := "air " + string(a.ADSBCallsign) + "|" + string(b.ADSBCallsign)
	now := s.State.SimTime
	since, seen := cab.Facing[key]
	if !seen {
		since = now
	}
	facing[key] = since
	if now.Sub(since) < util.Select(m.lat < 1, 2*time.Second, keyUpLOSPersist) || cab.Warned[key] {
		return false
	}
	cab.Warned[key] = true
	s.cabPause(cab, a, b, KeyUpLOS{Dist: dist, Vert: vert, Required: m.required, Rule: m.rule, Kind: m.kind}, nil)
	return true
}

///////////////////////////////////////////////////////////////////////////
// Hints

// cabIdentifies checks that the controller says who they are on the first
// transmission (7110.65 2-4-8). To a VFR aircraft in the air that is what
// makes it two-way radio communication (Sam, 1-1), so for those each time;
// about the others one hint a session is enough.
func (s *Sim) cabIdentifies(tcw TCW, ac *Aircraft, transcript string) {
	cab, c := s.KeyUpCab, ac.Cab
	pos := TCP(ac.ControllerFrequency)
	if cab == nil || strings.TrimSpace(transcript) == "" || !cab.user(pos) || !s.TCWControlsPosition(tcw, ac.ControllerFrequency) || c.told("ID "+string(pos)) {
		return
	}
	c.Told["ID "+string(pos)] = s.State.SimTime
	ctrl := s.State.Controllers[ControlPosition(pos)]
	if ctrl == nil || ctrl.RadioName == "" || keyUpSaysFacility(strings.ToLower(transcript), ctrl.RadioName) {
		return
	}
	if cab.Warned == nil {
		cab.Warned = make(map[string]bool)
	}
	switch vfr := ac.FlightRules == av.FlightRulesVFR && !c.onSurface(); {
	case vfr:
		s.cabHint(cab, ac, fmt.Sprintf("%s: say \"%s\" on your first transmission, two-way radio communication starts with it (7110.65 2-4-8)", ac.ADSBCallsign, ctrl.RadioName))
	case !cab.Warned["ID"]:
		cab.Warned["ID"] = true
		s.cabHint(cab, ac, fmt.Sprintf("%s: on the first transmission to an aircraft, say \"%s\" (7110.65 2-4-8)", ac.ADSBCallsign, ctrl.RadioName))
	}
}

func (s *Sim) cabHints(cab *KeyUpCab, sf *Surface, acs []*Aircraft) {
	now := s.State.SimTime
	once := func(ac *Aircraft, what string) bool {
		key := string(ac.ADSBCallsign) + " " + what
		if cab.Warned[key] {
			return false
		}
		cab.Warned[key] = true
		return true
	}
	if !cab.UserTower {
		return
	}
	for _, ac := range acs {
		c := ac.Cab
		if t, ok := c.Told["LUAW"]; ok && now.Sub(t) < 3*time.Second && now.Sub(t) >= time.Second {
			d := s.cabNextArrival(sf, sf.StripOf(c.Runway))
			if tr, said := c.Told["TRF"]; d < 6 && (!said || now.Sub(tr) > 20*time.Second) && once(ac, "LUAW "+c.Runway) {
				s.cabHint(cab, ac, fmt.Sprintf("%s: line up and wait without the traffic on a %d mile final (7110.65 3-9-4)", ac.ADSBCallsign, max(int(d+0.5), 1)))
			}
		}
		if t, ok := c.Told["TKO"]; ok && now.Sub(t) < 3*time.Second && now.Sub(t) >= time.Second {
			if w := s.cabWakeFor(cab, sf, ac); w.left > 25*time.Second && once(ac, "wake") {
				cwt := db.DB.AircraftPerformance[ac.AircraftType].Category.CWT
				from := ""
				if w.parallel != "" {
					from = " from runway " + cab.runwayName(sf, w.parallel)
				}
				rule := "3-9-6"
				if w.intersection {
					from, rule = from+", intersection departure", "3-9-7"
				}
				s.cabHint(cab, ac, fmt.Sprintf("%s: %d minutes behind %s%s for wake turbulence, category %s behind %s (7110.65 %s)", ac.ADSBCallsign,
					int(w.need.Minutes()+0.5), w.last.Callsign, from, cwt, w.last.CWT, rule))
			}
			_, heading := c.Told["HDG"]
			if first := s.cabFirstFix(ac); first != "" && c.RNAVTo != first && !heading && once(ac, "rnav") {
				s.cabHint(cab, ac, fmt.Sprintf("%s: an RNAV departure, say its first waypoint with the takeoff clearance: \"RNAV to %s, runway %s, cleared for takeoff\" (%s)",
					ac.ADSBCallsign, first, c.Runway, cab.at().SOP.RNAV))
			}
			if !cab.cabReleased(ac) && once(ac, "release") {
				s.cabHint(cab, ac, string(ac.ADSBCallsign)+": cleared for takeoff without a release. After a go-around departures wait until "+
					s.cabDepName()+" releases them ("+cab.at().SOP.GoAround+")")
			}
		}
		if c.Phase == CabGoAround && now.Sub(c.Since) > 45*time.Second && cab.user(TCP(ac.ControllerFrequency)) {
			_, heading := c.Told["RH"]
			if _, ok := c.Told["HDG"]; ok {
				heading = true
			}
			if (!heading || c.Air.Alt == 0) && once(ac, "GA") {
				s.cabHint(cab, ac, string(ac.ADSBCallsign)+": give a go-around runway heading and "+av.FormatAltitude(cab.at().GoAround)+" ("+cab.at().SOP.GoAround+")")
			} else if _, ok := c.Told["GACOORD"]; !ok && !cab.Combined && now.Sub(c.Since) > 70*time.Second && once(ac, "GACOORD") {
				s.cabHint(cab, ac, string(ac.ADSBCallsign)+": tell "+s.cabDepName()+" about the go-around on the landline ("+cab.at().SOP.GoAround+")")
			}
		}
	}
}
