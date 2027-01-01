// sim/radio.go
// Copyright(c) vice contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

import (
	"cmp"
	"log/slog"
	"slices"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

// reportTransmissionFailure surfaces a transmission that couldn't be
// formatted. The pilot says nothing at all in that case, which to the
// controller is indistinguishable from an aircraft ignoring them, so the
// phrase that failed goes to the messages pane along with the callsign.
func (s *Sim) reportTransmissionFailure(callsign av.ADSBCallsign, tcp ControlPosition, err error) {
	s.lg.Errorf("%s: %v", callsign, err)
	s.eventStream.Post(Event{
		Type:         ErrorMessageEvent,
		ADSBCallsign: callsign,
		ToController: tcp,
		WrittenText:  string(callsign) + ": unable to format radio transmission " + err.Error(),
	})
}

// postReadbackTransmission posts a pilot's response to a command from the
// controller at tcw, which goes to that controller regardless of any
// consolidation changes.
func (s *Sim) postReadbackTransmission(from av.ADSBCallsign, tr *speech.RadioTransmission, tcw TCW) string {
	if tr.Type != speech.RadioTransmissionMixUp && tr.Type != speech.RadioTransmissionNoId {
		if suffix := s.readbackCallsignSuffix(from, tcw); suffix != nil {
			tr.Merge(suffix)
		}
	}
	s.keyUpAppendQuestions(from, tr) // KeyUp coach

	tcp := s.State.PrimaryPositionForTCW(tcw)
	rd, err := tr.Render(s.textRand)
	if err != nil {
		s.reportTransmissionFailure(from, tcp, err)
		return ""
	}
	if rd.Written == "" && rd.Spoken == "" {
		return ""
	}

	if ac, ok := s.Aircraft[from]; ok {
		ac.LastRadioTransmission = s.State.SimTime
	}

	s.eventStream.Post(Event{
		Type:                  RadioTransmissionEvent,
		ADSBCallsign:          from,
		ToController:          tcp,
		WrittenText:           rd.Written,
		RadioTransmissionType: tr.Type,
	})
	return rd.Spoken
}

// readbackCallsignSuffix returns the callsign a pilot ends a readback to the
// controller at tcw with.
func (s *Sim) readbackCallsignSuffix(callsign av.ADSBCallsign, tcw TCW) *speech.RadioTransmission {
	ac, ok := s.Aircraft[callsign]
	if !ok {
		return nil
	}

	primaryTCP := s.State.PrimaryPositionForTCW(tcw)
	ctrl := s.State.Controllers[primaryTCP]

	var heavySuper string
	if ctrl != nil && !ctrl.ERAMFacility {
		if perf, ok := db.DB.AircraftPerformance[ac.AircraftType]; ok {
			if perf.WeightClass == "H" {
				heavySuper = " heavy"
			} else if perf.WeightClass == "J" {
				heavySuper = " super"
			}
		}
	}

	// Use GACallsignArg for GA aircraft when addressed with type+trailing3 form
	var csArg any
	if strings.HasPrefix(string(callsign), "N") && ac.LastAddressingForm == AddressingFormTypeTrailing3 {
		csArg = speech.GACallsignArg{
			Callsign:     ac.ADSBCallsign,
			AircraftType: ac.AircraftType,
			UseTypeForm:  true,
			IsEmergency:  ac.EmergencyState != nil,
		}
	} else {
		csArg = speech.CallsignArg{
			Callsign:    ac.ADSBCallsign,
			IsEmergency: ac.EmergencyState != nil,
		}
	}
	return speech.MakeReadbackTransmission("{callsign}"+heavySuper, csArg)
}

///////////////////////////////////////////////////////////////////////////
// Deferred operations

// PendingTransmissionType identifies the type of pilot-initiated transmission.
type PendingTransmissionType int

const (
	PendingTransmissionDeparture                        PendingTransmissionType = iota // Departure checking in
	PendingTransmissionArrival                                                         // Arrival/handoff checking in
	PendingTransmissionPositionCheckIn                                                 // Unidentified arrival checking in with its position
	PendingTransmissionTrafficInSight                                                  // "Traffic in sight" call
	PendingTransmissionFlightFollowingReq                                              // Abbreviated "VFR request"
	PendingTransmissionFlightFollowingFull                                             // Full flight following request as the first call
	PendingTransmissionFlightFollowingAfterGoAhead                                     // Full request after the controller's "go ahead"
	PendingTransmissionGoAround                                                        // Go-around announcement
	PendingTransmissionEmergency                                                       // Emergency stage transmission
	PendingTransmissionRequestApproachClearance                                        // Pilot requesting approach clearance
	PendingTransmissionFieldInSight                                                    // Delayed "field in sight" after "looking"
	PendingTransmissionSpontaneousFieldInSight                                         // Unprompted "field in sight"
	PendingTransmissionRequestVisual                                                   // Spontaneous "field in sight, requesting visual"
	PendingTransmissionRequestVectors                                                  // Pilot requesting vectors (overshot localizer)
	PendingTransmissionRequestAltitude                                                 // Pilot requesting altitude after being vectored off STAR
	PendingTransmissionRequestTowerSwitch                                              // Pilot is close in on the approach without being sent to tower
	PendingTransmissionReportingPointInSight                                           // Delayed reporting point "in sight" after "looking"
	PendingTransmissionSpontaneousReportingPointInSight                                // Unprompted reporting point "in sight"
	PendingTransmissionEstablished                                                     // "Established" on the approach, as the controller asked
	PendingTransmissionCancelIFR                                                       // KeyUp: cancelling IFR, in the air or after landing
	PendingTransmissionWeatherReport                                                   // KeyUp: "we have the weather", with the approach request
	PendingTransmissionClearanceRequest                                                // KeyUp: IFR clearance request on the ground, no tower
	PendingTransmissionReadyForDeparture                                               // KeyUp: "ready for departure", no tower
	PendingTransmissionTowerRelease                                                    // KeyUp: a tower asks for a release on the landline
	PendingTransmissionTowerReply                                                      // KeyUp: the tower's "rolling" or "holding"
	PendingTransmissionDirectRequest                                                   // KeyUp: a departure long on a heading asks for a direct
	PendingTransmissionCenterRequest                                                   // KeyUp: a departure not handed off at the top of the TRACON asks about center
	PendingTransmissionPopupRequest                                                    // KeyUp: "... with a pop-up IFR request"
	PendingTransmissionPopupDetails                                                    // KeyUp: the pop-up's request after "go ahead"
	PendingTransmissionPopupReached                                                    // KeyUp: "level 3,000" when asked to advise reaching it
	PendingTransmissionFFCancel                                                        // KeyUp: a VFR pilot cancels flight following
	PendingTransmissionTowerSwitch                                                     // KeyUp: a VFR pilot asks to go to the tower
	PendingTransmissionPopupCancel                                                     // KeyUp: a pop-up on top cancels IFR
	PendingTransmissionCenterLine                                                      // KeyUp: center on the landline (keyup_center.go)
	PendingTransmissionDiversionRequest                                                // KeyUp: an emergency, request diversion (keyup_diversion.go)
	PendingTransmissionDiversionWeather                                                // KeyUp: the diversion's weather and approach request
	PendingTransmissionClassBRequest                                                   // KeyUp: a VFR pilot asks for a Class B clearance (keyup_classb.go)
	PendingTransmissionCabLine                                                         // KeyUp: ground, local or departure on the landline (keyup_cabline.go)
	PendingTransmissionCab                                                             // KeyUp: a call to ground or tower (keyup_cabradio.go)
)

// FutureFrequencyChange represents a pilot switching to a new frequency.
// Once the Time passes, the aircraft's ControllerFrequency is set and
// the entry is removed.
type FutureFrequencyChange struct {
	ADSBCallsign av.ADSBCallsign
	TCP          TCP
	Time         Time
}

// PendingContact represents a pilot-initiated transmission waiting to be played.
type PendingContact struct {
	ID                     uint64 // Identifies the contact to the clients that say it
	ADSBCallsign           av.ADSBCallsign
	TCP                    TCP
	QueuedTime             Time                      // When the pilot decided to transmit
	ReadyTime              Time                      // When pilot is ready to transmit
	Type                   PendingTransmissionType   // What kind of transmission
	ReportDepartureHeading bool                      // For departures: include assigned heading
	HasQueuedEmergency     bool                      // For departures: trigger emergency after contact
	PrebuiltTransmission   *speech.RadioTransmission // For emergency transmissions: pre-built message
	KeyUpTopic             string                    // KeyUp: what a call in the tower cab is about
	ATIS                   string                    // For arrivals: the ATIS letter the pilot reports, if any
}

// PilotTransmission is what a pilot who has called a controller says,
// rendered from the aircraft's state when it was published.
type PilotTransmission struct {
	ContactID    uint64
	ADSBCallsign av.ADSBCallsign
	Written      string
	Spoken       string
	Voice        string
	Type         speech.RadioTransmissionType
}

// hasPendingCheckIn reports whether the aircraft has a pending arrival or
// departure check-in that hasn't been transmitted yet and still applies.
func (s *Sim) hasPendingCheckIn(callsign av.ADSBCallsign) bool {
	for _, pcs := range s.PendingContacts {
		for _, pc := range pcs {
			if pc.ADSBCallsign == callsign &&
				(pc.Type == PendingTransmissionArrival || pc.Type == PendingTransmissionDeparture ||
					pc.Type == PendingTransmissionPositionCheckIn) &&
				s.contactApplies(pc) {
				return true
			}
		}
	}
	return false
}

// contactReady reports whether the pilot is ready to say a pending contact:
// its ReadyTime has passed and, for a check-in, the track has tagged up.
func (s *Sim) contactReady(pc PendingContact) bool {
	if !s.State.SimTime.After(pc.ReadyTime) {
		return false
	}
	// KeyUp: requests from the satellites wait their turn (keyup_spacing.go).
	if pc.Type.keyUpGatedRequest() && !s.keyUpRequestSpaced() {
		return false
	}
	if pc.Type != PendingTransmissionDeparture && pc.Type != PendingTransmissionArrival {
		return true
	}
	ac, ok := s.Aircraft[pc.ADSBCallsign]
	return ok && (ac.IsAssociated() || s.keyUpNoAutoTrack(ac, nil))
}

// contactApplies reports whether a pending contact is still worth saying:
// the aircraft is still around, a pilot who is ready to talk is on the
// frequency they meant to call, and nothing that has happened since the
// pilot queued it has made it moot.
func (s *Sim) contactApplies(pc PendingContact) bool {
	ac, ok := s.Aircraft[pc.ADSBCallsign]
	if !ok {
		return false
	}
	if pc.Type == PendingTransmissionCabLine {
		return true // the aircraft only carries it
	}
	// A pilot who isn't ready to talk yet may still be switching to the
	// frequency.
	if s.State.SimTime.After(pc.ReadyTime) && ac.ControllerFrequency != ControlPosition(pc.TCP) {
		return false
	}
	// A pilot who read back a frequency change has nothing more to say to
	// the controller they are leaving.
	if !pc.Type.isInitialCheckIn() && s.leavingFrequency(ac.ADSBCallsign, pc.TCP) {
		return false
	}

	switch pc.Type {
	case PendingTransmissionClearanceRequest:
		return ac.KeyUp.Dep.Phase == depCalled
	case PendingTransmissionReadyForDeparture:
		return ac.KeyUp.Dep.Phase == depReadyCalled
	case PendingTransmissionTowerRelease:
		return ac.KeyUp.Dep.TowerRequested && !ac.Released && !ac.IsAirborne()
	case PendingTransmissionTowerReply, PendingTransmissionCenterLine:
		return true
	case PendingTransmissionCab:
		return s.cabCallApplies(ac, pc.KeyUpTopic)
	case PendingTransmissionDirectRequest:
		return ac.IsAirborne() && !ac.KeyUp.Dep.OnItsWay
	case PendingTransmissionPopupRequest, PendingTransmissionPopupDetails:
		return ac.IsAirborne() && !ac.KeyUp.Popup.Cleared
	case PendingTransmissionPopupReached:
		return ac.IsAirborne()
	case PendingTransmissionFFCancel:
		return ac.IsAirborne() && ac.IsAssociated()
	case PendingTransmissionTowerSwitch:
		return ac.IsAirborne() && ac.IsAssociated() && !ac.GotContactTower
	case PendingTransmissionClassBRequest:
		return ac.keyUpClassBRequestStill()
	case PendingTransmissionPopupCancel:
		return ac.IsAirborne() && ac.IsAssociated() && ac.FlightRules == av.FlightRulesIFR
	case PendingTransmissionDiversionRequest:
		return ac.IsAirborne() && !ac.KeyUp.Div.Cleared
	case PendingTransmissionDiversionWeather:
		return ac.IsAirborne() && !ac.Nav.Approach.Cleared
	case PendingTransmissionCenterRequest:
		return ac.IsAssociated() && ac.FlightPlan != nil && ac.FlightPlan.HandoffController == "" &&
			TCP(ac.ControllerFrequency) == TCP(ac.FlightPlan.TrackingController)
	case PendingTransmissionDeparture, PendingTransmissionArrival, PendingTransmissionPositionCheckIn:
		// Checking in is moot once the controller has given the pilot an
		// instruction.
		return !ac.instructedSince(pc)

	case PendingTransmissionTrafficInSight, PendingTransmissionGoAround,
		PendingTransmissionEmergency, PendingTransmissionFieldInSight:
		// Reports of what happened and reports the controller asked for.
		return true

	case PendingTransmissionFlightFollowingReq, PendingTransmissionFlightFollowingFull,
		PendingTransmissionFlightFollowingAfterGoAhead:
		// A request for flight following is moot once the aircraft is landing.
		return ac.IsAirborne()

	case PendingTransmissionRequestApproachClearance:
		// Moot once the clearance came in or the aircraft is no longer
		// tracking the approach course waiting for one.
		return !ac.Nav.Approach.EffectivelyCleared() && ac.Nav.InterceptedButNotCleared()

	case PendingTransmissionSpontaneousFieldInSight, PendingTransmissionRequestVisual:
		// An unprompted report or request is moot once the aircraft is
		// cleared for an approach, immediately or "at fix".
		return !ac.Nav.Approach.EffectivelyCleared()

	case PendingTransmissionRequestVectors:
		// Moot once the controller has given the pilot an instruction,
		// having seen the overshoot and vectored or re-cleared the aircraft.
		return !ac.instructedSince(pc)

	case PendingTransmissionRequestAltitude:
		// Moot once the controller has assigned an altitude, possibly
		// deferred behind a speed change, or cleared the approach, whose
		// altitudes now govern.
		return ac.Nav.Altitude.Assigned == nil && ac.Nav.Altitude.AfterSpeed == nil &&
			!ac.Nav.Approach.EffectivelyCleared()

	case PendingTransmissionRequestTowerSwitch:
		// Moot once the aircraft is no longer flying the approach (went
		// around, clearance cancelled, vectored off). Being sent to tower
		// takes it off the frequency.
		return ac.Nav.Approach.Cleared

	case PendingTransmissionReportingPointInSight:
		return ac.SightedReportingPoint != nil

	case PendingTransmissionEstablished:
		return ac.Nav.EstablishedOnApproach()

	case PendingTransmissionSpontaneousReportingPointInSight:
		return ac.SightedReportingPoint != nil && !ac.Nav.Approach.EffectivelyCleared()

	case PendingTransmissionCancelIFR:
		return !ac.KeyUp.IFRCancelled

	case PendingTransmissionWeatherReport:
		return !ac.Nav.Approach.EffectivelyCleared()

	default:
		// A type without a rule above is never said.
		return false
	}
}

// instructedSince reports whether the controller the contact is for has
// given the pilot an instruction since the pilot queued it. Controller
// requests run between ticks, so one made at the sim time a contact was
// queued came after it.
func (ac *Aircraft) instructedSince(pc PendingContact) bool {
	return ac.LastInstructionFrequency == ControlPosition(pc.TCP) && !ac.LastInstructionTime.Before(pc.QueuedTime)
}

// cullStaleContacts drops the pending contacts that no longer apply. It also
// drops, and reports, ready ones whose transmission can't be rendered, which
// would otherwise stay at the front of their controller's queue.
func (s *Sim) cullStaleContacts() {
	for tcp, pcs := range util.SortedMap(s.PendingContacts) {
		s.PendingContacts[tcp] = slices.DeleteFunc(pcs, func(pc PendingContact) bool {
			if !s.contactApplies(pc) {
				return true
			}
			if s.contactReady(pc) {
				if _, err := s.renderContact(pc); err != nil {
					s.reportTransmissionFailure(pc.ADSBCallsign, pc.TCP, err)
					return true
				}
			}
			return false
		})
	}
}

// leavingFrequency reports whether the pilot of the aircraft is about to
// switch from tcp to another frequency, or to leave the frequency for none.
func (s *Sim) leavingFrequency(callsign av.ADSBCallsign, tcp TCP) bool {
	return slices.ContainsFunc(s.FutureFrequencyChanges, func(fc FutureFrequencyChange) bool {
		return fc.ADSBCallsign == callsign && fc.TCP != tcp
	})
}

// dropPendingContacts removes the aircraft's pending contacts of type ty,
// which an instruction has made moot.
func (s *Sim) dropPendingContacts(callsign av.ADSBCallsign, ty PendingTransmissionType) {
	for tcp, pcs := range s.PendingContacts {
		s.PendingContacts[tcp] = slices.DeleteFunc(pcs, func(pc PendingContact) bool {
			return pc.ADSBCallsign == callsign && pc.Type == ty
		})
	}
}

// addPendingContact adds an aircraft to the pending contacts queue for a controller.
func (s *Sim) addPendingContact(pc PendingContact) {
	if s.PendingContacts == nil {
		s.PendingContacts = make(map[TCP][]PendingContact)
	}
	s.LastContactID++
	pc.ID = s.LastContactID
	pc.QueuedTime = s.State.SimTime
	s.PendingContacts[pc.TCP] = append(s.PendingContacts[pc.TCP], pc)
}

// cancelFutureFrequencyChange removes any pending frequency change for
// the given aircraft. Called when the aircraft's frequency is being managed
// directly (e.g., controller contact, radar services terminated) to prevent
// a stale queued switch from overwriting the new state.
// isFrequencyExit reports whether fc is callsign's pilot leaving the
// frequency after "radar service terminated", for no other controller.
func isFrequencyExit(fc FutureFrequencyChange, callsign av.ADSBCallsign) bool {
	return fc.ADSBCallsign == callsign && fc.TCP == ""
}

// pendingFrequencyExit returns a copy of callsign's pending departure from
// the frequency after "radar service terminated", or nil if there is none.
func (s *Sim) pendingFrequencyExit(callsign av.ADSBCallsign) *FutureFrequencyChange {
	i := slices.IndexFunc(s.FutureFrequencyChanges, func(fc FutureFrequencyChange) bool {
		return isFrequencyExit(fc, callsign)
	})
	if i < 0 {
		return nil
	}
	fc := s.FutureFrequencyChanges[i]
	return &fc
}

func (s *Sim) cancelFutureFrequencyChange(callsign av.ADSBCallsign) {
	s.FutureFrequencyChanges = slices.DeleteFunc(s.FutureFrequencyChanges,
		func(ffc FutureFrequencyChange) bool {
			return ffc.ADSBCallsign == callsign
		})
}

// processFutureFrequencyChanges sets ControllerFrequency for aircraft whose
// frequency-switch time has passed, then removes those entries.
func (s *Sim) processFutureFrequencyChanges() {
	now := s.State.SimTime
	var switched []*Aircraft
	s.FutureFrequencyChanges = util.FilterSliceInPlace(s.FutureFrequencyChanges,
		func(ffc FutureFrequencyChange) bool {
			if now.After(ffc.Time) {
				if ac, ok := s.Aircraft[ffc.ADSBCallsign]; ok {
					s.setControllerFrequency(ac, ffc.TCP)
					switched = append(switched, ac)
				}
				return false
			}
			return true
		})
	for _, ac := range switched {
		s.processDeferredContact(ac)
	}
}

func (s *Sim) setControllerFrequency(ac *Aircraft, pos ControlPosition) {
	if ac.ControllerFrequency != pos {
		s.clearAircraftSTTCommands(ac.ADSBCallsign)
		s.keyUpNoteFrequencyChange(ac, ac.ControllerFrequency, pos)
		ac.ControllerFrequency = pos
		// A frequency change the previous controller wanted at a fix or an
		// altitude, and a report they asked for, are moot.
		ac.ConditionalContact = nil
		ac.ReportEstablished = false
	}
}

// isInitialCheckIn reports whether the transmission type is an aircraft's
// first call to the controller, as opposed to a response or request made
// during an already-established exchange.
func (t PendingTransmissionType) isInitialCheckIn() bool {
	return t == PendingTransmissionDeparture || t == PendingTransmissionArrival ||
		t == PendingTransmissionPositionCheckIn || t == PendingTransmissionFlightFollowingReq ||
		t == PendingTransmissionFlightFollowingFull || t == PendingTransmissionPopupRequest
}

// nextContact returns the pending contact the controller working the given
// positions is to hear next, or nil if no pilot is ready to call them.
func (s *Sim) nextContact(positions []TCP) *PendingContact {
	// A pilot's response or request during an already-established exchange
	// (the full request after "go ahead", "traffic in sight", a go-around,
	// etc.) takes priority over an unrelated aircraft's initial check-in: it
	// would be unrealistic for a third party to key up in the middle of an
	// exchange the controller just initiated. Prefer a ready response, then
	// fall back to initial check-ins.
	// KeyUp: center and the towers on the landline first: they answer
	// the controller, who is waiting for them (Sam, 12-12).
	if pc := s.readyMatching(positions, PendingTransmissionType.keyUpTower); pc != nil {
		return pc
	}
	if s.KeyUpCab != nil && s.State.SimTime.Before(s.KeyUpCab.LineUntil) {
		return nil // the controller is on the landline
	}
	if pc := s.readyMatching(positions, func(t PendingTransmissionType) bool {
		return !t.isInitialCheckIn() && !t.keyUpNewCall()
	}); pc != nil {
		return pc
	}
	// KeyUp: aircraft checking in before new requests, so that arrivals
	// do not wait until the final for a gap (Sam, 17-12).
	if pc := s.readyMatching(positions, PendingTransmissionType.keyUpCheckIn); pc != nil {
		return pc
	}
	return s.readyMatching(positions, func(t PendingTransmissionType) bool {
		return t.isInitialCheckIn() || t.keyUpNewCall()
	})
}

// keyUpCheckIn reports whether the transmission is an aircraft checking in
// on the frequency.
func (t PendingTransmissionType) keyUpCheckIn() bool {
	return t == PendingTransmissionDeparture || t == PendingTransmissionArrival || t == PendingTransmissionPositionCheckIn
}

// keyUpNewCall reports whether the transmission is one of KeyUp's requests
// that start something new rather than answer the controller: they wait
// for the aircraft checking in (an emergency does not).
func (t PendingTransmissionType) keyUpNewCall() bool {
	switch t {
	case PendingTransmissionClearanceRequest, PendingTransmissionReadyForDeparture, PendingTransmissionDirectRequest,
		PendingTransmissionCenterRequest, PendingTransmissionFFCancel, PendingTransmissionTowerSwitch,
		PendingTransmissionPopupCancel, PendingTransmissionCancelIFR, PendingTransmissionClassBRequest:
		return true
	}
	return false
}

// readyMatching returns the longest-waiting pending contact across the given
// positions whose type satisfies match, that the pilot is ready to say, and
// that still applies, or nil if none qualify. Taking the oldest rather than
// the first position's first entry keeps a busy position from starving the
// others.
func (s *Sim) readyMatching(positions []TCP, match func(PendingTransmissionType) bool) *PendingContact {
	var best *PendingContact
	for _, tcp := range positions {
		for i, pc := range s.PendingContacts[tcp] {
			if !match(pc.Type) || !s.contactReady(pc) || !s.contactApplies(pc) {
				continue
			}
			if best == nil || pc.ReadyTime.Before(best.ReadyTime) {
				best = &s.PendingContacts[tcp][i]
			}
		}
	}
	if best == nil {
		return nil
	}
	pc := *best
	return &pc
}

// NextPilotTransmission returns what the controller at tcw is to hear next
// from a pilot calling them, or nil if no pilot is ready to.
func (s *Sim) NextPilotTransmission(tcw TCW) *PilotTransmission {
	pc := s.nextContact(s.GetPositionsForTCW(tcw))
	if pc == nil {
		return nil
	}
	pt, err := s.renderContact(*pc)
	if err != nil {
		// The next tick's culling reports it.
		s.lg.Errorf("%s: %v", pc.ADSBCallsign, err)
		return nil
	}
	if s.keyUpOffered == nil {
		s.keyUpOffered = make(map[uint64]Time)
	}
	if _, ok := s.keyUpOffered[pc.ID]; !ok {
		s.keyUpOffered[pc.ID] = s.State.SimTime
	}
	pt.Voice = s.GetReadbackVoice(pc.ADSBCallsign)
	if pc.Type == PendingTransmissionCenterLine {
		pt.Voice = s.keyUpCenterVoice() // KeyUp: center's own voice
	} else if pc.Type == PendingTransmissionCabLine {
		pt.Voice = s.cabLineVoice(pc.KeyUpTopic)
	} else if pc.Type.keyUpTower() {
		if ac, ok := s.Aircraft[pc.ADSBCallsign]; ok {
			pt.Voice = s.keyUpTowerVoice(ac) // KeyUp: the tower's own voice
		}
	}
	return pt
}

// TakePilotTransmission takes pt out of the queue for the client to play it,
// if it is still what the controller at tcw is to hear next, and reports
// whether it did; the client plays pt only then. Its text, which is what the
// client synthesized, goes to the messages pane, and whatever follows the
// pilot saying it is set in motion. Either way the state is published so
// that the client's reply carries what is now next.
func (s *Sim) TakePilotTransmission(tcw TCW, pt PilotTransmission) bool {
	defer s.publish()

	pc := s.nextContact(s.GetPositionsForTCW(tcw))
	if pc == nil || pc.ID != pt.ContactID {
		return false
	}
	if s.keyUpCallOutOfDate(*pc, pt) {
		return false // the client gets it again, as the pilot would say it now
	}
	s.keyUpRequestSaid(pc.Type) // KeyUp
	if ac, ok := s.Aircraft[pc.ADSBCallsign]; ok && pc.Type == PendingTransmissionClearanceRequest {
		ac.KeyUp.Dep.CalledAt = s.State.SimTime // KeyUp: asked again if not answered
	}
	s.deliverContact(*pc, pt)
	return true
}

// keyUpCallOutOfDate reports whether a pilot call the client got ready a
// while ago no longer says what the pilot would say now: a position or an
// altitude from before a pause or a fast-forward (Sam, 10-12: N8250C
// called "4 miles southwest of KMBT" near BNA). Each call goes back once
// at most.
func (s *Sim) keyUpCallOutOfDate(pc PendingContact, pt PilotTransmission) bool {
	offered, ok := s.keyUpOffered[pc.ID]
	if !ok || s.State.SimTime.Sub(offered) < 20*time.Second || s.keyUpRefreshed[pc.ID] {
		return false
	}
	now, err := s.renderContact(pc)
	if err != nil || now.Written == pt.Written {
		return false
	}
	if s.keyUpRefreshed == nil {
		s.keyUpRefreshed = make(map[uint64]bool)
	}
	s.keyUpRefreshed[pc.ID] = true
	delete(s.keyUpOffered, pc.ID)
	return true
}

// deliverContact takes pc out of the queue, posts pt, what the pilot said
// for it, and sets in motion whatever follows the pilot saying it. The
// aircraft must still be in the sim.
func (s *Sim) deliverContact(pc PendingContact, pt PilotTransmission) {
	s.PendingContacts[pc.TCP] = slices.DeleteFunc(s.PendingContacts[pc.TCP],
		func(p PendingContact) bool { return p.ID == pc.ID })
	delete(s.keyUpOffered, pc.ID) // KeyUp
	delete(s.keyUpRefreshed, pc.ID)
	ac := s.Aircraft[pc.ADSBCallsign]

	switch pc.Type {
	case PendingTransmissionDeparture:
		// KeyUp: a departure's check-in gives its altitude (coach); the
		// airborne call from an airport without a tower does most of the
		// time.
		ac.KeyUp.Dep.ReportedAltitude = ac.KeyUp.Dep.Phase < depReleased || keyUpAirborneWithAltitude(pc.ID)
		if pc.HasQueuedEmergency && ac.EmergencyState != nil {
			ac.EmergencyState.CurrentStage = 0
			s.runEmergencyStage(ac)
		}

	case PendingTransmissionArrival, PendingTransmissionPositionCheckIn:
		if pc.ATIS != "" {
			ac.ReportedATIS = pc.ATIS
		}
		if ac.EmergencyState != nil && ac.EmergencyState.CurrentStage == -1 {
			ac.EmergencyState.CurrentStage = 0
			s.runEmergencyStage(ac)
		}

	case PendingTransmissionGoAround:
		ac.SentAroundForSpacing = false

	case PendingTransmissionCabLine:
		s.cabLineSaid(pc)

	case PendingTransmissionCab:
		s.cabTalks(s.KeyUpCab)

	case PendingTransmissionCancelIFR:
		s.keyUpCancelDelivered(ac)
	}

	s.eventStream.Post(Event{
		Type:                  RadioTransmissionEvent,
		ADSBCallsign:          pc.ADSBCallsign,
		ToController:          pc.TCP,
		WrittenText:           pt.Written,
		RadioTransmissionType: pt.Type,
	})
}

// AnswerRadioCheck has a pilot answer the controller at tcw who asks whether
// they are on the frequency ("are you with me?"), as a controller does when
// the frequency has been too busy for the pilot to call. A pilot who has been
// waiting to call says what they meant to, at once; any other gives their
// callsign. It returns the callsign and the spoken text, as SayAgain does.
func (s *Sim) AnswerRadioCheck(tcw TCW, callsign av.ADSBCallsign) (av.ADSBCallsign, string, error) {
	var spoken string
	_, err := s.dispatchAircraftCommand(tcw, callsign, s.checkCanCommand,
		func(tcw TCW, ac *Aircraft) speech.CommandIntent {
			if pc := s.waitingContact(tcw, ac); pc != nil {
				if pt, err := s.renderContact(*pc); err == nil {
					s.deliverContact(*pc, *pt)
					spoken = pt.Spoken
					return nil
				}
			}
			spoken = s.postReadbackTransmission(callsign, &speech.RadioTransmission{Type: speech.RadioTransmissionReadback}, tcw)
			return nil
		})
	return callsign, spoken, err
}

// waitingContact returns the longest-waiting contact that the aircraft's
// pilot has for the controller at tcw and that still applies, or nil if
// there is none. The pilot is on the controller's frequency, so they can
// say it whether or not they were ready to call yet.
func (s *Sim) waitingContact(tcw TCW, ac *Aircraft) *PendingContact {
	var best *PendingContact
	for _, tcp := range s.GetPositionsForTCW(tcw) {
		for i, pc := range s.PendingContacts[tcp] {
			if pc.ADSBCallsign != ac.ADSBCallsign || ac.ControllerFrequency != ControlPosition(pc.TCP) ||
				!s.contactApplies(pc) {
				continue
			}
			if best == nil || pc.ReadyTime.Before(best.ReadyTime) {
				best = &s.PendingContacts[tcp][i]
			}
		}
	}
	return best
}

// processVirtualControllerContacts handles pending contacts for virtual
// controllers. Human controllers hear theirs when their clients play and
// report them, but virtual controllers have no client, so we process their
// contacts here in the update loop.
func (s *Sim) processVirtualControllerContacts() {
	for tcp, contacts := range util.SortedMap(s.PendingContacts) {
		if !s.isVirtualController(tcp) {
			continue
		}

		s.PendingContacts[tcp] = util.FilterSliceInPlace(contacts,
			func(pc PendingContact) bool {
				if !s.State.SimTime.After(pc.ReadyTime) {
					return true // not ready yet; leave it in the slice
				}

				if ac, ok := s.Aircraft[pc.ADSBCallsign]; ok && ac.IsDeparture() {
					// For departures contacting virtual controllers, enqueue climbing to
					// cruise altitude.
					s.enqueueDepartOnCourse(ac.ADSBCallsign)
				}
				// In any case, we can drop it from the pending contacts slice.
				return false
			})
	}
}

// enqueueControllerContact adds an aircraft to the pending contacts queue.
// Called when an aircraft should contact a controller (after handoff accepted, etc.)
// fromPos is the controller position the aircraft is coming from, used to
// determine whether this is the first contact in a TRACON facility (for ATIS reporting).
func (s *Sim) enqueueControllerContact(ac *Aircraft, tcp TCP, fromPos ControlPosition, delayReduction time.Duration) {
	if tcp == "" {
		s.lg.Errorf("%s: no controller to send the pilot to", ac.ADSBCallsign)
		return
	}

	// Aircraft will switch frequency, then listen before transmitting (3-6 sec).
	switchDelay := s.frequencySwitchDelay()
	listenDelay := s.Rand.DurationRange(3*time.Second, 7*time.Second)
	s.FutureFrequencyChanges = append(s.FutureFrequencyChanges, FutureFrequencyChange{
		ADSBCallsign: ac.ADSBCallsign,
		TCP:          tcp,
		Time:         s.State.SimTime.Add(max(switchDelay-delayReduction, 0)),
	})

	s.addPendingContact(PendingContact{
		ADSBCallsign: ac.ADSBCallsign,
		TCP:          tcp,
		ReadyTime:    s.State.SimTime.Add(max(switchDelay+listenDelay-delayReduction, 0)),
		Type:         ac.checkInTransmissionType(),
		ATIS:         s.atisToReport(ac, tcp, fromPos),
	})
}

// frequencySwitchDelay returns how long a pilot takes to change frequency
// after reading back the instruction to.
func (s *Sim) frequencySwitchDelay() time.Duration {
	return s.Rand.DurationRange(2*time.Second, 5*time.Second)
}

// callForRadarIdentification has the pilot of an aircraft whose flight plan
// no controller tracks call tcp, who takes the flight plan. The track
// associates with it once the controller has the aircraft squawk its code.
// A virtual controller assigns the code as soon as the pilot calls.
func (s *Sim) callForRadarIdentification(ac *Aircraft, fp *FlightPlan, tcp TCP) {
	fp.TrackingController = tcp
	fp.OwningTCW = s.tcwForPosition(tcp)
	if s.isVirtualController(tcp) {
		s.setControllerFrequency(ac, tcp)
		s.enqueueTransponderChange(ac.ADSBCallsign, fp.AssignedSquawk, ac.Mode, 0)
		return
	}
	s.giveFlightStrip(fp, tcp)
	s.enqueueControllerContact(ac, TCP(s.State.ResolveController(tcp)), ac.ControllerFrequency, 0)
}

// checkInTransmissionType returns what the pilot says on calling a new
// controller. A VFR whose flight following request hasn't been taken up yet
// makes the same request again, and a pilot not yet radar identified gives
// their position again.
func (ac *Aircraft) checkInTransmissionType() PendingTransmissionType {
	switch {
	case ac.RequestedFlightFollowing && !ac.IsAssociated():
		return util.Select(ac.WaitingForGoAhead, PendingTransmissionFlightFollowingReq,
			PendingTransmissionFlightFollowingFull)
	case !ac.IsAssociated() && ac.Squawk == av.NoAssignedCodeSquawk:
		return PendingTransmissionPositionCheckIn
	case ac.IsDeparture():
		return PendingTransmissionDeparture
	default:
		return PendingTransmissionArrival
	}
}

// atisToReport returns the ATIS letter an arrival checking in with tcp will
// report, if any. Pilots only give the ATIS when they first contact a TRACON
// controller in a facility, and not all of them do.
func (s *Sim) atisToReport(ac *Aircraft, tcp TCP, fromPos ControlPosition) string {
	if ac.IsDeparture() || ac.IsOverflight() || !s.isTRACONController(ControlPosition(tcp)) ||
		!s.isFirstFacilityContact(fromPos) {
		return ""
	}
	letter := s.State.ATISLetter[ac.ArrivalAirport]
	// KeyUp: no ATIS at airports without a tower; 60% give it (vice: 85%).
	if letter == "" || keyUpNoATIS(ac) || s.Rand.Float32() >= keyUpATISChance {
		return ""
	}

	// Possible report having the previous ATIS if it has changed recently: always
	// report the last one in the first 20 seconds after a change, then linearly
	// ramp down the probability to zero 3 minutes after a change.
	age := s.State.SimTime.Sub(s.ATISChangedTime[ac.ArrivalAirport])
	p := 1 - max(0, (age.Seconds()-20)/(300-20))
	if s.Rand.Float32() < float32(p) {
		return string(rune((letter[0]-'A'+25)%26 + 'A'))
	}
	return letter
}

// isFirstFacilityContact reports whether the aircraft is making its first
// call to a controller in this facility: the source position belongs to
// another facility, or is unknown.
func (s *Sim) isFirstFacilityContact(fromPos ControlPosition) bool {
	if _, ok := s.State.Controllers[s.State.ResolveController(fromPos)]; !ok {
		return true // Unknown source, assume new facility
	}
	return s.State.IsExternalController(fromPos)
}

// virtualControllerTransferComms handles the comms transfer when a handoff
// from a virtual controller is accepted. If the pilot is currently on the
// virtual's frequency, the transfer happens immediately; otherwise it is
// deferred until the pilot arrives on the virtual's frequency.
func (s *Sim) virtualControllerTransferComms(ac *Aircraft, virtualTCP TCP, targetTCP TCP) {
	if ac.ControllerFrequency == ControlPosition(virtualTCP) {
		// Pilot is on the virtual's frequency right now.
		if s.isVirtualController(targetTCP) {
			// Virtual-to-virtual: instant frequency change, then check
			// for further deferred contacts on the new position.
			s.setControllerFrequency(ac, ControlPosition(targetTCP))
			s.processDeferredContact(ac)
		} else {
			// Virtual-to-human: realistic switch/listen delay.
			s.enqueueControllerContact(ac, targetTCP, ControlPosition(virtualTCP), 0)
		}
	} else {
		// Pilot hasn't reached the virtual's frequency yet. Store a
		// deferred contact so that when the pilot does arrive, we send
		// them onward to targetTCP.
		if s.DeferredContacts == nil {
			s.DeferredContacts = make(map[av.ADSBCallsign]map[ControlPosition]TCP)
		}
		if s.DeferredContacts[ac.ADSBCallsign] == nil {
			s.DeferredContacts[ac.ADSBCallsign] = make(map[ControlPosition]TCP)
		}
		s.DeferredContacts[ac.ADSBCallsign][ControlPosition(virtualTCP)] = targetTCP
	}
}

// processDeferredContact checks whether the aircraft's current frequency
// matches a deferred contact entry. If so, it triggers the transfer (instant
// for virtual targets, enqueued for human targets) and removes the entry.
func (s *Sim) processDeferredContact(ac *Aircraft) {
	if s.DeferredContacts == nil {
		return
	}
	m, ok := s.DeferredContacts[ac.ADSBCallsign]
	if !ok {
		return
	}
	targetTCP, ok := m[ac.ControllerFrequency]
	if !ok {
		return
	}
	delete(m, ac.ControllerFrequency)
	if len(m) == 0 {
		delete(s.DeferredContacts, ac.ADSBCallsign)
	}

	// Cancel the orphaned PendingContact for the virtual position that
	// directed the pilot here (it was created by contactController).
	virtualTCP := TCP(ac.ControllerFrequency)
	if pcs, ok := s.PendingContacts[virtualTCP]; ok {
		s.PendingContacts[virtualTCP] = slices.DeleteFunc(pcs,
			func(pc PendingContact) bool { return pc.ADSBCallsign == ac.ADSBCallsign })
	}

	if s.isVirtualController(targetTCP) {
		// Virtual-to-virtual: instant, then recurse.
		s.setControllerFrequency(ac, ControlPosition(targetTCP))
		s.processDeferredContact(ac)
	} else {
		// Virtual-to-human: realistic delay.
		s.enqueueControllerContact(ac, targetTCP, ac.ControllerFrequency, 0)
	}
}

// enqueueDepartureContact adds a departure to the pending contacts queue.
// Departures are ready immediately (they're already on frequency).
func (s *Sim) enqueueDepartureContact(ac *Aircraft, tcp TCP) {
	if tcp == "" {
		s.lg.Errorf("%s: no departure controller to check in with", ac.ADSBCallsign)
		return
	}

	s.setControllerFrequency(ac, ControlPosition(tcp))
	s.addPendingContact(PendingContact{
		ADSBCallsign:           ac.ADSBCallsign,
		TCP:                    tcp,
		ReadyTime:              s.State.SimTime,
		Type:                   PendingTransmissionDeparture,
		ReportDepartureHeading: ac.ReportDepartureHeading,
		HasQueuedEmergency:     ac.EmergencyState != nil && ac.EmergencyState.CurrentStage == -1,
	})
}

func (s *Sim) contactDeparture(ac *Aircraft, fp *FlightPlan) {
	tcp := fp.InboundHandoffController
	s.lg.Debug("contacting departure controller", slog.String("tcp", string(tcp)))

	// Mark as already contacted so we only send one contact message
	ac.DepartureContactAltitude = -1

	// Queue the contact (may be delayed due to radio activity)
	s.enqueueDepartureContact(ac, tcp)
}

// enqueuePilotTransmission adds a pilot-initiated transmission to the pending queue.
func (s *Sim) enqueuePilotTransmission(callsign av.ADSBCallsign, tcp TCP, txType PendingTransmissionType) {
	s.addPendingContact(PendingContact{
		ADSBCallsign: callsign,
		TCP:          tcp,
		ReadyTime:    s.State.SimTime,
		Type:         txType,
	})
}

// enqueueEmergencyTransmission adds an emergency transmission to the pending queue.
// Emergency transmissions have a pre-built message since they're generated at trigger time.
func (s *Sim) enqueueEmergencyTransmission(callsign av.ADSBCallsign, tcp TCP, rt *speech.RadioTransmission) {
	s.addPendingContact(PendingContact{
		ADSBCallsign:         callsign,
		TCP:                  tcp,
		ReadyTime:            s.State.SimTime,
		Type:                 PendingTransmissionEmergency,
		PrebuiltTransmission: rt,
	})
}

// renderContact renders what the pilot says for a pending contact, from the
// aircraft's current state. Its choice of phrasing depends only on the
// contact, so it stays the same from one state update to the next while the
// facts it reports change. It changes nothing in the sim.
func (s *Sim) renderContact(pc PendingContact) (*PilotTransmission, error) {
	ac, ok := s.Aircraft[pc.ADSBCallsign]
	if !ok {
		return nil, av.ErrNoAircraftForCallsign
	}

	r := rand.New(pc.ID)
	rt := s.contactTransmission(pc, ac, r)
	// The pilot starts with the name of the controller they are calling and
	// their callsign. KeyUp: a tower on the landline says its own name.
	if ctrl := s.State.Controllers[pc.TCP]; ctrl != nil && !pc.Type.keyUpTower() {
		prefix := contactPrefix(ac, ctrl, r)
		if pc.Type == PendingTransmissionCab && pc.KeyUpTopic == "GA" {
			// KeyUp: "American 123, going around", and no more.
			prefix = speech.MakeContactTransmission("{callsign}", speech.CallsignArg{Callsign: ac.ADSBCallsign, AlwaysFullCallsign: true})
		}
		prefix.Merge(rt)
		rt = prefix
	}

	rd, err := rt.Render(r)
	if err != nil {
		return nil, err
	}
	return &PilotTransmission{
		ContactID:    pc.ID,
		ADSBCallsign: pc.ADSBCallsign,
		Written:      rd.Written,
		Spoken:       rd.Spoken,
		Type:         rt.Type,
	}, nil
}

// contactTransmission returns what the pilot says for a pending contact after
// calling the controller.
func (s *Sim) contactTransmission(pc PendingContact, ac *Aircraft, r *rand.Rand) *speech.RadioTransmission {
	var rt *speech.RadioTransmission

	switch pc.Type {
	case PendingTransmissionDeparture:
		if ac.KeyUp.Dep.Phase >= depReleased {
			rt = s.keyUpAirborneTransmission(ac, pc.ID) // KeyUp: no tower
			break
		}
		sid := ""
		if ac.ReportDepartureSID {
			sid = ac.SID
		}
		rt = ac.Nav.DepartureMessage(sid, pc.ReportDepartureHeading)

	case PendingTransmissionClearanceRequest:
		rt = s.keyUpClearanceTransmission(ac)

	case PendingTransmissionReadyForDeparture:
		rt = s.keyUpReadyTransmission(ac)

	case PendingTransmissionTowerRelease:
		rt = s.keyUpTowerTransmission(ac, keyUpTowerRequest)

	case PendingTransmissionTowerReply:
		rt = s.keyUpTowerTransmission(ac, ac.KeyUp.Dep.TowerReply)

	case PendingTransmissionCenterLine, PendingTransmissionCab, PendingTransmissionCabLine:
		t := *pc.PrebuiltTransmission
		rt = &t

	case PendingTransmissionDirectRequest:
		rt = s.keyUpDirectRequestTransmission(ac)

	case PendingTransmissionCenterRequest:
		rt = s.keyUpCenterRequestTransmission(ac)

	case PendingTransmissionPopupRequest, PendingTransmissionPopupDetails, PendingTransmissionPopupReached,
		PendingTransmissionFFCancel, PendingTransmissionPopupCancel:
		rt = s.keyUpPopupTransmission(ac, pc.Type)

	case PendingTransmissionTowerSwitch:
		rt = s.keyUpTowerSwitchTransmission(ac)

	case PendingTransmissionClassBRequest:
		rt = s.keyUpClassBRequestTransmission(ac)

	case PendingTransmissionDiversionRequest, PendingTransmissionDiversionWeather:
		rt = s.keyUpDiversionTransmission(ac, pc.Type)

	case PendingTransmissionArrival:
		rt = ac.ContactMessage()
		rt.Type = speech.RadioTransmissionContact
		s.keyUpInboundAirport(ac, rt)
		if pc.ATIS != "" {
			rt.Add("[we have information {ch}|information {ch}|we have {ch}]", pc.ATIS)
		}

	case PendingTransmissionPositionCheckIn:
		rt = s.routePositionReport(ac)
		rt.Type = speech.RadioTransmissionContact
		if pc.ATIS != "" {
			rt.Add("[we have information {ch}|information {ch}|we have {ch}]", pc.ATIS)
		}

	case PendingTransmissionTrafficInSight:
		rt = speech.MakeContactTransmission("[we've got the traffic|we have the traffic in sight|traffic in sight now]")

	case PendingTransmissionFieldInSight, PendingTransmissionSpontaneousFieldInSight:
		rt = speech.MakeContactTransmission("[we have the field in sight now|field in sight|we have the airport in sight now]")

	case PendingTransmissionReportingPointInSight, PendingTransmissionSpontaneousReportingPointInSight:
		rp := ac.SightedReportingPoint
		if pc.Type == PendingTransmissionReportingPointInSight {
			// The controller named it, so any of its names will do.
			rt = speech.MakeContactTransmission("[{rp} in sight now|{rp} in sight]", rand.SampleSlice(r, rp.Names))
		} else {
			// Unprompted, the pilot gives its full name.
			rt = speech.MakeContactTransmission("{rp} in sight", rp.Name())
		}

	case PendingTransmissionFlightFollowingReq:
		// KeyUp: with the position, so that the controller can find it
		// (Sam): "10 miles west of Nashville at 4,500, VFR request".
		rt = s.keyUpPositionReport(ac)
		rt.Add("[VFR request|with a VFR request]")
		rt.Type = speech.RadioTransmissionContact

	case PendingTransmissionFlightFollowingFull:
		rt = s.generateFlightFollowingMessage(ac, r)

	case PendingTransmissionFlightFollowingAfterGoAhead:
		// KeyUp: destination, altitude and type; the position was in the
		// first call.
		rt = s.keyUpFlightFollowingDetails(ac)

	case PendingTransmissionGoAround:
		rt = speech.MakeContactTransmission("[going around|on the go]")
		targetAlt, _, _ := ac.Nav.TargetAltitude()
		currentAlt := ac.Altitude()
		if currentAlt < targetAlt {
			rt.Add("[at|] {alt} [climbing|for] {alt}", currentAlt, targetAlt)
		} else {
			rt.Add("[at|] {alt}", currentAlt)
		}
		if ac.GoAroundOnRunwayHeading {
			rt.Add("[runway heading|on a runway heading]")
		} else if ac.Nav.Heading.Assigned != nil {
			rt.Add("heading {hdg}", int(*ac.Nav.Heading.Assigned+0.5))
		}
		if ac.SentAroundForSpacing {
			rt.Add("[tower sent us around for spacing|we were sent around for spacing]")
		}
		rt.Type = speech.RadioTransmissionUnexpected

	case PendingTransmissionRequestApproachClearance:
		rt = speech.MakeContactTransmission("[are we cleared for the approach|looking for the approach|we're going to need the approach here shortly]")
		rt.Type = speech.RadioTransmissionUnexpected

	case PendingTransmissionRequestVectors:
		if ac.Nav.Approach.HasLocalizer() {
			rt = speech.MakeContactTransmission("[we're going to overshoot the localizer, request vectors|we're gonna be unable to intercept, request new heading|we're going to miss the localizer, request vectors]")
		} else {
			rt = speech.MakeContactTransmission("[we're going to overshoot the final approach course, request vectors|we're gonna be unable to intercept, request new heading|we're going to miss final, request vectors]")
		}
		rt.Type = speech.RadioTransmissionUnexpected

	case PendingTransmissionRequestAltitude:
		rt = speech.MakeContactTransmission("[what altitude should we maintain|what altitude do you want us at]")
		rt.Type = speech.RadioTransmissionUnexpected

	case PendingTransmissionRequestTowerSwitch:
		if keyUpIFRArrivalToUncontrolled(ac) {
			// KeyUp: no tower to switch to.
			rt = speech.MakeContactTransmission("[can we switch to advisory|request frequency change to advisory|okay to go to the advisory frequency]")
		} else {
			rt = speech.MakeContactTransmission("[should we switch to tower|do you want us with tower|should we contact tower]")
		}
		rt.Type = speech.RadioTransmissionUnexpected

	case PendingTransmissionEmergency:
		t := *pc.PrebuiltTransmission
		t.Type = speech.RadioTransmissionUnexpected // Mark as urgent for display
		rt = &t

	case PendingTransmissionEstablished:
		rt = &speech.RadioTransmission{Type: speech.RadioTransmissionContact}
		ac.establishedReport().Render(rt, r)

	case PendingTransmissionCancelIFR:
		rt = s.keyUpCancelTransmission(ac)

	case PendingTransmissionWeatherReport:
		rt = s.keyUpWeatherTransmission(ac, r)

	case PendingTransmissionRequestVisual:
		runway := ""
		if ac.Nav.Approach.Assigned != nil {
			runway = ac.Nav.Approach.Assigned.Runway
		}

		// Pilot just reports field in sight and requests "the visual" —
		// it's the controller's decision whether to clear a plain visual
		// (CVA) or a charted visual procedure (C).
		rt = speech.MakeContactTransmission(
			"[field in sight|we have the airport in sight], [request visual|requesting the visual|can we get the visual] [approach |]runway {rwy}",
			runway)

	}

	return rt
}

// routePositionReport is the pilot's report of the aircraft's position from
// the nearest fix of its route, ahead of the aircraft or just passed, and
// its altitude.
func (s *Sim) routePositionReport(ac *Aircraft) *speech.RadioTransmission {
	var rt speech.RadioTransmission

	fixes := util.FilterSlice(append([]av.Waypoint{ac.Nav.PassedWaypoint}, ac.Nav.Waypoints...),
		func(wp av.Waypoint) bool {
			_, ok := db.DB.LookupWaypoint(wp.Fix)
			return ok
		})
	if len(fixes) > 0 {
		dist := func(wp av.Waypoint) float32 { return math.NMDistance2LL(ac.Position(), wp.Location) }
		nearest := slices.MinFunc(fixes, func(a, b av.Waypoint) int { return cmp.Compare(dist(a), dist(b)) })
		rt.Add(relativePosition(ac.Position(), nearest.Location)+" {fix}", nearest.Fix)
	}

	cur := ac.Altitude()
	if target, _, _ := ac.Nav.TargetAltitude(); math.Abs(target-cur) > 200 {
		rt.Add("[leaving|out of] {alt} for {alt}", cur, target)
	} else {
		rt.Add("at {alt}", cur)
	}
	return &rt
}

// contactPrefix returns how a pilot starts a call to ctrl: the controller's
// name and the full callsign.
func contactPrefix(ac *Aircraft, ctrl *av.Controller, r *rand.Rand) *speech.RadioTransmission {
	var heavySuper string
	if perf, ok := db.DB.AircraftPerformance[ac.AircraftType]; ok && !ctrl.ERAMFacility {
		if perf.WeightClass == "H" {
			heavySuper = " heavy"
		} else if perf.WeightClass == "J" {
			heavySuper = " super"
		}
	}

	// For emergency aircraft, 50% of the time add "emergency aircraft" after heavy/super
	if ac.EmergencyState != nil && r.Bool() {
		heavySuper += " emergency aircraft"
	}

	var csArg any = speech.CallsignArg{
		Callsign:           ac.ADSBCallsign,
		IsEmergency:        ac.EmergencyState != nil,
		AlwaysFullCallsign: true,
	}
	// KeyUp: once the controller has used the abbreviated callsign, the
	// pilot does too (AIM 4-2-4).
	if strings.HasPrefix(string(ac.ADSBCallsign), "N") && ac.LastAddressingForm == AddressingFormTypeTrailing3 &&
		ac.EmergencyState == nil {
		csArg = speech.GACallsignArg{
			Callsign:     ac.ADSBCallsign,
			AircraftType: ac.AircraftType,
			UseTypeForm:  true,
		}
	}

	if ac.TypeOfFlight == av.FlightTypeDeparture {
		return speech.MakeContactTransmission("{dctrl}, {callsign}"+heavySuper, ctrl, csArg)
	}
	return speech.MakeContactTransmission("{actrl}, {callsign}"+heavySuper, ctrl, csArg)
}

type FutureChangeSquawk struct {
	ADSBCallsign av.ADSBCallsign
	Code         av.Squawk
	Mode         av.TransponderMode
	Time         Time
}

func (s *Sim) enqueueTransponderChange(callsign av.ADSBCallsign, code av.Squawk, mode av.TransponderMode,
	delayReduction time.Duration) {
	wait := max(s.Rand.DurationRange(5*time.Second, 10*time.Second)-delayReduction, 0)
	s.FutureSquawkChanges = append(s.FutureSquawkChanges,
		FutureChangeSquawk{ADSBCallsign: callsign, Code: code, Mode: mode, Time: s.State.SimTime.Add(wait)})
}

func (s *Sim) processFutureSquawkChanges() {
	s.FutureSquawkChanges = util.FilterSliceInPlace(s.FutureSquawkChanges,
		func(fcs FutureChangeSquawk) bool {
			if s.State.SimTime.After(fcs.Time) {
				if ac, ok := s.Aircraft[fcs.ADSBCallsign]; ok {
					ac.Squawk = fcs.Code
					ac.Mode = fcs.Mode
				}
				return false
			}
			return true
		})
}

type PilotSpeech struct {
	Callsign av.ADSBCallsign
	Type     speech.RadioTransmissionType
	Text     string
	SimTime  Time // Virtual simulation time when transmission was made
}
