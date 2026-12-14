// sim/keyup_popup.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// Build B: pop-up IFR requests and KeyUp's changes to VFR flight following
// (project doc "KeyUp - bouw B gesprekken").
//
// Pop-up IFR:
//
//	P: "Nashville Approach, N4321P, 15 miles southeast of Nashville at
//	    3,500, with a pop-up IFR request."
//	C: "N4321P, Nashville Approach, squawk 4512."     (the pilot squawks;
//	    the controller starts the track with Ctrl+Shift+click)
//	C: "N4321P, radar contact 15 miles southeast of Nashville, go ahead with
//	    the request."
//	P: "We'd like to pick up IFR to Huntsville, 5,000, Cessna 172 slant G."
//	C: (below the MVA) "Are you able to maintain your own terrain and
//	    obstruction clearance until reaching 3,000?" — "affirmative" (3 in
//	    4) or "negative": "maintain VFR at or above 2,500, advise upon
//	    reaching 3,000" ... "level 3,000".
//	C: "Cleared to the Huntsville airport via fly heading 270 / direct XYZ /
//	    radar vectors XYZ, climb and maintain 5,000."   (readback)
//
// From then on the aircraft is IFR, an arrival if its destination is one of
// the facility's airports. The controller builds its flight plan in the
// flight plan window; the coach checks it against the request.
//
// Flight following: the first call gives the position ("10 miles west of
// Nashville at 4,500, VFR request"); after "go ahead" the pilot gives
// destination, altitude and type. Now and then a pilot cancels flight
// following himself later.

