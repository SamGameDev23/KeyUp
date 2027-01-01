// sim/keyup_cabradio.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: what is said in the tower cab: the calls of the pilots, and what
// they do with, and read back of, the ground and local controller's
// instructions. A cab instruction is a command TW/<what>/<arguments>; the
// words for each are in speech/stt/phraseology_tower.go.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

///////////////////////////////////////////////////////////////////////////
// Calls

// cabSay has the pilot call the position it is on after a delay. topic says
// what the call is about; the call is dropped once that is settled.
func (s *Sim) cabSay(ac *Aircraft, topic string, delay time.Duration, text string, args ...any) {
	c := ac.Cab
	c.Called[topic] = s.State.SimTime
	if !s.KeyUpCab.user(TCP(ac.ControllerFrequency)) {
		return
	}
	s.addPendingContact(PendingContact{
		ADSBCallsign:         ac.ADSBCallsign,
		TCP:                  TCP(ac.ControllerFrequency),
		ReadyTime:            s.State.SimTime.Add(delay),
		Type:                 PendingTransmissionCab,
		KeyUpTopic:           topic,
		PrebuiltTransmission: speech.MakeContactTransmission(text, args...),
	})
}

// cabCallApplies reports whether a call still has to be made.
func (s *Sim) cabCallApplies(ac *Aircraft, topic string) bool {
	c := ac.Cab
	if c == nil {
		return false
	}
	switch topic {
	case "PUSH":
		return c.Phase == CabParked
	case "TAXI":
		return c.Phase == CabParked || c.Phase == CabPushed
	case "CROSS":
		return c.Phase == CabTaxi || c.Phase == CabTaxiIn
	case "READY":
		return (c.Phase == CabHoldShort || c.Phase == CabTaxi) && !c.LUAW && !c.Takeoff
	case "TOWER":
		return c.Phase == CabHoldShort && !c.LUAW && !c.Takeoff
	case "WAIT":
		return c.Phase == CabLinedUp && !c.Takeoff
	case "FINAL":
		return c.Phase == CabFinal
	case "LAND":
		return c.Land == "" && (c.Phase == CabFinal || c.Phase == CabVFR)
	case "CLEAR":
		return c.Phase == CabClear || c.Partial
	case "GROUND":
		// Not once it was told where to go.
		return c.Phase == CabClear && len(c.Queued) == 0
	case "HELLO":
		return c.Phase == CabHoldShort && !c.LUAW && !c.Takeoff || c.Phase == CabTaxi
	case "INBOUND":
		return c.Phase == CabVFR && !c.Air.Bravo && c.Air.Entry == ""
	case "ENTRY":
		return c.Phase == CabVFR && c.Air.Leg == LegInbound && c.Air.Entry == ""
	case "MIDFIELD":
		return c.Phase == CabVFR && c.Air.Leg == LegDownwind && c.Land == ""
	case "COURSE":
		return c.Phase == CabVFR && !c.Air.OnWay && c.Air.Hdg == 0
	case "DEP":
		return c.Phase == CabClimb || c.Phase == CabGoAround
	}
	return true
}

// since is how long ago the pilot made a call, or a very long time.
func (c *KeyUpCabAC) since(topic string, now Time) time.Duration {
	if t, ok := c.Called[topic]; ok {
		return now.Sub(t)
	}
	return 1000 * time.Hour
}

func (c *KeyUpCabAC) told(what string) bool { _, ok := c.Told[what]; return ok }

// cabFrequency switches a pilot who was told to.
func (s *Sim) cabFrequency(cab *KeyUpCab, ac *Aircraft) {
	c := ac.Cab
	if c.SwitchTo == "" || s.State.SimTime.Before(c.SwitchAt) {
		return
	}
	to := c.SwitchTo
	if len(c.Queued) > 0 {
		return
	}
	if cab.isGround(to) && cab.isLocal(TCP(ac.ControllerFrequency)) {
		if c.Partial && len(c.Cross) > 0 {
			return // "cross 36C, contact ground": once it is across
		}
		if c.SwitchLater && c.HoldTwy != "" && c.Path != nil && c.V > 1 {
			return // "contact ground when you hold short of Bravo"
		}
	}
	c.SwitchTo, c.SwitchLater = "", false
	if to == "DEP" {
		c.Called["DEPSWITCHED"] = s.State.SimTime
		if s.cabToTRACON(cab, ac) {
			return
		}
		if c.Phase == CabClimb {
			if s.cabRunwayHeading(cab, ac) {
				// Runway heading first; departure turns it later.
				if fp := s.cabFlightPlan(ac); fp != nil && fp.InboundHandoffController != "" {
					s.setControllerFrequency(ac, ControlPosition(fp.InboundHandoffController))
				} else {
					s.setControllerFrequency(ac, "")
				}
				ac.DepartureContactAltitude = -1
				c.OnHeading = true
				return
			}
			if fp := s.cabFlightPlan(ac); fp != nil && fp.InboundHandoffController != "" {
				s.contactDeparture(ac, fp)
				s.setControllerFrequency(ac, ControlPosition(fp.InboundHandoffController))
				return
			}
			s.enqueueDepartOnCourse(ac.ADSBCallsign)
		}
		s.setControllerFrequency(ac, "")
		return
	}
	s.setControllerFrequency(ac, ControlPosition(to))
	for _, k := range []string{"READY", "TOWER", "CLEAR", "GROUND", "CROSS", "FINAL", "LAND", "TAXI", "HELLO"} {
		delete(c.Called, k)
	}
	c.NextCall = s.State.SimTime.Add(s.Rand.DurationRange(2*time.Second, 6*time.Second))
}

func (s *Sim) cabFlightPlan(ac *Aircraft) *FlightPlan {
	if ac.FlightPlan != nil {
		return ac.FlightPlan
	}
	return s.STARSComputer.lookupFlightPlanByACID(ACID(ac.ADSBCallsign))
}

func (s *Sim) cabSwitch(ac *Aircraft, to TCP) {
	c := ac.Cab
	if TCP(ac.ControllerFrequency) == to || c.SwitchTo == to {
		return
	}
	c.SwitchTo = to
	c.SwitchAt = s.State.SimTime.Add(s.Rand.DurationRange(2*time.Second, 5*time.Second))
}

// cabRampName is what pilots call the place they park.
func (s *Sim) cabRampName(ac *Aircraft) string {
	ramp := ""
	if st := s.cabSurface().stand(ac.Cab.Stand); st != nil {
		ramp = st.Ramp
	}
	if name, ok := s.KeyUpCab.at().Ramps[ramp]; ok {
		return name
	}
	return "parking"
}

