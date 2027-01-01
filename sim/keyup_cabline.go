// sim/keyup_cabline.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: the landline in the tower cab (Sam, 31-12). Ground asks local for
// every crossing of a runway that is in use (MEM ATCT SOP 3-1-1):
//
//	G: "Local, Ground, one to cross runway 27 at Bravo."
//	L: "Approved, SV."
//	G: "Roger, RL."
//	G: "Crossing complete."
//
// or, when it does not fit yet (Sam, 1-1):
//
//	L: "Standby."
//	L: "Ground, Local."
//	G: "Ground."
//	L: "One to cross 27 at Bravo approved, SV."
//	G: "Roger, RL."
//
// Two controllers, one on ground and one on local, settle it between them,
// outside the sim: then ground just gives the crossing clearance.
//
// and local may start it: "Cross runway 27 at Bravo". The sim plays the
// position the controller did not take. A runway that is not in use has
// blanket crossings, if the airport's data says so.
//
// After a go-around local tells departure (SOP 4-1-3), M03 at Memphis:
//
//	L: "M03, Local."
//	D: "M03."
//	L: "FedEx 123 going around, climbing 5,000, runway heading."
//	D: "Roger, departures released, HK."  or  "Hold departures, HK."
//	D: "Local, M03, departures released, HK."
//
// The automatic releases end with the go-around (Sam, 1-1): until departure
// gives them back nobody is cleared for takeoff, other than one that local
// asked a release for and got.
//
// What was said comes from speech/stt/phraseology_landline.go as
// LL/<what>/<arguments>.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

// CabCrossing is a crossing ground and local talked about.
type CabCrossing struct {
	Runway   string // the strip
	Twy      string // "P", or "P.S3" for more than one; "" if it was not said
	N        int    // how many aircraft
	At       Time   // when it was asked, or approved
	Asked    bool   // the sim's ground waits for the controller's answer
	Waiting  bool   // the sim's local said to stand by
	Standby  bool   // the controller, as local, said so
	Calls    int    // how often the sim's local called back about it
	CalledAt Time
	Approved bool
	Cleared  int  // how many got their crossing clearance
	Crossed  int  // how many are across
	Done     Time // when the last one was across
	Hinted   bool
	By       TCP // the ground position that asked
}

// CabRelease is what there is of releases after a go-around.
type CabRelease struct {
	Held   bool // departures wait
	Since  Time
	Told   bool // local told departure
	By     TCP  // the local that did
	CallAt Time // when departure gives them back, if it held them
	Single map[av.ADSBCallsign]bool
}

// cabHoldReleases ends the automatic releases, for an IFR go-around. With
// the TRACON in the same sim nobody gives them back: its controllers and
// the tower's work that out.
func (s *Sim) cabHoldReleases(cab *KeyUpCab) {
	if cab.Combined || !cab.UserTower {
		return // the sim's local settles it at once
	}
	cab.Release = CabRelease{Held: true, Since: s.State.SimTime, Single: make(map[av.ADSBCallsign]bool)}
}

// cabReleased reports whether departure lets an aircraft go.
func (cab *KeyUpCab) cabReleased(ac *Aircraft) bool {
	return !cab.Release.Held || cab.Release.Single[ac.ADSBCallsign] || ac.FlightRules != av.FlightRulesIFR
}

// cabDeparture's initials on the landline.
func (s *Sim) cabDepInitials(cab *KeyUpCab) string {
	if cab.DepInitials == "" {
		const letters = "ABCDEFGHJKLMNPRSTW"
		cab.DepInitials = string(letters[s.Rand.Intn(len(letters))]) + string(letters[s.Rand.Intn(len(letters))])
	}
	return cab.DepInitials
}

// cabDepName is how departure answers the line: M03 at Memphis.
func (s *Sim) cabDepName() string {
	return s.KeyUpCab.at().Departure
}