import (
	"slices"
	"strings"
	"sync"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

// KeyUpPopup is the state of a VFR aircraft that asked for a pop-up IFR
// clearance.
type KeyUpPopup struct {
	// Planned is set on an aircraft that will ask for a pop-up IFR
	// clearance at CallAt (keyUpPopupSpawn).
	Planned bool
	CallAt  Time

	Requested   bool
	WaitGoAhead bool
	// ReqAltitude is the altitude the pilot asks for.
	ReqAltitude int
	// TerrainAsked is set once the controller asked whether the pilot can
	// keep his own terrain and obstruction clearance; Able is the answer.
	TerrainAsked, Able bool
	// AdviseAt is the altitude to report reaching; Reported is set once
	// the pilot did.
	AdviseAt int
	Reported bool
	Cleared  bool
	// Hinted records the coach hints given, so that each is given once.
	MVAHinted, FPHinted bool

	// Layer is set on a pop-up that only wants IFR to get through the
	// clouds and cancels on top: LayerCancelAt is when it calls,
	// LayerCalled once it did, LayerCalledAt when, and LayerAcked once the
	// controller said "IFR cancellation received".
	Layer         bool
	LayerCancelAt Time
	LayerCalled   bool
	LayerCalledAt Time
	LayerAcked    bool

	// FFCancelAt is when a VFR aircraft on flight following cancels it
	// itself, if it will; FFCancelDecided once that was decided.
	FFCancelAt      Time
	FFCancelDecided bool
}

// keyUpPopupToMain is how often a pop-up asks for the facility's main
// airport: seldom, as Sam asked (they are a lot of work there).
const keyUpPopupToMain = 0.10

// keyUpPopupOutsideShare is how often a pop-up goes to a field outside the
// TRACON.
const keyUpPopupOutsideShare = 0.10

// keyUpPopupLayerShare is how many pop-ups want IFR only to get through
// the clouds, and cancel on top.
const keyUpPopupLayerShare = 0.25

// Pop-ups are aircraft of their own (Sam, 10-12): most come into the
// TRACON from outside, in the air, as if they just left a field there;
// some are VFR departures from a satellite. Each calls a few minutes
// later, once it is in the flight following airspace.

// keyUpPopupSpawn makes a pop-up at the launch configuration's rate.
func (s *Sim) keyUpPopupSpawn() {
	rate := float32(s.State.LaunchConfig.KeyUpPopupRate)
	now := s.State.SimTime
	if s.prespawn || rate <= 0 {
		return
	}
	if s.KeyUpNextPopup.IsZero() {
		s.KeyUpNextPopup = now.Add(s.keyUpFirstRequestWait(rate))
		return
	}
	if now.Before(s.KeyUpNextPopup) {
		return
	}
	var ac *Aircraft
	if s.Rand.Float32() < 0.35 {
		ac = s.keyUpRecentSatelliteDeparture()
	}
	if ac == nil {
		ac = s.keyUpSpawnPopupAircraft()
	}
	if ac == nil {
		s.KeyUpNextPopup = now.Add(15 * time.Second) // try again soon
		return
	}
	p := &ac.KeyUp.Popup
	p.Planned = true
	p.CallAt = now.Add(s.Rand.DurationRange(2*time.Minute, 5*time.Minute))
	s.KeyUpNextPopup = now.Add(randomWait(rate, false, s.Rand))
}

// keyUpPopupMinDistance is how far from its destination a pop-up must
// still be to ask for IFR: farther than flight following, as an IFR
// clearance to an airport a few minutes away makes little sense (Sam,
// 14-12: N383MB asked for IFR to BNA close in).
const keyUpPopupMinDistance = 25

// keyUpPopupLowShare is the share of pop-ups that fly below the MVA.
const keyUpPopupLowShare = 0.33

// keyUpRecentSatelliteDeparture finds a VFR aircraft that just took off
// from one of the facility's airports to be a pop-up.
func (s *Sim) keyUpRecentSatelliteDeparture() *Aircraft {
	var cands []*Aircraft
	for ac := range util.SortedMapValues(s.Aircraft) {
		if ac.FlightRules != av.FlightRulesVFR || ac.IsAssociated() || ac.RequestedFlightFollowing ||
			ac.Mode != av.TransponderModeAltitude ||
			ac.KeyUp.Popup.Planned || ac.KeyUp.Popup.Requested || !ac.IsAirborne() ||
			ac.WillDoAirwork() || ac.TouchAndGosRemaining > 0 || ac.ArrivalAirport == ac.DepartureAirport {
			continue
		}
		if _, ok := s.State.Airports[ac.DepartureAirport]; !ok {
			continue
		}
		if ac.Altitude() > ac.DepartureAirportElevation()+2000 { // not just off
			continue
		}
		if math.NMDistance2LL(ac.Position(), ac.ArrivalAirportLocation()) < 30 {
			continue
		}
		if s.isMainAirport(ac.ArrivalAirport) && s.Rand.Float32() > keyUpPopupToMain {
			continue
		}
		if _, ok := s.State.Airports[ac.ArrivalAirport]; !ok && s.Rand.Float32() > keyUpPopupOutsideShare {
			continue
		}
		cands = append(cands, ac)
	}
	if len(cands) == 0 {
		return nil
	}
	return cands[s.Rand.Intn(len(cands))]
}

// keyUpPopupOutside are fields outside the TRACON a pop-up may go to, or
// come from; keyUpPopupDepartures only where they come from.
var (
	keyUpPopupOutside    = []av.ICAOAirportCode{"KMEM", "KHSV", "KCHA", "KBWG", "KCKV", "KEVV", "KTYS", "KSDF", "KMSL"}
	keyUpPopupDepartures = []av.ICAOAirportCode{"KCKV", "KBWG", "KTHA", "KMRC", "KCSV", "KHSV", "KDYR", "KMKL", "KSRB"}
)

// keyUpPopupDestination picks where a pop-up goes: mostly a satellite,
// sometimes the main airport, seldom a field outside the TRACON (Sam,
// 10-12).
func (s *Sim) keyUpPopupDestination() av.ICAOAirportCode {
	r := s.Rand.Float32()
	if r < keyUpPopupOutsideShare {
		return keyUpPopupOutside[s.Rand.Intn(len(keyUpPopupOutside))]
	}
	var main av.ICAOAirportCode
	var sats []av.ICAOAirportCode
	for _, ap := range util.SortedMapKeys(s.State.Airports) {
		if s.isMainAirport(ap) {
			main = ap
		} else {
			sats = append(sats, ap)
		}
	}
	if main != "" && (r < keyUpPopupOutsideShare+keyUpPopupToMain || len(sats) == 0) {
		return main
	}
	if len(sats) == 0 {
		return keyUpPopupOutside[s.Rand.Intn(len(keyUpPopupOutside))]
	}
	return sats[s.Rand.Intn(len(sats))]
}

// keyUpSpawnPopupAircraft makes a VFR aircraft just outside the TRACON
// (42 nm from the main airport), flying in toward its destination.
func (s *Sim) keyUpSpawnPopupAircraft() *Aircraft {
	var center math.Point2LL
	found := false
	for ap := range s.State.Airports {
		if s.isMainAirport(ap) {
			if a, ok := db.DB.Airports[ap]; ok {
				center, found = a.Location, true
			}
		}
	}
	if !found {
		return nil
	}
	dest := s.keyUpPopupDestination()
	destAP, ok := db.DB.Airports[dest]
	if !ok {
		return nil
	}

	// Where it comes in: opposite its destination when that is outside,
	// so that it crosses the TRACON; anywhere far enough from it when it
	// is inside.
	var entry math.Point2LL
	for range 10 {
		brg := float32(s.Rand.Intn(360))
		if math.NMDistance2LL(center, destAP.Location) > 45 {
			brg = float32(math.Heading2LL(center, destAP.Location)) + 180 + float32(s.Rand.IntRange(-70, 70))
		}
		for brg >= 360 {
			brg -= 360
		}
		entry = math.Offset2LL(center, math.TrueHeading(brg), 42)
		if math.NMDistance2LL(entry, destAP.Location) > 30 {
			break
		}
	}

	// It comes from the field outside nearest to where it comes in.
	dep := keyUpPopupDepartures[0]
	for _, ap := range keyUpPopupDepartures {
		a, ok := db.DB.Airports[ap]
		if !ok {
			continue
		}
		if d, ok := db.DB.Airports[dep]; !ok || math.NMDistance2LL(a.Location, entry) < math.NMDistance2LL(d.Location, entry) {
			dep = ap
		}
	}

	fleet := "keyupPiston"
	if r := s.Rand.Float32(); r > 0.9 {
		fleet = "keyupJet"
	} else if r > 0.6 {
		fleet = "keyupTurboprop"
	}
	ac := s.sampleAircraft(av.AirlineSpecifier{ICAO: "N", Fleet: fleet}, dep, dest, s.currentCallsigns(), s.lg)
	if ac == nil {
		return nil
	}
	perf, ok := db.DB.AircraftPerformance[ac.AircraftType]
	if !ok {
		return nil
	}
	ac.FlightRules = av.FlightRulesVFR
	ac.Squawk = 0o1200

	// A VFR cruising altitude for its direction: odd thousands plus 500
	// eastbound, even westbound.
	course := math.TrueToMagnetic(math.Heading2LL(entry, destAP.Location), s.State.MagneticVariation)
	alts := []int{4500, 6500}
	if course < 180 {
		alts = []int{3500, 5500}
	}
	alt := alts[s.Rand.Intn(len(alts))]
	if float32(alt) > perf.Ceiling {
		alt = alts[0]
	}
	// KeyUp: one in three flies under the MVA, low below the clouds, and
	// asks there: the controller asks about terrain and obstruction
	// clearance first (7110.65 4-2-8; Sam, 12-12).
	if s.Rand.Float32() < keyUpPopupLowShare {
		mid := math.Point2LL{(entry[0] + destAP.Location[0]) / 2, (entry[1] + destAP.Location[1]) / 2}
		if mva := min(s.keyUpMVA(entry), s.keyUpMVA(mid)); mva >= 2500 {
			alt = max((mva-500)/500*500, 2000)
		}
	}
	speed := min(perf.Speed.CruiseTAS*0.9, 230)
	if speed <= 0 {
		speed = 110
	}
	of := &av.Overflight{
		Waypoints: av.WaypointArray{
			{Fix: "_keyup_popup_entry", Location: entry},
			{Fix: string(dest), Location: destAP.Location},
		},
		InitialAltitudes: []int{alt},
		CruiseAltitudes:  []int{alt},
		InitialSpeed:     av.MakeIAS(speed),
	}
	if err := ac.InitializeOverflight(of, s.PilotDelays, s.State.NmPerLongitude, s.State.MagneticVariation,
		s.wxModel, s.State.SimTime, s.Rand, s.lg); err != nil {
		s.lg.Warnf("KeyUp pop-up: %v", err)
		return nil
	}
	callsign := ac.ADSBCallsign
	s.addAircraft(*ac)
	return s.Aircraft[callsign]
}

// keyUpPopupCall has a planned pop-up call once its time has come and it
// is in a user's flight following airspace.
func (s *Sim) keyUpPopupCall(ac *Aircraft) {
	p := &ac.KeyUp.Popup
	if p.Planned && ac.RequestedFlightFollowing {
		// It asked for flight following first: one story per aircraft.
		p.Planned = false
	}
	if !p.Planned || p.Requested || s.State.SimTime.Before(p.CallAt) || !ac.IsAirborne() || ac.IsAssociated() {
		return
	}
	if s.State.SimTime.Sub(p.CallAt) > 20*time.Minute ||
		math.NMDistance2LL(ac.Position(), ac.ArrivalAirportLocation()) < keyUpPopupMinDistance {
		// It never came into the airspace, or it is too close to where
		// it's going to ask for anything now (Sam, 10-12).
		p.Planned = false
		return
	}
	for tcpStr, cc := range util.SortedMap(s.State.FacilityAdaptation.Positions) {
		tcp := s.State.ResolveController(TCP(tcpStr))
		if s.isVirtualController(tcp) {
			continue
		}
		for _, vol := range cc.FlightFollowingAirspace {
			if vol.Inside(ac.Position(), int(ac.Altitude())) {
				if s.keyUpRequestMayCall() {
					s.keyUpRequestPopup(ac, tcp)
				}
				return
			}
		}
	}
}

// isMainAirport reports whether ap is the facility's own airport (BNA).
func (s *Sim) isMainAirport(ap av.ICAOAirportCode) bool {
	return faaID(ap) == s.State.Facility
}

// keyUpRequestPopup has the aircraft call with its pop-up IFR request.
func (s *Sim) keyUpRequestPopup(ac *Aircraft, tcp TCP) {
	p := &ac.KeyUp.Popup
	p.Requested, p.WaitGoAhead = true, true
	p.ReqAltitude = s.keyUpPopupAltitude(ac)
	// One in four only wants to get through the layer (build B).
	p.Layer = s.Rand.Float32() < keyUpPopupLayerShare
	s.setControllerFrequency(ac, ControlPosition(tcp))
	s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionPopupRequest)
}