// cabPilot makes the pilot's calls.
func (s *Sim) cabPilot(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	now := s.State.SimTime
	if now.Before(c.NextCall) || c.SwitchTo != "" && len(c.Queued) == 0 {
		return
	}
	if c.Phase == CabClear && len(c.Queued) > 0 {
		s.cabDoQueued(cab, sf, ac)
		return
	}
	pos := TCP(ac.ControllerFrequency)
	// One controller with both ground and local has one frequency: the pilot
	// just calls when it is ready, or clear of the runway.
	if c.Phase == CabHoldShort && cab.isGround(pos) && cab.oneMind(pos, cab.local(c.Runway)) && cab.user(pos) {
		pos = cab.local(c.Runway)
		s.setControllerFrequency(ac, ControlPosition(pos))
		delete(c.Called, "READY")
	} else if c.Phase == CabClear && cab.isLocal(pos) && cab.oneMind(pos, cab.ground(c.P)) && cab.user(pos) && now.Sub(c.Since) > 4*time.Second {
		pos = cab.ground(c.P)
		s.setControllerFrequency(ac, ControlPosition(pos))
		delete(c.Called, "CLEAR")
	}
	vfr := ac.FlightRules == av.FlightRulesVFR
	soon := func() time.Duration { return s.Rand.DurationRange(0, 4*time.Second) }
	info := "[information {ch}|with information {ch}|with {ch}]"

	switch c.Phase {
	case CabParked:
		if pos == "" {
			pos = cab.ground(c.P)
			s.setControllerFrequency(ac, ControlPosition(pos))
		}
		if now.After(c.PowerAt) {
			s.cabTransponderOn(ac)
		}
		if now.Before(c.ReadyAt) || !cab.isGround(pos) || cab.cabGroundWorks() {
			return
		}
		st := sf.stand(c.Stand)
		if st != nil && st.Push && s.cabPushBlocked(sf, ac) != nil {
			c.NextCall = now.Add(s.Rand.DurationRange(8*time.Second, 20*time.Second))
			return // somebody stands behind it: it does not ask yet
		}
		if st != nil && st.Push && st.OnTaxiway == "" {
			// On to the ramp: nothing to ask ground for.
			s.cabStartPush(cab, sf, ac)
			return
		}
		if st != nil && st.Push {
			if c.since("PUSH", now) > time.Hour && !s.cabGroundTurn(cab) || c.since("PUSH", now) < 140*time.Second {
				return
			}
			s.cabSay(ac, "PUSH", soon(), "at "+s.cabRampName(ac)+", [request push and start|ready to push] onto {twy}, "+s.cabWants(ac)+info, st.OnTaxiway, c.Info)
			return
		}
		if c.since("TAXI", now) > time.Hour && !s.cabGroundTurn(cab) || c.since("TAXI", now) < 140*time.Second {
			return
		}
		if vfr && c.since("TAXI", now) > time.Hour && s.cabVFRFull(ac) {
			return // later, when there are fewer
		}
		if isHelicopter(ac) {
			// A helicopter leaves from the ramp: it wants the tower.
			if c.since("TAXI", now) > time.Hour {
				s.setControllerFrequency(ac, ControlPosition(cab.local("")))
			}
			s.cabSay(ac, "TAXI", soon(), "helicopter at "+s.cabRampName(ac)+", request departure "+cabCompass(c.Air.Course)+"bound, "+info, c.Info)
			return
		}
		if vfr {
			s.cabSay(ac, "TAXI", soon(), "{actype} at "+s.cabRampName(ac)+", ready to taxi, "+s.cabVFRWants(ac)+", "+info, ac.AircraftType, c.Info)
		} else {
			s.cabSay(ac, "TAXI", soon(), "at "+s.cabRampName(ac)+", ready to taxi, IFR to {airport}, "+s.cabWants(ac)+info, ac.ArrivalAirport, c.Info)
		}

	case CabPushed:
		if now.Before(c.ReadyAt) || !cab.isGround(pos) || c.since("TAXI", now) < 140*time.Second ||
			c.since("TAXI", now) > time.Hour && !s.cabGroundTurn(cab) {
			return
		}
		if _, asked := c.Called["PUSH"]; asked {
			s.cabSay(ac, "TAXI", soon(), "[ready to taxi|ready for taxi|push complete, ready to taxi]"+util.Select(c.Wants != "", ", "+strings.TrimSuffix(s.cabWants(ac), ", "), ""))
		} else {
			s.cabSay(ac, "TAXI", soon(), "at "+s.cabRampName(ac)+", [ready to taxi|taxi], "+s.cabWants(ac)+info, c.Info)
		}

	case CabTaxi, CabTaxiIn:
		if c.HoldTwy != "" && c.V < 0.5 && c.BlockedBy == "" && cabAbs(c.HoldTwyD-c.Half-c.S) < 15 {
			if !c.told("ATTWY") {
				c.Told["ATTWY"] = now
			}
			if now.Sub(c.Told["ATTWY"]) > 75*time.Second && c.since("CROSS", now) > 120*time.Second && c.SwitchTo == "" {
				s.cabSay(ac, "CROSS", soon(), "holding short [of|] {twy}", c.HoldTwy)
				s.cabAsked(cab, ac, "waited at taxiway "+c.HoldTwy+" and had to call")
			}
			return
		}
		delete(c.Told, "ATTWY")
		if c.Partial && cab.isGround(pos) && c.since("CLEAR", now) > time.Hour {
			at, args := "on {twy}", []any{util.Select(c.Path.nameAt(c.S) != "", c.Path.nameAt(c.S), "the taxiway")}
			if c.ClearOf != "" {
				at, args = "[clear of|across] {rwy} at {twy}", append([]any{c.ClearOf}, args...)
			}
			s.cabSay(ac, "CLEAR", soon(), at+", [taxi|going] to "+s.cabRampName(ac), args...)
			return
		}
		h, last, ok := c.nextHold(sf)
		if ok && last && cab.isLocal(pos) && !cab.UserGround {
			s.cabChecksIn(cab, sf, ac)
			return
		}
		if !ok || last || c.V > 0.5 || c.HoldPos || c.crossingCleared(h.Runway) || c.BlockedBy != "" {
			delete(c.Told, "ATHOLD")
			return
		}
		if h.D-c.S-c.Half > 60 {
			return
		}
		if !c.told("ATHOLD") {
			c.Told["ATHOLD"] = now
			if cab.isLocal(pos) && !cab.UserGround && c.since("HELLO", now) > time.Hour && !c.told("MONITOR") {
				// Ground sent it to local for the crossing.
				s.cabSay(ac, "HELLO", soon(), "holding short [of|] runway {rwy} at {twy}", cab.runwayName(sf, h.Runway), h.Twy)
				return
			}
		}
		if now.Sub(c.Told["ATHOLD"]) > 35*time.Second && c.since("CROSS", now) > 90*time.Second {
			s.cabSay(ac, "CROSS", soon(), "holding short [of|] runway {rwy} at {twy}", cab.runwayName(sf, h.Runway), h.Twy)
		}

	case CabHoldShort:
		if c.LUAW || c.Takeoff {
			return
		}
		h, _, _ := c.nextHold(sf)
		if cab.isGround(pos) {
			if now.Sub(c.Since) > 45*time.Second && c.since("TOWER", now) > 100*time.Second {
				s.cabSay(ac, "TOWER", soon(), "holding short [of|] runway {rwy}, [should we go to tower|want us with tower]?", c.Runway)
			}
			return
		}
		if c.told("MONITOR") {
			return // it listens, however long it takes (Sam, 1-1)
		}
		if !cab.UserGround {
			// Sent over by the sim's ground: it checks in, and only asks when
			// it waits for very long.
			if c.since("READY", now) > time.Hour {
				s.cabChecksIn(cab, sf, ac)
				return
			}
			if c.since("READY", now) < 7*time.Minute {
				return
			}
		}
		if c.since("READY", now) > 100*time.Second {
			if vfr {
				s.cabSay(ac, "READY", soon(), "holding short [of|] runway {rwy} at {twy}, ready for departure, "+s.cabVFRWants(ac), c.Runway, h.Twy)
			} else {
				s.cabSay(ac, "READY", soon(), "[holding short|short of|holding short of] runway {rwy}[ at {twy}, ready| at {twy}, ready for departure]", c.Runway, h.Twy)
			}
		}

	case CabLinedUp:
		// AIM 5-2-5: after about 90 seconds a pilot asks.
		if now.Sub(c.Since) > 90*time.Second && c.since("WAIT", now) > 80*time.Second {
			s.cabSay(ac, "WAIT", soon(), "[still in position|holding in position], runway {rwy}", c.Runway)
		}

	case CabFinal:
		if !cab.isCabPos(ac.ControllerFrequency) && !cab.Combined {
			if c.D < 8.2+cabJitter(ac)*1.6 && c.D > 0 {
				s.setControllerFrequency(ac, ControlPosition(cab.local(c.Runway)))
				c.NextCall = now.Add(s.Rand.DurationRange(2*time.Second, 7*time.Second))
			}
			return
		}
		if c.since("FINAL", now) > time.Hour && !c.told("LAND") {
			if s.cabVMC(cab) && cabJitter(ac) < 0.6 {
				s.cabSay(ac, "FINAL", 0, "[visual|on the visual|visual approach] runway {rwy}", c.Runway)
			} else {
				s.cabSay(ac, "FINAL", 0, "[ILS|on the ILS|I L S] runway {rwy}", c.Runway)
			}
			return
		}
		// It asks once, if the frequency is free; else it just goes around at
		// its decision altitude (Sam, 1-1).
		if c.D < 2.1 && c.Land == "" && c.since("LAND", now) > time.Hour && s.cabQuiet(cab, pos, 4*time.Second) {
			s.cabSay(ac, "LAND", 0, "[are we cleared to land|confirm cleared to land] runway {rwy}?", c.Runway)
			s.cabAsked(cab, ac, "had to ask for its landing clearance")
		}

	case CabGoAround:
		if cab.isLocal(pos) && now.Sub(c.Since) > 70*time.Second && c.since("DEP", now) > 120*time.Second {
			level := "level {alt}, "
			if c.Alt < 4800 && c.Air.Alt == 0 {
				level = "climbing through {alt}, "
			}
			s.cabSay(ac, "DEP", soon(), level+"[what would you like us to do|say intentions for us]?", c.Alt)
		}

	case CabClear:
		if cab.isLocal(pos) {
			// On local's own piece of taxiway nobody asks for ground: it is
			// local who crosses them or taxis them on (Sam, 1-1).
			if z := cab.at().LocalTaxi; z != nil && z.In(c.P) && !cab.oneMind(pos, cab.ground(c.P)) {
				if now.Sub(c.Since) > 150*time.Second && c.since("GROUND", now) > 150*time.Second {
					s.cabSay(ac, "GROUND", soon(), c.clearOf()+", [waiting for taxi|standing by for taxi]", c.clearArgs()...)
					s.cabAsked(cab, ac, "waited long for its taxi instructions after landing")
				}
				return
			}
			if now.Sub(c.Since) > 80*time.Second && c.since("GROUND", now) > 120*time.Second && s.cabQuiet(cab, pos, 4*time.Second) {
				s.cabSay(ac, "GROUND", soon(), c.clearOf()+", [over to ground|want us with ground]?", c.clearArgs()...)
				s.cabAsked(cab, ac, "had to ask for ground after landing")
			}
			return
		}
		if c.since("CLEAR", now) > 90*time.Second {
			s.cabSay(ac, "CLEAR", soon(), c.clearOf()+", [taxi|going] to "+s.cabRampName(ac), c.clearArgs()...)
		}

	case CabClimb:
		if cab.isLocal(pos) && ac.Altitude() > sf.Elevation+2300 && c.since("DEP", now) > 60*time.Second {
			s.cabSay(ac, "DEP", soon(), "[should we go to departure|want us with departure|over to departure]?")
		}

	case CabVFR:
		s.cabVFRPilot(cab, sf, ac, soon, info)
	}
}

// cabQuiet reports whether nobody has talked on a frequency for a while,
// and nobody is about to.
func (s *Sim) cabQuiet(cab *KeyUpCab, pos TCP, d time.Duration) bool {
	now := s.State.SimTime
	if n := len(cab.Talk); n > 0 && now.Sub(cab.Talk[n-1]) < d {
		return false
	}
	return !slices.ContainsFunc(s.PendingContacts[pos], func(pc PendingContact) bool { return now.After(pc.ReadyTime) })
}

// cabTalks notes that somebody talks to or from the tower.
func (s *Sim) cabTalks(cab *KeyUpCab) {
	now := s.State.SimTime
	if n := len(cab.Talk); n > 0 && cab.Talk[n-1] == now {
		return // one transmission with more instructions
	}
	cab.Talk = slices.DeleteFunc(append(cab.Talk, now), func(t Time) bool { return now.Sub(t) > time.Minute })
}

// cabAsked puts in the coach, and so in the debrief, that a pilot had to ask.
func (s *Sim) cabAsked(cab *KeyUpCab, ac *Aircraft, what string) {
	if cab.Warned == nil {
		cab.Warned = make(map[string]bool)
	}
	if key := string(ac.ADSBCallsign) + " " + what; cab.user(TCP(ac.ControllerFrequency)) && !cab.Warned[key] {
		cab.Warned[key] = true
		s.cabHint(cab, ac, string(ac.ADSBCallsign)+" "+what)
	}
}