// cabActive reports whether a strip is in use: the parallels always are, the
// crossing runway while there is traffic for it.
func (s *Sim) cabActive(cab *KeyUpCab, sf *Surface, strip string) bool {
	if strip != sf.StripOf(cab.at().Crossing) {
		return true
	}
	if s.State.LaunchConfig.KeyUpCab.Runway27 > 0 && !cab.Combined {
		return true
	}
	if cab.Combined {
		for _, r := range s.State.ArrivalRunways {
			if r.Airport == cab.Airport && sf.StripOf(r.Runway.Base()) == strip {
				return true
			}
		}
	}
	for _, ac := range s.Aircraft {
		if ac.Cab != nil && ac.Cab.Runway != "" && sf.StripOf(ac.Cab.Runway) == strip && ac.Cab.Phase != CabParked &&
			ac.Cab.Phase != CabTaxiIn && ac.Cab.Phase != CabArrived && ac.Cab.Phase != CabClear && ac.Cab.Phase != CabClimb {
			return true
		}
	}
	return false
}

// cabCoordinates reports whether a crossing of the strip has to be
// coordinated between ground and local.
func (s *Sim) cabCoordinates(cab *KeyUpCab, sf *Surface, strip string) bool {
	return cab.UserGround != cab.UserTower && (s.cabActive(cab, sf, strip) || !sf.BlanketCrossings)
}

// cabReserved reports whether local gave the runway to ground for a crossing.
func (cab *KeyUpCab) cabReserved(strip string, now Time) bool {
	return slices.ContainsFunc(cab.Crossings, func(x *CabCrossing) bool {
		return x.Runway == strip && x.Approved && x.Done.IsZero() && now.Sub(x.At) < 100*time.Second
	})
}

// cabLineSay queues what the other end of the landline says: "T" for local,
// "G" for ground, "D" for departure. pos is the controller who hears it.
func (s *Sim) cabLineSay(cab *KeyUpCab, pos TCP, who string, delay time.Duration, text string, args ...any) {
	if !cab.user(pos) {
		return
	}
	// Any aircraft carries it, one that stays for a while.
	var carrier *Aircraft
	for _, ac := range util.SortedMap(s.Aircraft) {
		if ac.Cab != nil && (carrier == nil || ac.Cab.Phase < carrier.Cab.Phase) {
			carrier = ac
		}
	}
	if carrier == nil {
		return
	}
	s.addPendingContact(PendingContact{
		ADSBCallsign:         carrier.ADSBCallsign,
		TCP:                  pos,
		ReadyTime:            s.State.SimTime.Add(delay),
		Type:                 PendingTransmissionCabLine,
		KeyUpTopic:           who,
		PrebuiltTransmission: speech.MakeContactTransmission(text, args...),
	})
}

func (s *Sim) cabLineVoice(who string) string {
	return s.VoiceAssigner.GetVoice(av.ADSBCallsign("KEYUP_CAB_"+who), s.textRand)
}

// cabInitials are the operating initials of the other position.
func (s *Sim) cabInitials(cab *KeyUpCab) string {
	if cab.Initials == "" {
		const letters = "ABCDEFGHJKLMNPRSTW"
		cab.Initials = string(letters[s.Rand.Intn(len(letters))]) + string(letters[s.Rand.Intn(len(letters))])
	}
	return cab.Initials
}

func cabCount(n int) string {
	return []string{"one", "one", "two", "three", "four", "five", "six"}[min(max(n, 0), 6)]
}

// cabCrossText is "one to cross 27 at bravo and sierra three".
func cabCrossText(cab *KeyUpCab, sf *Surface, x *CabCrossing) (string, []any) {
	text, args := cabCount(x.N)+" to cross {rwy}", []any{cab.runwayName(sf, x.Runway)}
	for i, twy := range cabVia(x.Twy) {
		text, args = text+util.Select(i == 0, " at {twy}", " and {twy}"), append(args, twy)
	}
	return text, args
}

// at reports whether a crossing is at a taxiway, or at any if it was not
// said where.
func (x *CabCrossing) at(twy string) bool {
	return x.Twy == "" || twy == "" || slices.Contains(cabVia(x.Twy), twy)
}