// keyUpPopupAltitude is the IFR altitude the pilot asks for: by the
// direction of flight (odd thousands eastbound), above the MVA and the
// altitude it is at, higher for a longer flight.
func (s *Sim) keyUpPopupAltitude(ac *Aircraft) int {
	dist := math.NMDistance2LL(ac.Position(), ac.ArrivalAirportLocation())
	lo, hi := 3000, 5000
	switch {
	case dist > 150:
		lo, hi = 6000, 9000
	case dist > 60:
		lo, hi = 4000, 7000
	}
	lo = max(lo, s.keyUpMVA(ac.Position())+1000, int(ac.Altitude()+999)/1000*1000)
	course := math.TrueToMagnetic(math.Heading2LL(ac.Position(), ac.ArrivalAirportLocation()), ac.Nav.FlightState.MagneticVariation)
	east := course < 180
	var alts []int
	for alt := lo / 1000 * 1000; alt <= max(hi, lo+2000); alt += 1000 {
		if ((alt/1000)%2 == 1) == east && alt >= lo {
			alts = append(alts, alt)
		}
	}
	if len(alts) == 0 {
		return lo
	}
	return alts[s.Rand.Intn(len(alts))]
}

var (
	keyUpMVAGrids   = map[string]*db.MVAGrid{}
	keyUpMVAGridsMu sync.Mutex
)