// cabInLine is how many departures on local's frequency are before this one
// for its runway.
func (s *Sim) cabInLine(sf *Surface, ac *Aircraft) int {
	c, n := ac.Cab, 0
	mine, _, _ := c.nextHold(sf)
	for _, o := range s.Aircraft {
		oc := o.Cab
		if o == ac || oc == nil || oc.Runway != c.Runway || oc.LUAW || oc.Takeoff {
			continue
		}
		switch oc.Phase {
		case CabHoldShort:
			n++
		case CabTaxi:
			if h, last, ok := oc.nextHold(sf); ok && last && h.D-oc.S < mine.D-c.S {
				n++
			}
		}
	}
	return n
}

// cabChecksIn is the first call of a departure that the sim's ground sent to
// the tower: only its callsign when the frequency is busy, and else that it
// holds short, once it does (Sam, 1-1).
func (s *Sim) cabChecksIn(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	now := s.State.SimTime
	if c.told("MONITOR") || c.LUAW || c.Takeoff || c.since("READY", now) < time.Hour {
		return
	}
	soon := s.Rand.DurationRange(0, 3*time.Second)
	n := s.cabInLine(sf, ac)
	switch {
	case len(cab.Talk) >= 7 || n >= 3:
		s.cabSay(ac, "READY", soon, "")
	case c.Phase == CabHoldShort:
		s.cabSay(ac, "READY", soon, "holding short [of|] runway {rwy}", c.Runway)
	case c.V < 1 && n > 0:
		s.cabSay(ac, "READY", soon, "number {num} for runway {rwy}", n+1, c.Runway)
	}
}

// cabRunwayHeading reports whether a departure keeps the runway heading: one
// from the crossing runway does, whatever its SID (the departure references
// of ZME, MEM ATCT SOP 4-1-5).
func (s *Sim) cabRunwayHeading(cab *KeyUpCab, ac *Aircraft) bool {
	sf := s.cabSurface()
	x := cab.at().Crossing
	return x != "" && !cab.Combined && ac.FlightRules == av.FlightRulesIFR && sf.StripOf(ac.Cab.Runway) == sf.StripOf(x)
}

// cabHotel takes "hotel" out of the taxiways of a clearance when it was
// "hold short": "Sierra, hotel, Bravo" is no way over Hotel if Sierra and
// Hotel do not meet.
func cabHotel(sf *Surface, via []string) (way []string, short string) {
	n := len(via)
	if n < 3 || via[n-2] != "H" || sf.taxiwaysMeet(via[n-3], "H") && sf.taxiwaysMeet("H", via[n-1]) {
		return via, ""
	}
	return via[:n-2], via[n-1]
}

// cabWants is what the pilot of a freighter adds who wants the crossing
// runway.
func (s *Sim) cabWants(ac *Aircraft) string {
	if w := ac.Cab.Wants; w != "" && w != ac.Cab.Runway {
		return "[request|we'd like|requesting] runway " + w + ", "
	}
	return ""
}

// cabDoQueued carries out what the controller said during the rollout. The
// pilot read it back then, and only speaks up if it does not work.
func (s *Sim) cabDoQueued(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	queued := c.Queued
	c.Queued, s.keyUpCommands = nil, nil
	for _, q := range queued {
		s.keyUpCommands = append(s.keyUpCommands, "TW/"+q)
	}
	for _, q := range queued {
		f := strings.Split(q, "/")
		if _, no := s.cabInstruction(cab, sf, ac, f[0], f[1:]).(speech.Refusal); no {
			c.SwitchTo = ""
			s.cabSay(ac, "GROUND", 0, c.clearOf()+", [say again the taxi instructions|where would you like us to go]?", c.clearArgs()...)
			return
		}
	}
}

// clearOf and clearArgs are where a pilot says it is after landing.
func (c *KeyUpCabAC) clearOf() string {
	switch {
	case c.ClearOf != "":
		return "[clear of|across] {rwy}"
	case c.Path == nil && len(c.Via) > 0:
		return "on {twy}"
	}
	return "[clear of|off of|clear] {rwy} at {twy}"
}

func (c *KeyUpCabAC) clearArgs() []any {
	switch {
	case c.ClearOf != "":
		return []any{c.ClearOf}
	case c.Path == nil && len(c.Via) > 0:
		return []any{c.Via[len(c.Via)-1]}
	}
	return []any{c.Runway, util.Select(c.ExitTwy != "", c.ExitTwy, "the turnoff")}
}

// cabJitter is a number from 0 to 1 that stays the same for an aircraft.
func cabJitter(ac *Aircraft) float32 {
	h := uint32(2166136261)
	for i := range len(ac.ADSBCallsign) {
		h = (h ^ uint32(ac.ADSBCallsign[i])) * 16777619
	}
	return float32(h%997) / 997
}

// cabVMC reports whether arrivals fly visual approaches.
func (s *Sim) cabVMC(cab *KeyUpCab) bool {
	m, ok := s.State.METAR[cab.Airport]
	return !ok || m.IsVMC()
}

// area picks the words for the airspace: Class B, or Class C.
func (cab *KeyUpCab) area(bravo, charlie string) string {
	return util.Select(cab.at().ClassC, charlie, bravo)
}

func (s *Sim) cabVFRWants(ac *Aircraft) string {
	if ac.Cab.Air.Laps > 0 {
		return "[closed traffic|staying in the pattern|request closed traffic]"
	}
	return "VFR " + cabCompass(ac.Cab.Air.Course) + "bound"
}

// runwayName is the runway number to use for a strip: that of the end in
// use in this flow.
func (cab *KeyUpCab) runwayName(sf *Surface, strip string) string {
	for _, r := range sf.Runways {
		if r.ID != strip {
			continue
		}
		for _, e := range r.Ends {
			if slices.Contains(cab.at().InUse[cab.flow()], e.ID) {
				return e.ID
			}
		}
	}
	return strip
}

func (s *Sim) cabVFRPilot(cab *KeyUpCab, sf *Surface, ac *Aircraft, soon func() time.Duration, info string) {
	c := ac.Cab
	a := &c.Air
	now := s.State.SimTime
	if !cab.isLocal(TCP(ac.ControllerFrequency)) {
		return
	}
	pt, _ := s.cabPatternFor(sf, ac)
	x, _ := pt.frame(c.P)
	nm, dir := cabWhere(c.P)
	intentions := "full stop"
	if a.Laps > 0 {
		intentions = "touch and go"
	}
	switch a.Leg {
	case LegInbound, LegOutside:
		if a.Transit && !a.Bravo && c.P.len() < 11.2*feetPerNM && c.since("INBOUND", now) > 75*time.Second {
			if c.since("INBOUND", now) > time.Hour {
				s.cabSay(ac, "INBOUND", soon(), "{actype}, {num} miles "+dir+", {alt}, request [transition through the Bravo|a Bravo transition], "+
					cabCompass(a.Course)+"bound", ac.AircraftType, nm, c.Alt)
			} else {
				s.cabSay(ac, "INBOUND", soon(), "{num} miles "+dir+", {alt}, "+cab.area("[request transition through the Bravo|are we cleared through the Bravo?]", "request transition through the Charlie"), nm, c.Alt)
			}
		} else if a.Transit {
			return
		} else if !a.Bravo && c.P.len() < 11.2*feetPerNM && c.since("INBOUND", now) > 75*time.Second {
			if c.since("INBOUND", now) > time.Hour {
				want := util.Select(a.Laps > 0, "[inbound for touch and go's|request touch and go's]", "[inbound for landing, full stop|inbound, full stop]")
				if isHelicopter(ac) && c.Stand != "" {
					want = "inbound for landing at " + s.cabRampName(ac)
				}
				s.cabSay(ac, "INBOUND", soon(), "{actype}, {num} miles "+dir+", {alt}, "+want+", "+info, ac.AircraftType, nm, c.Alt, c.Info)
			} else {
				s.cabSay(ac, "INBOUND", soon(), "{num} miles "+dir+", {alt}, "+cab.area("[request clearance into the Bravo|inbound for landing, are we cleared into the Bravo?]", "[inbound for landing|inbound, how do you hear?]"), nm, c.Alt)
			}
		} else if a.Bravo && a.Entry == "" && nm < 6 && c.since("ENTRY", now) > 60*time.Second {
			if isHelicopter(ac) {
				s.cabSay(ac, "ENTRY", soon(), "{num} miles "+dir+", request landing at "+s.cabRampName(ac), nm)
				return
			}
			s.cabSay(ac, "ENTRY", soon(), "{num} miles "+dir+", [what runway can we expect|which runway would you like us to use|request pattern entry]?", nm)
		}

	case LegUpwind, LegHeliOut:
		if a.Laps == 0 && !ac.IsArrival() && !a.OnWay && !a.Made && c.Alt > sf.Elevation+900 && c.since("COURSE", now) > 60*time.Second {
			s.cabSay(ac, "COURSE", soon(), "[request|requesting] turn "+cabCompass(a.Course)+"bound")
		}

	case LegDownwind:
		if x < pt.length*0.55 && c.Land == "" && !c.told("LAP") {
			c.Told["LAP"] = now
			if a.Report == "" || a.Report == "DOWNWIND" {
				a.Report = ""
				s.cabSay(ac, "MIDFIELD", soon(), "midfield "+util.Select(a.Right, "right", "left")+" downwind, runway {rwy}, "+intentions, c.Runway)
			}
		}

	case LegBase:
		if a.Report == "BASE" {
			a.Report = ""
			s.cabSay(ac, "REPORT", 0, util.Select(a.Right, "right", "left")+" base, runway {rwy}", c.Runway)
		}

	case LegFinal:
		delete(c.Told, "LAP")
		if a.Report == "FINAL" && x > -2.2*feetPerNM {
			a.Report = ""
			s.cabSay(ac, "REPORT", 0, "{num} mile final, runway {rwy}, "+intentions, max(int(-x/feetPerNM+0.5), 1), c.Runway)
		} else if x > -1.1*feetPerNM && x < -2600 && c.Land == "" && c.since("LAND", now) > 20*time.Second {
			s.cabSay(ac, "LAND", 0, "[short final|on final] runway {rwy}, "+intentions, c.Runway)
		}

	case LegOnCourse, LegHeading:
		if nm >= 7 && c.P.dot(headingVec(c.Hdg)) > 0 && !ac.IsArrival() && c.since("LEAVE", now) > 90*time.Second {
			s.cabSay(ac, "LEAVE", soon(), "{num} miles "+dir+", request frequency change", nm)
		}
	}
}