// KeyUpCabLine takes what a controller said on the landline.
func (s *Sim) KeyUpCabLine(tcw TCW, command string) {
	cab, sf := s.KeyUpCab, s.cabSurface()
	if cab == nil || sf == nil {
		return
	}
	defer s.publish()
	local, ground := cab.cabPosOf(tcw)
	if local == "" && ground == "" {
		return
	}
	f := strings.Split(command, "/")
	what := arg(f, 1)
	now := s.State.SimTime
	// The pilots leave the controller to it until the line is free again.
	cab.LineUntil = now.Add(util.Select(what == "ROGER" || what == "DONE", 2*time.Second, 9*time.Second))
	soon := s.Rand.DurationRange(700*time.Millisecond, 2200*time.Millisecond)
	// Who is at the other end: the sim's ground or local, if it has one.
	me, other := util.Select(local != "", local, ground), util.Select(local != "", "G", "T")
	both := cab.UserGround && cab.UserTower
	say := func(who string, text string, args ...any) { s.cabLineSay(cab, me, who, soon, text, args...) }
	if what == "ASK" {
		// Ground asks, local tells.
		what = util.Select(local != "", "CROSS", "REQ")
	}
	strip := sf.StripOf(arg(f, 2))
	twy := arg(f, 3)

	// What is waiting to be said to this controller on the line is moot now.
	s.PendingContacts[me] = slices.DeleteFunc(s.PendingContacts[me], func(pc PendingContact) bool { return pc.Type == PendingTransmissionCabLine })

	switch what {
	case "CALL":
		if x := cab.calling(); x != nil && ground != "" && !both {
			s.cabApprove(cab, sf, x, soon) // "Ground": the answer to its call
			return
		}
		if !both {
			say(other, util.Select(other == "T", "[Local|Local, go ahead]", "[Ground|Ground, go ahead]"))
		}

	case "DEP":
		if !cab.Combined {
			say("D", util.Select(s.cabDepName() == "M03", "M 0 3", "[departure|departure, go ahead]"))
		}

	case "GA":
		// "FDX123 going around, runway heading and five thousand."
		if cab.Combined || local == "" {
			return
		}
		var ga *Aircraft
		for _, ac := range util.SortedMap(s.Aircraft) {
			if ac.Cab == nil || !ac.WentAround || ac.Cab.onSurface() || ac.FlightRules != av.FlightRulesIFR {
				continue
			}
			if d := cabDigits(string(ac.ADSBCallsign)); d != "" && d == arg(f, 2) {
				ga = ac
				break
			}
			if ga == nil || ac.Cab.Since.After(ga.Cab.Since) {
				ga = ac
			}
		}
		if ga == nil {
			say("D", "[say again the callsign?|who's going around?]")
			return
		}
		ga.Cab.Told["GACOORD"] = now
		cs := speech.CallsignArg{Callsign: ga.ADSBCallsign}
		cab.Release.Told, cab.Release.By = true, me
		if cab.Release.Held && s.Rand.Float32() < 0.4 {
			cab.Release.CallAt = now.Add(s.Rand.DurationRange(70*time.Second, 150*time.Second))
			say("D", "[roger, {callsign} going around|roger], hold departures, "+s.cabDepInitials(cab), cs)
			return
		}
		cab.Release = CabRelease{}
		say("D", "[roger, {callsign} going around|roger], departures released, "+s.cabDepInitials(cab), cs)

	case "REL":
		// A release for one aircraft.
		if cab.Combined || local == "" {
			return
		}
		var dep *Aircraft
		for _, ac := range util.SortedMap(s.Aircraft) {
			if ac.Cab == nil || ac.FlightRules != av.FlightRulesIFR || ac.Cab.Phase < CabTaxi || ac.Cab.Phase > CabLinedUp {
				continue
			}
			if d := cabDigits(string(ac.ADSBCallsign)); d != "" && d == arg(f, 2) {
				dep = ac
				break
			} else if arg(f, 2) == "" && (dep == nil || ac.Cab.Phase > dep.Cab.Phase) {
				dep = ac
			}
		}
		switch {
		case !cab.Release.Held:
			say("D", "[departures are released|you have your releases], "+s.cabDepInitials(cab))
		case dep == nil:
			say("D", "[say again the callsign?|release on who?]")
		case s.cabGoAroundClose():
			say("D", "[stand by|hold departures], I'll call you, "+s.cabDepInitials(cab))
			if cab.Release.CallAt.IsZero() {
				cab.Release.CallAt, cab.Release.By = now.Add(s.Rand.DurationRange(45*time.Second, 90*time.Second)), me
			}
		default:
			cab.Release.Single[dep.ADSBCallsign] = true
			say("D", "{callsign} released, "+s.cabDepInitials(cab), speech.CallsignArg{Callsign: dep.ADSBCallsign})
		}

	case "ROGER":
		// The controller's readback.

	case "REQ":
		// Ground asks local.
		if both || ground == "" {
			return
		}
		if strip == "" {
			say("T", "[say again the runway?|cross which runway?]")
			return
		}
		n, _ := strconv.Atoi(arg(f, 4))
		x := &CabCrossing{Runway: strip, Twy: twy, N: max(n, 1, len(cabVia(twy))), At: now, By: ground}
		cab.Crossings = slices.DeleteFunc(cab.Crossings, func(o *CabCrossing) bool { return o.Runway == strip && (o.Waiting || o.Twy == twy) })
		cab.Crossings = append(cab.Crossings, x)
		if s.cabRunwayFree(sf, strip, 3, nil) {
			s.cabApprove(cab, sf, x, soon)
			return
		}
		x.Waiting = true
		say("T", "[standby|stand by]")

	case "DONE":
		if both {
			return
		}
		if cab.UserGround {
			cab.Crossings = slices.DeleteFunc(cab.Crossings, func(x *CabCrossing) bool {
				return x.Approved && (strip == "" || x.Runway == strip) && (x.Crossed >= x.N || x.Cleared > 0)
			})
			say("T", "[roger|thanks|roger, thanks], "+s.cabInitials(cab))
		}

	case "OK", "CROSS":
		// Local's answer to the sim's ground, or local starts it.
		if local == "" || both {
			return
		}
		var xs []*CabCrossing
		for _, x := range cab.Crossings {
			if (x.Asked || x.Standby) && (strip == "" || x.Runway == strip) {
				xs = append(xs, x)
			}
		}
		// Those at the taxiways it named, if ground asked about them.
		if named := util.FilterSlice(xs, func(x *CabCrossing) bool {
			return slices.ContainsFunc(cabVia(twy), x.at)
		}); len(named) > 0 {
			xs = named
		} else if len(xs) > 1 && strip == "" {
			// "Approved" is about the one asked last.
			slices.SortStableFunc(xs, func(a, b *CabCrossing) int { return b.At.Compare(a.At) })
			xs = xs[:1]
		}
		if len(xs) == 0 && strip != "" {
			// Whoever holds short of it there.
			ways := cabVia(twy)
			if len(ways) == 0 {
				ways = []string{""}
			}
			for _, w := range ways {
				if n, at := s.cabAtHold(cab, sf, strip, w); n > 0 {
					x := &CabCrossing{Runway: strip, Twy: at, N: n}
					cab.Crossings = append(cab.Crossings, x)
					xs = append(xs, x)
				}
			}
		}
		if len(xs) == 0 {
			say("G", "[we have nobody holding there|nobody to cross right now], "+s.cabInitials(cab))
			return
		}
		for _, x := range xs {
			x.Asked, x.Standby, x.Approved, x.At = false, false, true, now
		}
		say("G", "roger, "+s.cabInitials(cab))

	case "STANDBY":
		// It calls back.
		for _, x := range cab.Crossings {
			if x.Asked && (strip == "" || x.Runway == strip) {
				x.Asked, x.Standby, x.At = false, true, now
			}
		}

	case "NO":
		if x := cab.asked(strip); x != nil {
			x.Asked, x.Standby, x.At = false, true, now
			say("G", "roger, "+s.cabInitials(cab))
		}
	}
}

func cabDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// asked is the crossing the sim's ground waits for an answer about.
func (cab *KeyUpCab) asked(strip string) *CabCrossing {
	for _, x := range cab.Crossings {
		if x.Asked && (strip == "" || x.Runway == strip) {
			return x
		}
	}
	return nil
}

// calling is the crossing the sim's local has called ground about, and not
// said yet.
func (cab *KeyUpCab) calling() *CabCrossing {
	for _, x := range cab.Crossings {
		if x.Waiting && x.Calls > 0 {
			return x
		}
	}
	return nil
}

// cabApprove is the sim's local giving ground the crossing.
func (s *Sim) cabApprove(cab *KeyUpCab, sf *Surface, x *CabCrossing, delay time.Duration) {
	if x.Waiting {
		text, args := cabCrossText(cab, sf, x)
		s.cabLineSay(cab, x.By, "T", delay, text+" approved, "+s.cabInitials(cab), args...)
	} else {
		s.cabLineSay(cab, x.By, "T", delay, "approved, "+s.cabInitials(cab))
	}
	x.Waiting, x.Approved, x.At = false, true, s.State.SimTime
}

// cabAtHold is how many aircraft hold short of the strip at a taxiway (or
// at the first one with any, if twy is ""), on the way across it.
func (s *Sim) cabAtHold(cab *KeyUpCab, sf *Surface, strip, twy string) (int, string) {
	at := make(map[string]int)
	for _, ac := range s.Aircraft {
		c := ac.Cab
		if c == nil || c.Phase != CabTaxi && c.Phase != CabTaxiIn {
			continue
		}
		if h, last, ok := c.nextHold(sf); ok && !last && h.Runway == strip && !c.crossingCleared(strip) && h.D-c.S < 700 {
			at[h.Twy]++
		}
	}
	if twy != "" {
		return at[twy], twy
	}
	for _, t := range util.SortedMapKeys(at) {
		return at[t], t
	}
	return 0, ""
}