// keyUpMVA is the minimum vectoring altitude at p (0 where there is none),
// from the same MVA map the scope uses.
func (s *Sim) keyUpMVA(p math.Point2LL) int {
	if db.DB == nil {
		return 0
	}
	keyUpMVAGridsMu.Lock()
	defer keyUpMVAGridsMu.Unlock()
	g, ok := keyUpMVAGrids[s.State.Facility]
	if !ok {
		g = db.MakeMVAGrid(db.DB.MVAs[s.State.Facility])
		keyUpMVAGrids[s.State.Facility] = g
	}
	return g.GetMVA(p)
}

// keyUpPositionReport is how a VFR pilot says where he is on his first
// call: "15 miles southeast of Nashville at 3,500".
func (s *Sim) keyUpPositionReport(ac *Aircraft) *speech.RadioTransmission {
	// Only the facility's own airports, however far away (Sam, 10-12):
	// "25 miles north of Nashville", never a private strip or a VOR.
	var ref av.ICAOAirportCode
	var refLoc math.Point2LL
	best := float32(0)
	for icao, ap := range util.SortedMap(s.State.Airports) {
		if d := math.NMDistance2LL(ac.Position(), ap.Location); ref == "" || d < best {
			ref, refLoc, best = icao, ap.Location, d
		}
	}
	var rt *speech.RadioTransmission
	if ref == "" {
		vr := s.vfrPositionReference(ac)
		rt = speech.MakeContactTransmission(relativePosition(ac.Position(), vr.Location) + " " + vr.Description)
	} else {
		rt = speech.MakeContactTransmission(relativePosition(ac.Position(), refLoc)+" {airport}", ref)
	}
	rt.Add("at {alt}", int(ac.Altitude()+50)/100*100)
	return rt
}

// keyUpEquipmentSuffix is what a pilot gives as his equipment suffix: G
// for most GA (GPS), L for jets.
func keyUpEquipmentSuffix(ac *Aircraft) string {
	if ac.AircraftPerformance().Engine.AircraftType == "J" {
		return "slant lima"
	}
	return "slant golf"
}