// cabTransponderOn turns the transponder on: aircraft at an airport with a
// surface display squawk while they taxi. A departure has the code of its
// clearance (Sam, 1-1).
func (s *Sim) cabTransponderOn(ac *Aircraft) {
	if c := ac.Cab; !c.told("XPDR") {
		c.Told["XPDR"] = s.State.SimTime
		ac.Mode = av.TransponderModeAltitude
	}
}

// cabVFRPlan makes the flight plan of a VFR aircraft, with its code: that of
// a departure is there when it calls, and the sim's own tower gives one to
// who comes in. For the controller's tower an inbound aircraft stays on 1200
// until the controller makes a flight plan and says the code (Sam, 1-1).
func (s *Sim) cabVFRPlan(ac *Aircraft, flight av.TypeOfFlight) {
	if s.cabFlightPlan(ac) != nil {
		return
	}
	sq, _, err := s.LocalCodePool.Get("", av.FlightRulesVFR, s.Rand)
	if err != nil {
		if sq, err = s.ERAMComputer.CreateSquawk(s.Rand); err != nil {
			s.lg.Warnf("%s: no code: %v", ac.ADSBCallsign, err)
			return
		}
	}
	fp := s.initFlightPlan(ac, flight)
	fp.Rules, fp.PlanType, fp.AssignedSquawk, fp.DisableMSAW = av.FlightRulesVFR, LocalNonEnroute, sq, true
	if _, err := s.STARSComputer.CreateFlightPlan(fp); err != nil {
		s.lg.Warnf("%s: flight plan: %v", ac.ADSBCallsign, err)
		return
	}
	ac.Squawk, ac.Cab.SquawkCode = sq, sq
}

///////////////////////////////////////////////////////////////////////////
// Instructions

func cabReadback(text string, args ...any) speech.CommandIntent {
	return keyUpSayIntent{Text: text, Args: args}
}

func cabUnable(text string, args ...any) speech.CommandIntent {
	return speech.MakeUnableIntent(text, args...)
}

// keyUpCabCommand carries out an instruction to an aircraft of the cab.
// handled is false for one that vice's navigation takes.
func (s *Sim) keyUpCabCommand(tcw TCW, ac *Aircraft, command string) (speech.CommandIntent, bool, error) {
	c := ac.Cab
	cab, sf := s.KeyUpCab, s.cabSurface()
	if c == nil || cab == nil || sf == nil {
		return nil, false, nil
	}
	s.cabTalks(cab)
	do := func(f func() speech.CommandIntent) (speech.CommandIntent, bool, error) {
		intent, err := s.dispatchControlledAircraftCommand(tcw, ac.ADSBCallsign, func(TCW, *Aircraft) speech.CommandIntent { return f() })
		return intent, true, err
	}
	if rest, ok := strings.CutPrefix(command, "TW/"); ok {
		f := strings.Split(rest, "/")
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, f[0], f[1:]) })
	}
	if c.Phase == CabClimb || c.Flown || command == "X" {
		return nil, false, nil // vice flies it, or deletes it
	}
	if cab.at().ClassC && ac.FlightRules == av.FlightRulesVFR && !c.onSurface() && command != "ROB" && cab.user(TCP(ac.ControllerFrequency)) {
		c.Air.Bravo = true // answered: that is enough in Class C
	}
	// vice's own commands, for an aircraft the cab moves.
	number := func(s string) int { n, _ := strconv.Atoi(strings.TrimRight(s, "LRD+-")); return n }
	switch {
	case command == "FC" || command == "TO":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "CTC", []string{"T"}) })
	case strings.HasPrefix(command, "SAYAGAIN") || command == "AFF" || command == "SA" || command == "SS" || command == "SH" ||
		strings.HasPrefix(command, "SQ") || command == "ID" || command == "SAC":
		return nil, false, nil
	case strings.HasPrefix(command, "TRAFFIC"):
		c.Told["TRF"] = s.State.SimTime
		return nil, false, nil // vice's pilots look for it
	case command == "CLB":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "BRAVO", nil) })
	case command == "ROB":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "OUTSIDE", nil) })
	case command == "SMIN":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "SLOW", nil) })
	case command == "SMAX":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "FAST", nil) })
	case command == "HRWY":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "RH", nil) })
	case command == "GA":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "INTENT", nil) })
	case command == "VISSEP":
		return do(func() speech.CommandIntent {
			return cabReadback("[we'll maintain visual separation|maintain visual separation]")
		})
	case command == "RST" || command == "ADV":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "FCA", nil) })
	case command == "ROC" || command == "OC" || command == "RON" || command == "POC":
		return do(func() speech.CommandIntent { return s.cabInstruction(cab, sf, ac, "ONC", nil) })
	case len(command) > 1 && (command[0] == 'H' || command[0] == 'L' || command[0] == 'R') && number(command[1:]) > 0:
		return do(func() speech.CommandIntent {
			turn := util.Select(command[0] == 'L', "L", util.Select(command[0] == 'R', "R", ""))
			return s.cabInstruction(cab, sf, ac, "HDG", []string{strconv.Itoa(number(command[1:])), turn})
		})
	case isAltitudeAssignment(command) || strings.HasPrefix(command, "VFR/A"):
		return do(func() speech.CommandIntent {
			alt := number(strings.TrimLeft(strings.TrimPrefix(command, "VFR/"), "ACD")) * 100
			return s.cabInstruction(cab, sf, ac, "ALT", []string{strconv.Itoa(alt)})
		})
	}
	s.lg.Infof("%s: cab: %q does nothing", ac.ADSBCallsign, command)
	return nil, true, nil
}