// cabGroundCrosses is the sim's ground with an aircraft at a runway to
// cross: it gives the clearance if it may, and asks local first if it has
// to.
func (s *Sim) cabGroundCrosses(cab *KeyUpCab, sf *Surface, ac *Aircraft, h PathHold) {
	c := ac.Cab
	now := s.State.SimTime
	if !s.cabCoordinates(cab, sf, h.Runway) {
		if s.cabRunwayFree(sf, h.Runway, 2.6, ac) {
			c.Cross = append(c.Cross, h.Runway)
		}
		return
	}
	for _, x := range cab.Crossings {
		if x.Runway != h.Runway || !x.at(h.Twy) {
			continue
		}
		switch {
		case x.Approved && x.Cleared < x.N && now.Sub(x.At) > 3*time.Second:
			c.Cross = append(c.Cross, h.Runway)
			x.Cleared++
			return
		case x.Approved && x.Cleared < x.N:
			return
		case !x.Approved && now.Sub(x.At) < util.Select(x.Standby, 4*time.Minute, 70*time.Second):
			return // asked, or told to stand by: local calls back
		case !x.Approved:
			n, _ := s.cabAtHold(cab, sf, h.Runway, h.Twy)
			x.N, x.At, x.Asked, x.Standby = max(n, 1), now, true, false
			s.cabAsk(cab, sf, x)
			return
		}
	}
	if h.D-c.S-c.Half > 250 {
		return
	}
	n, _ := s.cabAtHold(cab, sf, h.Runway, h.Twy)
	x := &CabCrossing{Runway: h.Runway, Twy: h.Twy, N: max(n, 1), At: now, Asked: true}
	cab.Crossings = append(cab.Crossings, x)
	s.cabAsk(cab, sf, x)
}

func (s *Sim) cabAsk(cab *KeyUpCab, sf *Surface, x *CabCrossing) {
	text := "Local, Ground, " + cabCount(x.N) + " to cross runway {rwy}"
	args := []any{cab.runwayName(sf, x.Runway)}
	if x.Twy != "" {
		text, args = text+" at {twy}", append(args, x.Twy)
	}
	s.cabLineSay(cab, cab.local(x.Runway), "G", s.Rand.DurationRange(0, 2*time.Second), text, args...)
}

// cabCrossed notes that an aircraft is across a runway.
func (s *Sim) cabCrossed(cab *KeyUpCab, strip, twy string) {
	for _, x := range cab.Crossings {
		if x.Runway == strip && x.Approved && x.Crossed < x.N && (x.at(twy) || cab.UserGround) {
			if x.Crossed++; x.Crossed >= x.N {
				x.Done = s.State.SimTime
			}
			return
		}
	}
}