// keyUpPopupDetails is the pilot's request after "go ahead".
func (s *Sim) keyUpPopupDetails(ac *Aircraft) *speech.RadioTransmission {
	rt := speech.MakeContactTransmission("[we'd like to pick up IFR to {airport}|looking for an IFR clearance to {airport}|"+
		"request IFR to {airport}|we'd like an IFR clearance to {airport}]", ac.ArrivalAirport)
	rt.Add("[at {alt}|{alt}|requesting {alt}]", ac.KeyUp.Popup.ReqAltitude)
	rt.Add("[{actype}|we're {anactype}]", ac.AircraftType)
	rt.Add(keyUpEquipmentSuffix(ac))
	if ac.KeyUp.Popup.Layer {
		rt.Add("[just to get through this layer, we'll cancel on top|just to climb through the clouds, " +
			"we'll cancel once we're on top|only through the layer, we'll cancel IFR on top]")
	}
	rt.Type = speech.RadioTransmissionContact
	return rt
}

// keyUpFlightFollowingDetails is the VFR pilot's request after "go ahead
// with your VFR request": where to, at what altitude, and the type.
func (s *Sim) keyUpFlightFollowingDetails(ac *Aircraft) *speech.RadioTransmission {
	alt := int(ac.Altitude()+50) / 100 * 100
	if target, _, _ := ac.Nav.TargetAltitude(); int(target) > alt+200 {
		alt = int(target+50) / 100 * 100
	}
	rt := speech.MakeContactTransmission("[VFR to {airport} at {alt}|we're VFR to {airport}, {alt}|"+
		"heading to {airport} at {alt}]", ac.ArrivalAirport, alt)
	rt.Add("[request flight following|looking for flight following|request advisories]")
	rt.Add("[{actype}|we're {anactype}]", ac.AircraftType)
	rt.Type = speech.RadioTransmissionContact
	return rt
}

// keyUpPopupCommand handles what the controller says to a pop-up IFR
// aircraft (and "maintain VFR at or above" / "advise reaching" to any
// VFR aircraft). handled is false for anything else.
func (s *Sim) keyUpPopupCommand(ac *Aircraft, command string) (intent speech.CommandIntent, handled bool, err error) {
	p := &ac.KeyUp.Popup
	say := func(text string, args ...any) speech.CommandIntent { return keyUpSayIntent{Text: text, Args: args} }

	switch {
	case command == "GA" && p.Requested && p.WaitGoAhead:
		p.WaitGoAhead = false
		s.enqueuePilotTransmission(ac.ADSBCallsign, TCP(ac.ControllerFrequency), PendingTransmissionPopupDetails)
		return nil, true, nil

	case strings.HasPrefix(command, "TOC") && p.Requested:
		// "Are you able to maintain your own terrain and obstruction
		// clearance until reaching 3,000?" — three in four can. Asked after
		// the clearance (Sam, 14-12), it can: it took the clearance.
		p.TerrainAsked = true
		p.Able = p.Cleared || s.Rand.Float32() < 0.75
		if p.Able {
			return say("[affirmative|yes, we can do that|able|affirmative, we can maintain our own terrain clearance]"), true, nil
		}
		return say("[negative|unable|negative, unable]"), true, nil

	case strings.HasPrefix(command, "VFR/A") && strings.HasSuffix(command, "+"):
		// "Maintain VFR at or above 2,500."
		alt := keyUpCommandNumber(strings.TrimSuffix(strings.TrimPrefix(command, "VFR/A"), "+")) * 100
		if alt <= 0 || ac.FlightRules != av.FlightRulesVFR {
			return nil, false, nil
		}
		if ac.Altitude() < float32(alt) {
			ac.Nav.MaintainVFR(float32(alt), false, s.State.SimTime.NavTime(), 0)
		}
		return say("maintain VFR at or above {alt}", alt), true, nil

	case strings.HasPrefix(command, "ADVR"):
		// "Advise upon reaching 3,000."
		alt := keyUpCommandNumber(strings.TrimPrefix(command, "ADVR")) * 100
		if alt <= 0 || ac.FlightRules != av.FlightRulesVFR {
			return nil, false, nil
		}
		p.AdviseAt, p.Reported = alt, false
		if ac.Altitude() < float32(alt)-50 {
			ac.Nav.MaintainVFR(float32(alt), false, s.State.SimTime.NavTime(), 0)
		}
		return say("[wilco|will advise reaching {alt}|we'll advise reaching {alt}]", alt), true, nil

	case strings.HasPrefix(command, "CLRT") && p.Requested && ac.IsAirborne():
		// The clearance: the aircraft is IFR from here on.
		limit := av.ICAOAirportCode(strings.TrimPrefix(command, "CLRT"))
		if limit == "" {
			limit = ac.ArrivalAirport
		}
		if limit != ac.ArrivalAirport {
			// Not where it asked to go: most likely a name the speech
			// recognition got wrong, so the pilot asks (Sam, 10-12).
			return say("[confirm cleared to the {airport} airport? we asked for {airport}|"+
				"say again the clearance limit, did you say {airport}? we'd like {airport}]", limit, ac.ArrivalAirport), true, nil
		}
		p.Cleared, p.WaitGoAhead = true, false
		ac.FlightRules = av.FlightRulesIFR
		if _, ok := s.State.Airports[ac.ArrivalAirport]; ok {
			ac.TypeOfFlight = av.FlightTypeArrival
		}
		s.keyUpPopupFlightPlanCheck(ac)
		return say("[cleared to {airport}|cleared to the {airport} airport]", limit), true, nil

	case command == "CXLR" && p.LayerCalled && !p.LayerAcked:
		// "IFR cancellation received": VFR again, still on flight
		// following unless the controller ends it.
		keyUpLayerCancel(ac)
		return say("[roger|roger, thanks]"), true, nil

	case strings.HasPrefix(command, "RVF?") && p.Requested && ac.IsAirborne():
		return say("[say again the routing|say again the route after radar vectors|I missed the fix after radar vectors, say again]"), true, nil

	case strings.HasPrefix(command, "RVF") && p.Requested && ac.IsAirborne():
		fix, _ := strings.CutSuffix(strings.TrimPrefix(command, "RVF"), "/ASF")
		return say("radar vectors {fix}", fix), true, nil
	}
	return nil, false, nil
}