func arg(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

// cabInstruction carries out one instruction of ground or local control and
// gives the readback.
func (s *Sim) cabInstruction(cab *KeyUpCab, sf *Surface, ac *Aircraft, what string, args []string) speech.CommandIntent {
	c := ac.Cab
	a := &c.Air
	now := s.State.SimTime
	c.Told[what] = now
	vfr := ac.FlightRules == av.FlightRulesVFR
	ground := c.onSurface()
	rwy := arg(args, 0)
	if rwy != "" {
		if _, _, _, ok := sf.RunwayEnd(rwy); !ok && (what == "TAXI" || what == "TKO" || what == "LUAW" || what == "LAND" || what == "TNG") {
			return cabUnable("say again the runway?")
		}
	}

	// "Hold short" heard as "hotel".
	if what == "TAXI" || what == "RAMP" {
		if via, short := cabHotel(sf, cabVia(arg(args, 1))); short != "" {
			said := s.keyUpCommands
			s.keyUpCommands = append(slices.Clone(said), "TW/HST/"+short)
			defer func() { s.keyUpCommands = said }()
			back := s.cabInstruction(cab, sf, ac, what, []string{rwy, strings.Join(via, ".")})
			if _, no := back.(speech.Refusal); no || c.Phase == CabRollout {
				return back
			}
			return keyUpIntents{back, s.cabInstruction(cab, sf, ac, "HST", []string{short})}
		}
	}
	// "Hold short of Bravo" alone, to one on local's taxiway: the taxiway was
	// not heard, and there is only one way.
	if z := cab.at().LocalTaxi; what == "HST" && z != nil && rwy == z.Short && cab.isLocal(TCP(ac.ControllerFrequency)) &&
		!slices.ContainsFunc(s.keyUpCommands, func(cmd string) bool {
			return strings.HasPrefix(cmd, "TW/TAXI/") || strings.HasPrefix(cmd, "TW/RAMP/")
		}) && len(c.Queued) == 0 {
		end := c.P
		if c.Phase == CabRollout && c.Path != nil {
			end, _ = c.Path.at(c.Path.length())
		}
		if z.In(end) && (c.Phase == CabClear || c.Phase == CabRollout) {
			said := s.keyUpCommands
			s.keyUpCommands = append(slices.Clone(said), "TW/HST/"+rwy)
			defer func() { s.keyUpCommands = said }()
			back := s.cabInstruction(cab, sf, ac, "RAMP", []string{"", z.Name})
			if _, no := back.(speech.Refusal); no {
				return back
			}
			return keyUpIntents{back, s.cabInstruction(cab, sf, ac, "HST", []string{rwy})}
		}
	}

	// "Taxi via November" to an arrival is the way to its parking, and
	// "continue" to one in the air is about the approach.
	if what == "TAXI" && rwy == "" && (c.Phase == CabClear || c.Phase == CabTaxiIn) {
		what = "RAMP"
	} else if what == "CONT" && !ground {
		what = "CONTAPP"
	}
	// Said while it is still rolling out: it does that once it is clear.
	if c.Phase == CabRollout {
		switch what {
		case "TAXI", "RAMP":
			if via := arg(args, 1); rwy == "" && via != "" {
				if reply := s.cabNoSuchTaxiway(cab, sf, ac, cabVia(via)); reply != nil {
					return reply
				}
				c.Queued = []string{"RAMP//" + via}
				for _, cmd := range s.keyUpCommands {
					if strings.HasPrefix(cmd, "TW/HST/") {
						c.Queued = append(c.Queued, strings.TrimPrefix(cmd, "TW/"))
					}
				}
				return cabReadback("[taxi via|via] {twy}", strings.Join(cabVia(via), " "))
			}
		case "HST":
			if len(c.Queued) > 0 {
				return cabReadback("hold short [of|] {twy}", rwy)
			}
		case "X":
			if strip := sf.StripOf(rwy); strip != "" && strip != sf.StripOf(c.Runway) {
				c.Queued = []string{"X/" + rwy + "/" + arg(args, 1)}
				if at := arg(args, 1); at != "" {
					return cabReadback("[cross|crossing] runway {rwy} at {twy}", rwy, at)
				}
				return cabReadback("[cross|crossing] runway {rwy}", rwy)
			}
		}
	}
	classC := cab.at().ClassC
	if classC && vfr && !ground && what != "OUTSIDE" {
		a.Bravo = true // the tower answered it: it may come in (7110.65 7-8-4)
	}
	switch what {
	///////////////////////////////////////////////////////////////////
	// Ground
	case "PUSH":
		switch {
		case c.Phase == CabParked:
			face := arg(args, 1)
			h, ok := s.cabFace(sf, ac, face)
			if !ok && strings.HasPrefix(face, "@") {
				ways := ""
				for _, f := range append(s.cabFacings(sf, c), sf.stand(c.Stand).Hdg) {
					if w := cabCompass(f); !strings.Contains(ways, w) {
						ways += util.Select(ways == "", "", " or ") + w
					}
				}
				return cabUnable("[unable to face|we can't face] " + cabCompass(cabCompass8[face[1:]]) + " [at this gate|from here], we can face " + ways)
			}
			s.cabTransponderOn(ac)
			s.cabStartPush(cab, sf, ac)
			waits := func(back speech.CommandIntent) speech.CommandIntent {
				if o := s.cabPushBlocked(sf, ac); o != nil {
					return keyUpIntents{back, cabReadback(", [we'll wait for the {actype} behind us|once the {actype} behind us is gone]", o.AircraftType)}
				}
				return back
			}
			if ok {
				c.PushHdg = h
				if face[0] == '@' {
					return waits(cabReadback("push and start approved, facing " + cabCompass(cabCompass8[face[1:]])))
				}
				return waits(cabReadback("push and start approved, facing {twy}", face))
			}
			return waits(cabReadback("[push and start approved|push approved]"))
		case c.Phase == CabPushing || c.Phase == CabPushed:
			return cabReadback("[we're already pushing|already off the gate]")
		}
		return cabUnable("[unable, we're not at the gate|say again?]")

	case "STANDBY":
		return cabReadback("[standing by|roger, standing by]")

	case "TAXI":
		via := cabVia(arg(args, 1))
		if rwy == "" {
			rwy = s.cabRunwayOfVia(cab, sf, c.Runway, via)
		}
		if !ground {
			return cabUnable("[we're in the air|say again?]")
		}
		if st := sf.stand(c.Stand); c.Phase == CabParked && st != nil && st.Push {
			return cabUnable("[we haven't pushed yet|we still need to push]")
		} else if c.Phase == CabPushing {
			return cabUnable("[we're still pushing|we're still on the tug], we'll call you for taxi")
		} else if c.Phase == CabLineUp || c.Phase == CabLinedUp || c.Phase == CabRoll || c.Phase == CabRollout {
			return cabUnable("[we're on the runway|unable, on the runway]")
		}
		if rwy == "" {
			return cabUnable("which runway?")
		}
		old := *c
		if reply := s.cabNoSuchTaxiway(cab, sf, ac, via); reply != nil {
			return reply
		}
		if !s.cabRouteToRunway(cab, sf, ac, rwy, via) {
			*c = old
			return cabUnable("[unable that route|we can't get there that way], say again the taxi route")
		}
		if reply := s.cabGapReply(cab, sf, ac, via); reply != nil {
			*c = old
			return reply
		}
		s.cabTransponderOn(ac)
		c.TaxiCleared, c.HoldPos, c.HoldTwy = true, false, ""
		c.Cross, c.LUAW, c.Takeoff = nil, false, false
		if c.Stand != "" && old.Phase <= CabPushed {
			cab.StandFree[c.Stand] = now.Add(2 * time.Minute)
		}
		c.setPhase(CabTaxi, now)
		c.NextCall = now.Add(10 * time.Second)
		s.cabPreferredHint(cab, ac, rwy)
		if len(via) == 0 {
			return cabReadback("[taxi to runway|runway] {rwy}", rwy)
		}
		return cabReadback("[runway {rwy}, taxi via|runway {rwy} via|taxi runway {rwy} via] {twy}", rwy, strings.Join(via, " "))

	case "RAMP":
		via := cabVia(arg(args, 1))
		if !ground || c.Phase < CabTaxi || c.Phase == CabRollout || c.Phase == CabLinedUp || c.Phase == CabRoll {
			return cabUnable("say again?")
		}
		old := *c
		if reply := s.cabNoSuchTaxiway(cab, sf, ac, via); reply != nil {
			return reply
		}
		// A part of the way: "taxi via Sierra, hold short of Bravo".
		short := ""
		for _, cmd := range s.keyUpCommands {
			if t, ok := strings.CutPrefix(cmd, "TW/HST/"); ok {
				short = t
			}
		}
		part := func() speech.CommandIntent {
			if !cab.isLocal(TCP(ac.ControllerFrequency)) && short == "" || !s.cabRoutePartial(cab, sf, ac, via, short) {
				return nil
			}
			c.HoldPos, c.HoldTwy, c.Cross = false, "", nil
			c.setPhase(CabTaxiIn, now)
			return cabReadback("[taxi via|via] {twy}", strings.Join(via, " "))
		}
		if short != "" {
			if back := part(); back != nil {
				return back
			}
		}
		if !s.cabRouteToStand(cab, sf, ac, via) {
			*c = old
			if back := part(); back != nil {
				return back
			}
			return cabUnable("[unable that route|we can't get there that way], say again the taxi route")
		}
		if _, _, _, gap := cabRouteGap(sf, c.Path, c.P, via); gap && cab.isLocal(TCP(ac.ControllerFrequency)) {
			fits := *c
			*c = old
			if back := part(); back != nil {
				return back
			}
			*c = fits
		}
		if reply := s.cabGapReply(cab, sf, ac, via); reply != nil {
			*c = old
			return reply
		}
		if c.Planned {
			s.cabUnplan(ac)
		}
		c.HoldPos, c.HoldTwy, c.Cross = false, "", nil
		c.setPhase(CabTaxiIn, now)
		c.NextCall = now.Add(10 * time.Second)
		if len(via) == 0 {
			return cabReadback("taxi to [parking|the ramp]")
		}
		return cabReadback("[taxi via|via|to the ramp via] {twy}", strings.Join(via, " "))

	case "HS":
		// Read back, always (7110.65 3-7-2).
		if !ground {
			return nil
		}
		if rwy != "" {
			strip := sf.StripOf(rwy)
			c.Cross = slices.DeleteFunc(c.Cross, func(r string) bool { return r == strip })
			if strip == sf.StripOf(c.Runway) && (c.Phase == CabHoldShort || c.Phase == CabTaxi) {
				c.LUAW, c.Takeoff = false, false
			}
			return cabReadback("hold short [of|] runway {rwy}", rwy)
		}
		return cabReadback("hold short")

	case "HST":
		if !ground {
			return nil
		}
		if c.Path != nil {
			brake := c.V * fpsPerKnot * c.V * fpsPerKnot / (2 * cabTaxiBrake * 1.6)
			if d, ok := sf.holdShortOf(c.Path, rwy, c.S+c.Half-40); !ok {
				return cabUnable("[unable, we don't go by {twy}|{twy} isn't on our route]", rwy)
			} else if d+25 < c.S+c.Half+brake {
				return cabUnable("[unable, we're already at {twy}|too late to hold short of {twy}]", rwy)
			}
		}
		c.HoldTwy, c.holdPath = rwy, nil
		return cabReadback("hold short [of|] {twy}", rwy)

	case "X":
		if !ground {
			return cabUnable("say again?")
		}
		c.HoldPos = false
		if rwy == "" {
			if h, last, ok := c.nextHold(sf); ok && !last {
				rwy = cab.runwayName(sf, h.Runway)
			} else {
				return cabUnable("[which runway|cross which runway]?")
			}
		}
		if strip := sf.StripOf(rwy); strip == "" {
			return cabUnable("cross which runway?")
		} else if !slices.Contains(c.Cross, strip) {
			if (c.Phase == CabClear || c.Partial) && cab.isLocal(TCP(ac.ControllerFrequency)) &&
				!slices.ContainsFunc(c.pathHolds(), func(h PathHold) bool { return h.Runway == strip && h.D > c.S }) {
				// Local has an arrival cross the next parallel itself.
				if !s.cabRouteAcross(cab, sf, ac, strip, arg(args, 1)) && !s.cabRouteAcross(cab, sf, ac, strip, "") {
					return cabUnable("[unable, we can't get to runway {rwy} from here|we don't see how to cross runway {rwy} from here]", rwy)
				}
				c.HoldTwy = ""
				c.setPhase(CabTaxiIn, now)
				c.NextCall = now.Add(10 * time.Second)
			}
			c.Cross = append(c.Cross, strip)
			s.cabUserCrosses(cab, sf, ac, strip)
		}
		if at := arg(args, 1); at != "" {
			return cabReadback("[cross|crossing] runway {rwy} at {twy}", rwy, at)
		}
		return cabReadback("[cross|crossing] runway {rwy}", rwy)

	case "HOLD":
		c.HoldPos = true
		return cabReadback("[holding position|hold position|holding]")

	case "CONT":
		c.HoldPos, c.HoldTwy = false, ""
		if c.Path == nil && c.Phase == CabClear {
			return cabUnable("where would you like us to go?")
		}
		return cabReadback("[continue taxi|continuing]")

	case "GIVE", "FOLG":
		o := s.cabFindTraffic(ac, arg(args, 0), true)
		if o == nil {
			return cabUnable("[say again the traffic|which traffic]?")
		}
		if what == "GIVE" {
			c.GiveWayTo = o.ADSBCallsign
			return cabReadback("[give way to|we'll give way to|behind] the {actype}", o.AircraftType)
		}
		c.Follow = o.ADSBCallsign
		// Without a route of its own it takes the way the other one has.
		if oc := o.Cab; len(c.Via) == 0 && len(oc.Via) > 0 && oc.Runway == c.Runway && oc.Phase == CabTaxi && (c.Phase == CabTaxi || c.Phase == CabPushed) {
			old := *c
			if !s.cabRouteToRunway(cab, sf, ac, c.Runway, oc.Via) {
				*c = old
			} else if c.Phase == CabPushed {
				c.TaxiCleared = true
				c.setPhase(CabTaxi, now)
			}
			c.Follow = o.ADSBCallsign
		}
		return cabReadback("[follow|we'll follow] the {actype}", o.AircraftType)

	case "CTC", "MON":
		c.SwitchLater = arg(args, 1) == "AFTER"
		return s.cabContact(cab, ac, what, rwy)

	///////////////////////////////////////////////////////////////////
	// Departures
	case "LUAW":
		if bad := s.cabBeforeRunway(sf, ac, &rwy); bad != nil {
			return bad
		}
		if c.Phase == CabLinedUp {
			return cabReadback("[already in position|we're in position], runway {rwy}", rwy)
		}
		c.LUAW = true
		return cabReadback("runway {rwy}, line up and wait", rwy)

	case "OWNRISK": // TW/OWNRISK/T or L: 7110.65 3-11-2 and 3-11-6
		if !isHelicopter(ac) {
			return cabUnable("say again?")
		}
		if ground && c.Phase <= CabPushed {
			s.cabHeliLeaves(cab, ac)
			return cabReadback("[departing at our own risk|at our own risk], " + cabCompass(a.Course) + "bound")
		} else if ground || a.Leg == LegHeliOut {
			return cabUnable("say again?")
		}
		if named := arg(args, 1); named != "" {
			at := func(st *SurfaceStand) bool { return st != nil && strings.EqualFold(cab.at().Ramps[st.Ramp], named) }
			if !at(sf.stand(c.Stand)) {
				if st := s.cabFreeStand(cab, sf, at); st != nil {
					c.Stand = st.ID
				}
			}
		}
		s.cabHeliLands(cab, sf, ac)
		return cabReadback("[landing at our own risk|at our own risk], " + s.cabRampName(ac))

	case "RNAV": // TW/RNAV/<fix>
		if !ground || ac.TypeOfFlight != av.FlightTypeDeparture {
			return nil
		}
		c.RNAVTo = rwy
		first := s.cabFirstFix(ac)
		switch {
		case rwy == "?" && first != "":
			c.RNAVTo = first // it knows which one it has to be
		case first == "" || vfr:
			return cabUnable("[say again the fix|say again]?")
		case rwy != first:
			return cabUnable("[we have {fix} as the first fix|our first fix is {fix}]", first)
		}
		return cabReadback("RNAV to {fix}", first)

	case "TKO":
		if isHelicopter(ac) && c.Phase <= CabPushed {
			s.cabHeliLeaves(cab, ac)
			s.cabOwnRiskHint(cab, ac, "departure from the ramp will be at your own risk, use caution\" (7110.65 3-11-2)")
			return cabReadback("cleared for takeoff")
		}
		if bad := s.cabBeforeRunway(sf, ac, &rwy); bad != nil {
			return bad
		}
		c.Takeoff = true
		if c.Phase == CabLinedUp {
			c.setPhase(CabRoll, now)
		}
		return cabReadback("[runway {rwy}, cleared for takeoff|cleared for takeoff runway {rwy}]", rwy)

	case "CXL":
		if c.Phase == CabRoll && c.V > 80 || !ground {
			return cabUnable("unable, [we're airborne|we're too fast]")
		}
		c.Takeoff = false
		if c.Phase == CabRoll {
			c.Abort = true
			return cabReadback("[aborting|aborting takeoff], runway {rwy}", c.Runway)
		}
		return cabReadback("[takeoff clearance cancelled|cancel takeoff clearance, holding in position]")

	case "HDG":
		h, _ := strconv.Atoi(rwy)
		if h < 1 || h > 360 {
			return cabUnable("say again the heading?")
		}
		a.Hdg, a.Turn = float32(h), av.TurnClosest
		dir := ""
		switch arg(args, 1) {
		case "L":
			a.Turn, dir = av.TurnLeft, "left "
		case "R":
			a.Turn, dir = av.TurnRight, "right "
		}
		if c.Phase == CabVFR && a.Leg != LegTouch {
			if a.Leg != LegUpwind || c.Alt > sf.Elevation+400 {
				a.Leg = LegHeading
			}
			a.Entry = ""
		} else if c.Phase == CabFinal {
			s.cabGoAround(cab, sf, ac, "TWR")
		}
		return cabReadback(dir+"heading {hdg}", h)

	case "RH":
		a.Hdg = 0
		return cabReadback("[runway heading|fly runway heading]")

	case "ALT":
		alt, _ := strconv.Atoi(rwy)
		if alt < 500 {
			return cabUnable("say again the altitude?")
		}
		a.Alt = float32(alt)
		return cabReadback("[maintain|] {alt}", alt)

	case "ONC":
		if !vfr {
			return nil
		}
		a.OnWay, a.Hdg, a.Alt = true, 0, 0
		if a.Leg == LegUpwind && c.Alt > sf.Elevation+500 {
			a.Leg = LegOnCourse
		}
		return cabReadback("[on course|own navigation], " + cabCompass(a.Course) + "bound")

	case "FCA":
		if ground {
			return nil
		}
		c.SwitchTo, c.SwitchAt = "DEP", now.Add(3*time.Second)
		return keyUpGoodDayIntent{}

	///////////////////////////////////////////////////////////////////
	// Arrivals
	case "LAND", "TNG", "SNG", "LOW", "OPT":
		if ground && !(c.Phase == CabVFR) {
			return cabUnable("[we're on the ground|say again]?")
		} else if c.Phase == CabGoAround {
			return cabUnable("[we're already going around|unable, we're on the go]")
		}
		if isHelicopter(ac) && (rwy == "" || a.Ramp) && c.Phase == CabVFR && !a.inPattern() {
			s.cabHeliLands(cab, sf, ac)
			s.cabOwnRiskHint(cab, ac, "landing at the ramp will be at your own risk, use caution\" (7110.65 3-11-6)")
			return cabReadback("cleared to land, " + s.cabRampName(ac))
		}
		if rwy != "" && rwy != c.Runway {
			if c.Phase == CabFinal {
				if !s.cabSidestep(sf, ac, rwy) {
					return cabUnable("unable runway {rwy}, we're lined up for {rwy}", rwy, c.Runway)
				}
			} else if vfr && c.Runway != "" && a.Leg != LegInbound && a.Leg != LegEntry && a.Leg != LegHeading {
				if !s.cabVFRChangeRunway(sf, ac, rwy) {
					return cabUnable("[unable|negative], we're set up for runway {rwy}", c.Runway)
				}
			} else {
				c.Runway = rwy
			}
		}
		if c.Runway == "" {
			return cabUnable("which runway?")
		}
		c.Land = what
		if vfr && a.Leg == LegInbound && a.Entry == "" {
			a.Bravo = true
			a.Entry = "STR"
		}
		words := map[string]string{"LAND": "cleared to land", "TNG": "cleared touch and go", "SNG": "cleared stop and go",
			"LOW": "cleared low approach", "OPT": "cleared for the option"}[what]
		if a.Number > 1 {
			n := a.Number
			a.Number = 0
			return cabReadback("[runway {rwy}, "+words+", number {num}|"+words+" runway {rwy}, number {num}]", c.Runway, n)
		}
		return cabReadback("["+words+" runway {rwy}|runway {rwy}, "+words+"|"+words+" {rwy}]", c.Runway)

	case "CXLLAND":
		c.Land = ""
		return cabReadback("landing clearance cancelled, [continuing|continue]")

	case "CONTAPP":
		return cabReadback("[continue|continuing|continue approach]")

	case "GA":
		if ground && c.Phase != CabRollout {
			return cabUnable("[we're on the ground|say again]?")
		} else if c.Phase == CabRollout {
			return cabUnable("unable, we're on the rollout")
		}
		s.cabGoAround(cab, sf, ac, "TWR")
		return cabReadback("going around")

	case "CHG":
		if c.Phase == CabFinal && s.cabSidestep(sf, ac, rwy) {
			return cabReadback("[change to|sidestep] runway {rwy}", rwy)
		} else if vfr && s.cabVFRChangeRunway(sf, ac, rwy) {
			return cabReadback("[change to|we'll go for] runway {rwy}", rwy)
		} else if ground && c.Phase <= CabPushed {
			c.Runway = rwy
			return cabReadback("runway {rwy}", rwy)
		}
		return cabUnable("unable runway {rwy}", rwy)

	case "EXIT":
		if c.Phase != CabFinal && c.Phase != CabRollout && c.Phase != CabVFR {
			return nil
		}
		c.ExitSide, c.ExitTwy = arg(args, 0), arg(args, 1)
		if c.Phase == CabRollout {
			s.cabPlanExit(cab, sf, ac)
			if want := arg(args, 1); want != "" && c.ExitTwy != want {
				return cabUnable("unable {twy}, we'll take {twy}", want, c.ExitTwy)
			}
		}
		side := map[string]string{"L": "left ", "R": "right "}[arg(args, 0)]
		if t := arg(args, 1); t == "" && side != "" {
			return cabReadback("[turn off " + side + "when able|" + side + "when able]")
		} else if t != "" {
			return cabReadback(side+"[at|on] {twy}", t)
		}
		return cabReadback(side + "[turn off|when able]")

	///////////////////////////////////////////////////////////////////
	// The traffic pattern, and the Class B
	case "BRAVO":
		if classC {
			if hundreds, _ := strconv.Atoi(rwy); hundreds > 0 && !ground {
				a.Alt = float32(hundreds) * 100
				return cabReadback("[transition approved|roger], at or below {alt}", hundreds*100)
			}
			return cabReadback(util.Select(a.Transit, "[transition approved|roger, transition approved]", "[roger|wilco]"))
		}
		if hundreds, _ := strconv.Atoi(rwy); hundreds > 0 && !ground {
			alt := float32(hundreds) * 100
			if a.Bravo = true; a.Alt == 0 && c.Alt > alt || a.Alt > alt {
				a.Alt = alt // "at or below"
			}
			through := util.Select(a.Transit, "through", "into")
			return cabReadback("cleared "+through+" the [Bravo|class Bravo], at or below {alt}", int(alt))
		}
		if a.Transit {
			a.Bravo = true
			return cabReadback("[cleared through the Bravo|cleared through the class Bravo]")
		}
		if a.Bravo {
			return cabReadback("[cleared into the Bravo|cleared into the class Bravo]")
		}
		a.Bravo = true
		return cabReadback("cleared into the [class Bravo|Bravo]")

	case "OUTSIDE":
		a.Bravo = false
		if a.Leg == LegInbound || a.Leg == LegEntry {
			a.Leg, a.Entry = LegOutside, ""
		}
		return cabReadback("[remain outside the Bravo|we'll stay outside the Bravo]")

	case "PAT": // TW/PAT/<leg>/<L|R>/<runway>
		if ground || !vfr {
			return cabUnable("say again?")
		}
		if r := arg(args, 2); r != "" {
			c.Runway = r
		}
		if c.Runway == "" {
			return cabUnable("which runway?")
		}
		if d := arg(args, 1); d != "" {
			a.Right = d == "R"
		} else if arg(args, 0) != "STR" {
			pt, _ := s.cabPatternFor(sf, ac)
			_, y := pt.frame(c.P)
			a.Right = y > 0
		}
		a.Entry, a.Hdg, a.Via, a.Made = arg(args, 0), 0, nil, true
		if a.Leg == LegHeading || a.Leg == LegOnCourse || a.inPattern() && a.Leg != LegTouch {
			a.Leg = LegEntry
		}
		leg := map[string]string{"DW": "downwind", "BASE": "base", "XW": "crosswind", "STR": "straight in"}[a.Entry]
		side := util.Select(a.Right, "right ", "left ")
		if a.Entry == "STR" {
			side = ""
		}
		back := cabReadback("[enter |make |]"+side+leg+" runway {rwy}", c.Runway)
		if a.Entry == "STR" {
			back = cabReadback("[make |]straight in, runway {rwy}", c.Runway)
		}
		if !a.Bravo && !classC {
			// It has to hear the words (7110.65 7-9-2).
			c.Told["NOBRAVO"] = now
			return keyUpIntents{back, cabReadback(", [and confirm we're cleared into the Bravo|are we cleared into the Bravo]?")}
		}
		return back

	case "TFC": // make left or right traffic
		a.Right = rwy == "R"
		a.Made = true
		if r := arg(args, 1); r != "" {
			c.Runway = r
		}
		return cabReadback(util.Select(a.Right, "right", "left") + " [traffic|closed traffic]")

	case "EXT":
		a.Extend = true
		leg := map[string]string{"DW": "downwind", "UP": "upwind", "XW": "crosswind"}[rwy]
		return cabReadback("[extend|extending] " + util.Select(leg != "", leg, "downwind"))

	case "TB", "TX":
		if a.Leg != LegDownwind && a.Leg != LegUpwind && a.Leg != LegCrosswind {
			return cabUnable("[say again|we're not on that leg]?")
		}
		a.TurnNow, a.Extend, a.Follow = true, false, ""
		return cabReadback(util.Select(what == "TB", "[turning base|turn base]", "[turning crosswind|turn crosswind]"))

	case "SHORT":
		a.Short, a.Extend = true, false
		return cabReadback("[short approach|make short approach]")

	case "CIRC": // TW/CIRC/<L|R>/<degrees>
		deg, _ := strconv.Atoi(arg(args, 1))
		if deg == 0 {
			deg = 360
		}
		if !vfr {
			return cabUnable("unable")
		}
		a.Circle = util.Select(rwy == "L", float32(-deg), float32(deg))
		return cabReadback("[make a |]"+util.Select(rwy == "L", "left", "right")+" {num}", deg)

	case "STURN":
		if !vfr {
			return cabUnable("[unable S turns|unable], we can slow [down|to final approach speed]")
		}
		a.STurn = 48
		return cabReadback("[S turns approved|S turns]")

	case "SLOW":
		a.Slow, a.Fast = true, false
		return cabReadback("[slowing to final approach speed|slowing|slowest practical]")

	case "FAST":
		a.Fast, a.Slow = true, false
		return cabReadback("[maximum forward speed|best forward speed|keeping the speed up]")

	case "SEQ":
		n, _ := strconv.Atoi(rwy)
		a.Number = n
		return cabReadback("number {num}", n)

	case "FOL":
		if ground {
			return s.cabInstruction(cab, sf, ac, "FOLG", args)
		}
		o := s.cabFindTraffic(ac, rwy, false)
		if o == nil {
			return cabReadback("[negative contact, looking|looking for the traffic]")
		}
		a.Follow, a.Extend = o.ADSBCallsign, false
		// It names the type only if that is what the controller called it.
		named := rwy == "" || slices.ContainsFunc(strings.Split(rwy, "."), func(d string) bool { return cabTypeMatches(o, d) })
		switch far := o.Cab.P.dist(c.P) > 6*feetPerNM; {
		case far && named: // it will see it soon
			return cabReadback("looking for the {actype}", o.AircraftType)
		case far:
			return cabReadback("looking for the traffic")
		case named:
			return cabReadback("[traffic in sight|we have the traffic], [follow|following] the {actype}", o.AircraftType)
		}
		return cabReadback("[traffic in sight|we have the traffic], [we'll follow|following]")

	case "TRF":
		o := s.cabFindTraffic(ac, rwy, false)
		if o == nil || o.Cab.P.dist(c.P) > 5*feetPerNM {
			return cabReadback("[looking|looking for the traffic|negative contact]")
		}
		return cabReadback("[traffic in sight|we have the traffic in sight]")

	case "RPT":
		a.Report = rwy
		words := map[string]string{"DOWNWIND": "midfield downwind", "BASE": "base", "FINAL": "two mile final"}[rwy]
		if words == "" {
			return cabReadback("wilco")
		}
		return cabReadback("[report|we'll report|wilco,] " + words)

	case "RHELI":
		a.Ramp = true
		return nil

	case "INTENT":
		if vfr {
			if ac.IsArrival() || a.Laps > 0 {
				return cabReadback(util.Select(a.Laps > 0, "[touch and go|we'd like touch and go's]", "[full stop|this will be a full stop]"))
			}
			return cabReadback(s.cabVFRWants(ac))
		}
		return cabReadback("runway {rwy}", c.Runway)
	}
	s.lg.Warnf("%s: cab: unknown instruction %q %v", ac.ADSBCallsign, what, args)
	return cabUnable("say again?")
}

// cabFirstFix is the first waypoint of an RNAV departure, "" for one that is
// not on an RNAV SID.
func (s *Sim) cabFirstFix(ac *Aircraft) string {
	if c, sf := ac.Cab, s.cabSurface(); c != nil && sf != nil && sf.StripOf(c.Runway) == sf.StripOf(s.KeyUpCab.at().Crossing) {
		return "" // runway heading
	}
	if len(ac.SID) < 5 || s.KeyUpCab.at().Gates[ac.SID[:5]] == "" || ac.FlightRules != av.FlightRulesIFR {
		return ""
	}
	for _, wp := range ac.Nav.Waypoints {
		if len(wp.Fix) == 5 && wp.Fix[0] != '_' && !strings.ContainsAny(wp.Fix, "0123456789-/") {
			return wp.Fix
		}
	}
	return ""
}

// cabHeliLeaves has a helicopter lift off from the ramp, cabHeliLands has it
// come in to one.
func (s *Sim) cabHeliLeaves(cab *KeyUpCab, ac *Aircraft) {
	c := ac.Cab
	s.cabTransponderOn(ac)
	c.setPhase(CabVFR, s.State.SimTime)
	c.Air.Leg, c.Air.Bravo, c.Departed = LegHeliOut, true, true
	cab.StandFree[c.Stand] = s.State.SimTime
}

func (s *Sim) cabHeliLands(cab *KeyUpCab, sf *Surface, ac *Aircraft) {
	c := ac.Cab
	c.Air.Leg, c.Air.Bravo, c.Land = LegHeliIn, true, "LAND"
	if c.Stand == "" {
		if st := s.cabStandFor(cab, sf, "GA", "", 1); st != nil {
			c.Stand = st.ID
		}
	}
}

// cabOwnRiskHint says what the phrase for a ramp is: it is not a movement
// area, so there is no clearance to give there. Once a session is enough.
func (s *Sim) cabOwnRiskHint(cab *KeyUpCab, ac *Aircraft, phrase string) {
	if key := "OWNRISK" + phrase[:7]; cab.user(TCP(ac.ControllerFrequency)) && !cab.Warned[key] {
		if cab.Warned == nil {
			cab.Warned = make(map[string]bool)
		}
		cab.Warned[key] = true
		s.cabHint(cab, ac, string(ac.ADSBCallsign)+": a ramp is not a movement area: \""+phrase)
	}
}

// cabVia splits the taxiways of a clearance.
func cabVia(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ".")
}