// cabUserCrosses checks a crossing clearance of the controller's as ground.
func (s *Sim) cabUserCrosses(cab *KeyUpCab, sf *Surface, ac *Aircraft, strip string) {
	if !cab.UserGround || !s.cabCoordinates(cab, sf, strip) {
		return
	}
	for _, x := range cab.Crossings {
		if x.Runway == strip && x.Approved && x.Cleared < x.N {
			x.Cleared++
			return
		}
	}
	s.keyUpCoachHint(cab.posFor(ac), string(ac.ADSBCallsign)+": crossing runway "+cab.runwayName(sf, strip)+
		" was not coordinated with Local ("+cab.at().SOP.Crossing+")")
}

// cabGoAroundClose reports whether an IFR go-around is still near the field.
func (s *Sim) cabGoAroundClose() bool {
	for _, ac := range s.Aircraft {
		if c := ac.Cab; c != nil && c.Phase == CabGoAround && c.P.len() < 4*feetPerNM {
			return true
		}
	}
	return false
}

// cabLineUpdate runs once a second.
func (s *Sim) cabLineUpdate(cab *KeyUpCab, sf *Surface) {
	now := s.State.SimTime
	if r := &cab.Release; r.Held && !r.CallAt.IsZero() && now.After(r.CallAt) && !s.cabGoAroundClose() {
		by := r.By
		cab.Release = CabRelease{}
		s.cabLineSay(cab, util.Select(cab.user(by), by, cab.userPos()), "D", 0, "Local, "+util.Select(s.cabDepName() == "M03", "M 0 3", "departure")+
			", departures released, "+s.cabDepInitials(cab))
	} else if r.Held && !cab.UserTower && now.Sub(r.Since) > 2*time.Minute {
		cab.Release = CabRelease{} // the sim's local and departure sorted it out
	}
	for _, x := range cab.Crossings {
		if x.Waiting && now.Sub(x.At) > 12*time.Second && s.cabRunwayFree(sf, x.Runway, 3, nil) {
			// It calls ground, waits for the answer, and then gives it. When
			// nobody answers it calls once more, and then just says it.
			switch {
			case x.Calls < 2 && (x.Calls == 0 || now.Sub(x.CalledAt) > 15*time.Second):
				x.Calls++
				x.CalledAt = now
				s.cabLineSay(cab, x.By, "T", 0, "Ground, Local")
			case x.Calls >= 2 && now.Sub(x.CalledAt) > 12*time.Second:
				s.cabApprove(cab, sf, x, 0)
			}
		}
		if !x.Done.IsZero() && !x.Hinted && now.Sub(x.Done) > 8*time.Second {
			if cab.UserTower && !cab.UserGround {
				// The sim's ground reports it.
				x.Hinted = true
				s.cabLineSay(cab, cab.local(x.Runway), "G", 0, "[crossing complete|crossing complete, runway {rwy}]", cab.runwayName(sf, x.Runway))
			} else if now.Sub(x.Done) > 45*time.Second {
				x.Hinted = true
				s.keyUpCoachHint(util.Select(x.By != "", x.By, cab.userPos()), "Runway "+cab.runwayName(sf, x.Runway)+
					": tell Local when the crossing is complete ("+cab.at().SOP.Crossing+")")
			}
		}
	}
	cab.Crossings = slices.DeleteFunc(cab.Crossings, func(x *CabCrossing) bool {
		return x.Hinted || !x.Approved && !x.Asked && !x.Waiting && !x.Standby && now.Sub(x.At) > 2*time.Minute || now.Sub(x.At) > 5*time.Minute
	})
}

// cabLineSaid runs when the other end of the landline starts to say
// something: the pilots wait for as long as the controller needs to hear it
// and to answer.
func (s *Sim) cabLineSaid(pc PendingContact) {
	cab := s.KeyUpCab
	if cab == nil || pc.PrebuiltTransmission == nil {
		return
	}
	// What ends with initials is the end of the conversation.
	initials := util.Select(pc.KeyUpTopic == "D", cab.DepInitials, cab.Initials)
	over := initials != "" && slices.ContainsFunc(pc.PrebuiltTransmission.Strings, func(t speech.PhraseFormatString) bool {
		return strings.Contains(string(t), ", "+initials)
	})
	cab.LineUntil = s.State.SimTime.Add(util.Select(over, 3*time.Second, 9*time.Second))
}