// keyUpPopupFlightPlanCheck checks the flight plan the controller built
// against what the pilot asked for, once.
func (s *Sim) keyUpPopupFlightPlanCheck(ac *Aircraft) {
	p := &ac.KeyUp.Popup
	if p.FPHinted {
		return
	}
	tcp := TCP(ac.ControllerFrequency)
	fp := ac.FlightPlan
	if fp == nil {
		p.FPHinted = true
		s.keyUpCoachHint(tcp, string(ac.ADSBCallsign)+": no flight plan on the track yet (start the track and fill in the flight plan)")
		return
	}
	var wrong []string
	if fp.AircraftType != "" && !strings.HasPrefix(fp.AircraftType, ac.AircraftType) {
		wrong = append(wrong, "type "+ac.AircraftType)
	}
	if fp.ArrivalAirport != "" && fp.ArrivalAirport != ac.ArrivalAirport {
		wrong = append(wrong, "destination "+faaID(ac.ArrivalAirport))
	}
	if fp.RequestedAltitude != 0 && fp.RequestedAltitude != p.ReqAltitude {
		wrong = append(wrong, "altitude "+keyUpAltitudeText(p.ReqAltitude))
	}
	if fp.Rules == av.FlightRulesVFR {
		wrong = append(wrong, "IFR")
	}
	if len(wrong) > 0 {
		p.FPHinted = true
		s.keyUpCoachHint(tcp, string(ac.ADSBCallsign)+": the flight plan doesn't match the request ("+strings.Join(wrong, ", ")+")")
	}
}

func keyUpAltitudeText(alt int) string {
	return av.FormatAltitude(float32(alt))
}

// keyUpPopupCoach checks the transmissions to a pop-up: a climb below the
// MVA before the pilot said he can keep his own terrain clearance or
// reported reaching the MVA.
func (s *Sim) keyUpPopupCoach(ac *Aircraft, tcp TCP, executed []string, altBefore float32) {
	p := &ac.KeyUp.Popup
	if !p.Requested || p.MVAHinted {
		return
	}
	climb := false
	for _, cmd := range executed {
		if isAltitudeAssignment(cmd) {
			climb = true
		}
	}
	if !climb {
		return
	}
	mva := s.keyUpMVA(ac.Position())
	if mva == 0 || int(altBefore) >= mva-50 || (p.TerrainAsked && p.Able) || p.Reported {
		return
	}
	p.MVAHinted = true
	s.keyUpCoachHint(tcp, string(ac.ADSBCallsign)+": below the MVA ("+keyUpAltitudeText(mva)+
		"): ask \"are you able to maintain your own terrain and obstruction clearance until reaching "+
		keyUpAltitudeText(mva)+"?\" before the climb")
}