// cabBeforeRunway checks whether an aircraft can go on to a runway, and
// fills in the runway if the controller left it out. The answer is nil if it
// can.
func (s *Sim) cabBeforeRunway(sf *Surface, ac *Aircraft, rwy *string) speech.CommandIntent {
	c := ac.Cab
	if *rwy == "" {
		*rwy = c.Runway
	}
	switch c.Phase {
	case CabHoldShort, CabLineUp, CabLinedUp, CabTaxi:
	case CabParked, CabPushing, CabPushed:
		return cabUnable("[we're still on the ramp|we haven't taxied yet]")
	case CabRoll:
		return cabUnable("we're rolling")
	default:
		return cabUnable("[say again|say again, who was that for]?")
	}
	if sf.StripOf(*rwy) != sf.StripOf(c.Runway) {
		return cabUnable("[we're at runway {rwy}|we're holding short of runway {rwy}]", c.Runway)
	}
	if *rwy != c.Runway && c.Phase != CabTaxi {
		return cabUnable("[confirm runway {rwy}|we have runway {rwy}]?", c.Runway)
	}
	return nil
}

// cabContact switches a pilot to ground, tower or departure.
func (s *Sim) cabContact(cab *KeyUpCab, ac *Aircraft, what, who string) speech.CommandIntent {
	c := ac.Cab
	verb := util.Select(what == "MON", "monitor ", "")
	name, to := "", TCP("")
	switch who {
	case "T":
		name, to = "tower", cab.local(c.Runway)
	case "G":
		name, to = "ground", s.cabNextGround(cab, ac)
	case "D":
		if c.onSurface() {
			return cabUnable("[we're still on the ground|say again]?")
		}
		c.SwitchTo, c.SwitchAt = "DEP", s.State.SimTime.Add(s.Rand.DurationRange(2*time.Second, 5*time.Second))
		if fp := s.cabFlightPlan(ac); fp != nil {
			if ctrl := s.State.Controllers[fp.InboundHandoffController]; ctrl != nil && c.Phase == CabClimb {
				return keyUpIntents{cabReadback("[over to |]departure[ on|] {freq}", ctrl.Frequency), keyUpGoodDayIntent{}}
			}
		}
		return cabReadback("[over to departure|departure], [good day|so long|thanks]")
	default:
		return nil
	}
	if TCP(ac.ControllerFrequency) == to {
		return cabUnable("[we're with you on this frequency|we're on your frequency already]")
	}
	if z := cab.at().LocalTaxi; who == "G" && z != nil && c.Phase == CabClear && z.In(c.P) && !cab.oneMind(to, TCP(ac.ControllerFrequency)) && !cab.Warned["LOCALTAXI"] {
		if cab.Warned == nil {
			cab.Warned = make(map[string]bool)
		}
		cab.Warned["LOCALTAXI"] = true
		s.cabHint(cab, ac, fmt.Sprintf("%s: taxiway %s between the parallels is Local's. Have it cross runway %s, or taxi via %s to hold short of %s, before you send it to ground",
			ac.ADSBCallsign, z.Name, cab.runwayName(s.cabSurface(), s.cabSurface().StripOf(z.Across)), z.Name, z.Short))
	}
	if what == "MON" {
		c.Told["MONITOR"] = s.State.SimTime
	} else {
		delete(c.Told, "MONITOR")
	}
	c.SwitchTo, c.SwitchAt = to, s.State.SimTime.Add(s.Rand.DurationRange(2*time.Second, 5*time.Second))
	if later := "[on the other side|when we're across]"; c.SwitchLater && c.Path != nil {
		if len(c.Cross) == 0 && c.HoldTwy != "" {
			later = "when we hold short"
		}
		if ctrl := s.State.Controllers[ControlPosition(to)]; ctrl != nil {
			return cabReadback(name+"[ on {freq}|] "+later, ctrl.Frequency)
		}
		return cabReadback(name + " " + later)
	}
	if ctrl := s.State.Controllers[ControlPosition(to)]; ctrl != nil {
		return cabReadback(verb+"[over to "+name+"|"+name+" on {freq}|"+name+"]", ctrl.Frequency)
	}
	return cabReadback(verb + name)
}