// keyUpFlightFollowingCoach checks how flight following ends: sending a
// VFR aircraft with a track to the advisory frequency, or ending its
// service, takes "radar service terminated" (and "squawk VFR").
func (s *Sim) keyUpFlightFollowingCoach(ac *Aircraft, before keyUpCoachState, executed []string) {
	if !before.associated || ac.FlightRules != av.FlightRulesVFR {
		return
	}
	has := func(c string) bool {
		for _, e := range executed {
			if e == c {
				return true
			}
		}
		return false
	}
	if (has("FC") || has("ADV")) && !has("RST") && !has("SQ1200") {
		s.keyUpCoachHint(before.tcp, string(ac.ADSBCallsign)+": when flight following ends, say \"radar service terminated\" (and \"squawk VFR\") with the frequency change")
	}
}

// keyUpPopupUpdate runs once a second for each aircraft: the report of
// reaching an altitude, and a pilot cancelling flight following.
func (s *Sim) keyUpPopupUpdate(ac *Aircraft) {
	p := &ac.KeyUp.Popup
	s.keyUpPopupCall(ac)
	s.keyUpPopupLayer(ac)
	if p.AdviseAt > 0 && !p.Reported && ac.Altitude() >= float32(p.AdviseAt)-50 {
		p.Reported = true
		s.enqueuePilotTransmission(ac.ADSBCallsign, TCP(ac.ControllerFrequency), PendingTransmissionPopupReached)
	}

	// Flight following: one in six cancels it himself, a while after
	// radar contact.
	if !ac.RequestedFlightFollowing || ac.FlightRules != av.FlightRulesVFR {
		return
	}
	if !p.FFCancelDecided && ac.IsAssociated() {
		p.FFCancelDecided = true
		if s.Rand.Float32() < 1.0/6 {
			p.FFCancelAt = s.State.SimTime.Add(s.Rand.DurationRange(6*time.Minute, 15*time.Minute))
		}
	}
	if !p.FFCancelAt.IsZero() && s.State.SimTime.After(p.FFCancelAt) {
		p.FFCancelAt = Time{}
		if ac.IsAssociated() && ac.FlightPlan != nil && TCP(ac.ControllerFrequency) == TCP(ac.FlightPlan.TrackingController) {
			s.enqueuePilotTransmission(ac.ADSBCallsign, TCP(ac.ControllerFrequency), PendingTransmissionFFCancel)
		}
	}
}

// keyUpPopupLayer has a pop-up that only wanted to get through the clouds
// cancel IFR a few minutes after it is level on top, and the coach say so
// if the controller doesn't answer.
func (s *Sim) keyUpPopupLayer(ac *Aircraft) {
	p := &ac.KeyUp.Popup
	if !p.Layer || !p.Cleared || p.LayerAcked || !ac.IsAirborne() {
		return
	}
	now := s.State.SimTime
	if !p.LayerCalled {
		if p.LayerCancelAt.IsZero() {
			if alt, ok := ac.Nav.AssignedAltitude(); ok && ac.Altitude() > alt-100 && ac.Altitude() < alt+100 {
				p.LayerCancelAt = now.Add(s.Rand.DurationRange(2*time.Minute, 5*time.Minute))
			}
			return
		}
		if now.After(p.LayerCancelAt) {
			if tcp, ok := s.keyUpWithHuman(ac); ok && ac.IsAssociated() {
				p.LayerCalled, p.LayerCalledAt = true, now
				s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionPopupCancel)
			}
		}
		return
	}
	if now.Sub(p.LayerCalledAt) > 90*time.Second {
		if tcp, ok := s.keyUpWithHuman(ac); ok {
			s.keyUpHint(ac, tcp, hintPopupCancel, string(ac.ADSBCallsign)+
				" cancelled IFR on top: answer \"IFR cancellation received\", then terminate or keep flight following")
		}
	}
}

// keyUpPopupTransmission renders KeyUp's pop-up and flight following
// pilot transmissions.
func (s *Sim) keyUpPopupTransmission(ac *Aircraft, t PendingTransmissionType) *speech.RadioTransmission {
	switch t {
	case PendingTransmissionPopupRequest:
		rt := s.keyUpPositionReport(ac)
		rt.Add("[with a pop-up IFR request|pop-up IFR request|request pop-up IFR|with an IFR request]")
		rt.Type = speech.RadioTransmissionContact
		return rt
	case PendingTransmissionPopupDetails:
		return s.keyUpPopupDetails(ac)
	case PendingTransmissionPopupReached:
		return speech.MakeContactTransmission("[level {alt}|reaching {alt}|at {alt} now]", ac.KeyUp.Popup.AdviseAt)
	case PendingTransmissionPopupCancel:
		return speech.MakeContactTransmission("[we're on top now, we'd like to cancel IFR|VFR on top, cancel IFR please|" +
			"we're in the clear now, cancel our IFR]")
	case PendingTransmissionFFCancel:
		return speech.MakeContactTransmission("[we'll cancel flight following, thanks|we can cancel advisories, thanks|" +
			"we're going to cancel flight following]")
	}
	return nil
}