func (c *KeyUpCabAC) pathHolds() []PathHold {
	if c.Path == nil {
		return nil
	}
	return c.Path.Holds
}

// cabRunwayOfVia is the runway a taxi clearance without one is for: the one
// the last taxiway leads to, if that is not the one it has ("taxi November,
// Mike one" is to 36L).
func (s *Sim) cabRunwayOfVia(cab *KeyUpCab, sf *Surface, has string, via []string) string {
	if len(via) == 0 {
		return has
	}
	strips := map[string]bool{}
	for _, h := range sf.Holds {
		if sf.holdTwy[h.Node] == via[len(via)-1] {
			strips[h.Runway] = true
		}
	}
	if len(strips) != 1 || strips[sf.StripOf(has)] {
		return has
	}
	for strip := range strips {
		if rwy := cab.runwayName(sf, strip); rwy != strip {
			return rwy
		}
	}
	return has
}

// cabPreferredHint says so when ground sends an aircraft to another runway
// than the one for its departure (Sam, 1-1); 9/27 is for who asks for it.
func (s *Sim) cabPreferredHint(cab *KeyUpCab, ac *Aircraft, rwy string) {
	c := ac.Cab
	want := cab.preferredRunway(ac)
	if want == "" || want == rwy || c.Wants == rwy || rwy == cab.at().Crossing || !cab.user(TCP(ac.ControllerFrequency)) || c.told("PREF") {
		return
	}
	c.Told["PREF"] = s.State.SimTime
	s.cabHint(cab, ac, fmt.Sprintf("%s: the %s departure (%s) normally goes from runway %s in %s flow", ac.ADSBCallsign, ac.SID, c.Fix, want,
		util.Select(cab.North, "north", "south")))
}

// cabNextGround is the ground an aircraft is sent to: the one whose part it
// is in, or, from a ground position, the next one on its way.
func (s *Sim) cabNextGround(cab *KeyUpCab, ac *Aircraft) TCP {
	c := ac.Cab
	to, now := cab.ground(c.P), TCP(ac.ControllerFrequency)
	if to != now || c.Path == nil {
		return to
	}
	for d := c.S; d < c.Path.length(); d += 50 {
		if p, _ := c.Path.at(d); cab.ground(p) != now {
			return cab.ground(p)
		}
	}
	return to
}

// cabSidestep changes an arrival on final to a parallel runway.
func (s *Sim) cabSidestep(sf *Surface, ac *Aircraft, rwy string) bool {
	c := ac.Cab
	_, thr, far, ok := sf.RunwayEnd(rwy)
	_, _, _, ok2 := sf.RunwayEnd(c.Runway)
	if !ok || !ok2 || c.D < 2 {
		return false
	}
	u := far.sub(thr).scale(1 / far.dist(thr))
	if cabAbs(turnFrom(feetHeading(u), c.Hdg)) > 10 {
		return false
	}
	d := c.P.sub(thr)
	c.D, c.Lat = -d.dot(u)/feetPerNM, d.dot(FeetPt{u[1], -u[0]})
	c.Runway = rwy
	return true
}

// cabVFRChangeRunway gives a VFR aircraft another runway, if it is not too
// close in.
func (s *Sim) cabVFRChangeRunway(sf *Surface, ac *Aircraft, rwy string) bool {
	c := ac.Cab
	if _, _, _, ok := sf.RunwayEnd(rwy); !ok {
		return false
	}
	if pt, ok := s.cabPatternFor(sf, ac); ok && c.Air.Leg == LegFinal {
		if x, _ := pt.frame(c.P); x > -6000 {
			return false
		}
	}
	c.Runway = rwy
	c.Land = ""
	return true
}

// cabFindTraffic finds the aircraft the controller described: by callsign,
// by type, or, with nothing understood of it, the likeliest one: on the
// surface the nearest that moves, in the air the one ahead for the same
// runway.
func (s *Sim) cabFindTraffic(ac *Aircraft, desc string, surface bool) *Aircraft {
	c := ac.Cab
	sf := s.cabSurface()
	var best *Aircraft
	bestScore, fits := float32(-1e9), false
	for _, cs := range util.SortedMapKeys(s.Aircraft) {
		o := s.Aircraft[cs]
		if o == ac || o.Cab == nil || o.Cab.onSurface() != surface || o.Cab.Phase == CabParked || o.Cab.Phase == CabArrived ||
			o.Cab.Phase == CabClimb {
			continue
		}
		score := -o.Cab.P.dist(c.P) / 1000
		if !surface {
			if o.Cab.Runway == c.Runway {
				score += 20
			}
			if pt, ok := s.cabPatternFor(sf, ac); ok {
				ox, oy := pt.frame(o.Cab.P)
				if cabAbs(oy) < 2500 && ox < 0 && ox > -7*feetPerNM {
					score += 10
				}
			}
		} else if score < -4 {
			continue
		}
		ok := desc == ""
		if desc != "" {
			switch {
			case string(cs) == desc:
				score, ok = score+1000, true
			default:
				for _, d := range strings.Split(desc, ".") {
					if d == "COMPANY" {
						d = string(ac.ADSBCallsign)[:min(3, len(ac.ADSBCallsign))]
					}
					switch {
					case strings.HasSuffix(string(cs), d) && len(d) > 1:
						score, ok = score+200, true // its flight number
					case cabTypeMatches(o, d):
						score, ok = score+100, true
					case cabLightMaker(d) && o.Cab.Size <= 1 && o.FlightRules == av.FlightRulesVFR:
						score, ok = score+40, true // a Cessna, a Piper: who can tell from there
					default:
						score -= 50
					}
				}
			}
		}
		if score > bestScore {
			best, bestScore, fits = o, score, ok
		}
	}
	if !fits && !surface {
		return nil // nothing like it: the pilot keeps looking
	}
	return best
}

// cabLightMaker reports whether a word is one controllers use for any light
// aircraft.
func cabLightMaker(d string) bool {
	return slices.Contains([]string{"CESSNA", "SKYHAWK", "SKYLANE", "CHEROKEE", "PIPER", "WARRIOR", "ARCHER", "CIRRUS", "DIAMOND"}, strings.ToUpper(d))
}

// cabTypeMatches reports whether a description, as speech recognition
// wrote it, fits the aircraft: its type, its maker, or its airline.
func cabTypeMatches(ac *Aircraft, desc string) bool {
	desc = strings.ToUpper(desc)
	if desc == ac.AircraftType || len(desc) >= 3 && strings.HasPrefix(string(ac.ADSBCallsign), desc) {
		return true
	}
	t := ac.AircraftType
	any := func(prefixes ...string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(t, p) })
	}
	switch desc {
	case "CESSNA", "SKYHAWK", "SKYLANE":
		return any("C1", "C2", "C5", "C6", "C7")
	case "CHEROKEE", "PIPER", "WARRIOR", "ARCHER", "SEMINOLE":
		return any("P28", "PA")
	case "CIRRUS":
		return any("SR")
	case "BONANZA", "BARON", "BEECH":
		return any("BE")
	case "DIAMOND":
		return any("DA")
	case "BOEING":
		return any("B7", "B3")
	case "AIRBUS":
		return any("A3", "A2")
	case "EMBRAER":
		return any("E1", "E7", "E9", "E4")
	case "CRJ", "REGIONAL":
		return any("CRJ", "E1", "E7")
	case "HELICOPTER", "HELO":
		return isHelicopter(ac)
	case "MD":
		return any("MD")
	case "CARAVAN":
		return any("C208")
	case "HEAVY":
		perf := db.DB.AircraftPerformance[t]
		return perf.WeightClass == "H" || perf.WeightClass == "J"
	}
	// "737", "A320", "MD11": the digits.
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, desc)
	return len(digits) >= 2 && strings.Contains(t, digits[:2]) && (len(digits) < 3 || strings.Contains(t, digits[:3]) || t[len(t)-1] >= 'A' || digits[0] == '7')
}