// keyUpVFRToAirport reports whether ac is a VFR aircraft on its way to an
// airport: on flight following it is told where its destination is and
// reports it in sight ("field in sight"), though vice counts it as a
// departure, not an arrival (KeyUp; sim/sighting.go).
func (ac *Aircraft) keyUpVFRToAirport() bool {
	return ac.FlightRules == av.FlightRulesVFR && ac.ArrivalAirport != "" && ac.IsAirborne()
}

// keyUpLayerCancelTaken: a pop-up that cancelled IFR on top and is
// answered with "squawk VFR", "radar service terminated", a frequency
// change or "roger" before "IFR cancellation received" was understood has
// its cancellation taken all the same, with a coach hint, so that the
// rest of the transmission is for a VFR aircraft (Sam, 12-12: N4FU said
// "unable, we haven't been given an approach").
func (s *Sim) keyUpLayerCancelTaken(tcw TCW, callsign av.ADSBCallsign, commands []string) []string {
	ac, ok := s.Aircraft[callsign]
	if !ok {
		return commands
	}
	p := &ac.KeyUp.Popup
	if !p.LayerCalled || p.LayerAcked || ac.FlightRules != av.FlightRulesIFR || slices.Contains(commands, "CXLR") {
		return commands
	}
	if !slices.ContainsFunc(commands, func(c string) bool {
		return c == "SQ1200" || c == "RST" || c == "ADV" || c == "FC" || c == "ROGER"
	}) {
		return commands
	}
	if tcp, ok := s.keyUpWithHuman(ac); ok {
		s.keyUpCoachHint(tcp, string(ac.ADSBCallsign)+": answer the cancellation with \"IFR cancellation received\" "+
			"first (7110.65 4-2-10); it was taken as cancelled")
	}
	keyUpLayerCancel(ac)
	return slices.DeleteFunc(commands, func(c string) bool { return c == "ROGER" })
}

// keyUpLayerCancel makes a pop-up that cancelled IFR on top VFR again,
// still on flight following unless the controller ends it.
func keyUpLayerCancel(ac *Aircraft) {
	ac.KeyUp.Popup.LayerAcked = true
	ac.FlightRules = av.FlightRulesVFR
	if ac.FlightPlan != nil {
		ac.FlightPlan.Rules = av.FlightRulesVFR
	}
	// No IFR arrival any more: it flies to its field VFR, and KeyUp
	// brings it down there once it is off the frequency.
	ac.TypeOfFlight = av.FlightTypeOverflight
	ac.RequestedFlightFollowing = true
}

// keyUpVFRTermination: to a VFR aircraft on flight following, "squawk
// VFR" (with "frequency change approved" or without) ends the service even
// when "radar service terminated" was not understood; it is run as "radar service
// terminated", which sets the code and lets the pilot go.
func (s *Sim) keyUpVFRTermination(callsign av.ADSBCallsign, commands []string) []string {
	ac, ok := s.Aircraft[callsign]
	if !ok || ac.FlightRules != av.FlightRulesVFR || !ac.IsAssociated() || !ac.IsAirborne() {
		return commands
	}
	has := func(c string) bool {
		for _, cmd := range commands {
			if cmd == c {
				return true
			}
		}
		return false
	}
	// "Squawk VFR" alone ends the service too (Sam, 12-12: "radar service
	// terminated" is often misheard, and the rest of the transmission with
	// it).
	terminating := has("SQ1200")
	if !terminating && !has("RST") {
		return commands
	}
	// A heading next to the end of radar service is speech recognition
	// that went wrong (Sam, 12-12: "radar service terminated" came out as
	// "rate zero stream", and the aircraft turned right heading 010).
	isHeading := func(c string) bool {
		return len(c) == 4 && strings.ContainsRune("LRH", rune(c[0])) && strings.Trim(c[1:], "0123456789") == ""
	}
	var out []string
	for _, cmd := range commands {
		switch {
		case isHeading(cmd):
		case cmd == "SQ1200" && terminating && !has("RST"):
			out = append(out, "RST")
		case (cmd == "ADV" || cmd == "FC") && terminating && !has("RST"):
		default:
			out = append(out, cmd)
		}
	}
	return out
}
