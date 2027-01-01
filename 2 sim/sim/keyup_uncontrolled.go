// sim/keyup_uncontrolled.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: IFR arrivals to airports without an operating control tower.
//
// The controller releases the pilot to the advisory frequency once direct
// communications are no longer needed (7110.65 4-8-8), first telling them
// how to cancel IFR (4-2-10): "no traffic observed between you and the
// Lebanon airport, report cancellation of IFR in the air or on the ground
// on this frequency, change to advisory frequency approved". The pilot
// later calls back on the approach frequency to cancel, either in the air
// when the weather allows or after landing. The controller answers "IFR
// cancellation received, radar service terminated" (4-2-10, 5-1-9).
//
// Until the arrival has cancelled, no other IFR aircraft can use the
// airport ("one in, one out"); KeyUp warns when a departure from there is
// released while an arrival is still open.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/aviation/db"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

// advisoryFrequency is the frequency that an aircraft released to the
// common traffic advisory frequency is tuned to. No controller works it.
const advisoryFrequency ControlPosition = "_CTAF"

const (
	// airborneCancelChance is how often a pilot cancels IFR in the air,
	// when the weather at the airport is VMC.
	airborneCancelChance = 0.3
	// immediateCancelChance is how often a pilot cancels IFR in the
	// readback of the change to the advisory frequency, close in and in
	// VMC.
	immediateCancelChance = 0.2
	// immediateCancelDistance is how close to the airport, in nautical
	// miles, a pilot may cancel at once.
	immediateCancelDistance = 15
	// haveWeatherChance is how often a pilot asked to advise when they
	// have the weather already has it.
	haveWeatherChance = 0.25
	// cancelUnansweredTimeout is how long a pilot who cancelled waits for
	// the controller to answer before giving up.
	cancelUnansweredTimeout = 60 * time.Second
	// cancelQueuedTimeout is how long a landed aircraft waits for a
	// chance to say its cancellation on a busy frequency.
	cancelQueuedTimeout = 4 * time.Minute
	// radarTerminatedGrace is how long after "IFR cancellation received"
	// the controller has to say "radar service terminated".
	radarTerminatedGrace = 4 * time.Second
)

// KeyUpArrival is the state of an IFR arrival to an airport without an
// operating control tower.
type KeyUpArrival struct {
	// Dep is the departure from an airport without a tower
	// (keyup_departure.go).
	Dep KeyUpDeparture
	// Popup is a pop-up IFR request, and flight following (keyup_popup.go).
	Popup KeyUpPopup
	// Div is a diversion (keyup_diversion.go).
	Div KeyUpDiversion

	// CenterVFR is set on a VFR aircraft on flight following that center
	// hands off; TowerSwitchAsked once a VFR pilot asked to go to the tower
	// of his destination; VFRDescending once a VFR overflight started down
	// to its field (keyup_centervfr.go).
	CenterVFR, TowerSwitchAsked, VFRDescending bool
	// FFSince is when a VFR aircraft's flight following started (radar
	// contact with a human controller); FixMissAt when speech recognition
	// last missed a fix said to it (keyup_centervfr.go).
	FFSince, FixMissAt Time
	// Center is the aircraft's APREQ with center (keyup_center.go).
	Center KeyUpCenter
	// Rubric is what the OTS rubric checks keep (keyup_rubric.go).
	Rubric KeyUpRubric
	// Alert is its CA and LA (keyup_alerts.go).
	Alert KeyUpAlert
	// ClassB is what it keeps about the Class B (keyup_classb.go).
	ClassB KeyUpClassB

	// AdvisoryApproved is set once the controller approved the change to
	// the advisory frequency.
	AdvisoryApproved bool
	// CancelTCP is the position the pilot calls to cancel IFR.
	CancelTCP TCP
	// AirborneCancelAt is when the pilot calls to cancel IFR in the air,
	// if they will.
	AirborneCancelAt Time

	// Landed is set once the aircraft is on the ground, waiting to cancel.
	Landed         bool
	GroundCancelAt Time

	CancelQueued   bool
	CancelQueuedAt Time
	IFRCancelled   bool
	CancelledAt    Time
	// CancelAckedAt is when the controller said "IFR cancellation received".
	CancelAckedAt Time
	// WeatherReportAt is when the pilot, asked to advise when they have
	// the weather, calls with it and their approach request.
	WeatherReportAt Time

	// Coach is what the KeyUp coach keeps about the aircraft
	// (keyup_coach.go).
	Coach KeyUpCoach

	// HintsGiven records which training hints have been posted about the
	// aircraft, so that each is posted only once.
	HintsGiven uint8
}

// The training hints that KeyUp posts about an arrival.
const (
	hintNoTower uint8 = 1 << iota
	hintLandedWithoutRelease
	hintRadarTerminated
	hintCancelUnanswered
)

// KeyUpUncontrolled reports whether an airport has no tower.
func KeyUpUncontrolled(icao av.ICAOAirportCode) bool { return isUncontrolledAirport(icao) }

// isUncontrolledAirport reports whether the airport has no air traffic
// control tower. Airports the database does not know are taken to have one.
func isUncontrolledAirport(icao av.ICAOAirportCode) bool {
	if db.DB == nil || icao == "" {
		return false
	}
	if _, ok := db.DB.Airports[icao]; !ok {
		return false
	}
	id := faaID(icao)
	return !db.DB.IsATCT(id) && !db.DB.IsTRACON(id) && !db.DB.IsATCT(string(icao)) && !db.DB.IsTRACON(string(icao))
}

// KeyUpIsUncontrolledAirport reports whether the airport has no tower, for
// the traffic presets (cmd/vice/keyup_traffic.go: towered and uncontrolled
// satellites apart).
func KeyUpIsUncontrolledAirport(icao av.ICAOAirportCode) bool { return isUncontrolledAirport(icao) }

// faaID returns the FAA identifier of an airport, by which towers and
// TRACONs are listed: KMQY is MQY.
func faaID(icao av.ICAOAirportCode) string {
	id := string(icao)
	if len(id) == 4 && (id[0] == 'K' || id[0] == 'P') {
		id = id[1:]
	}
	return id
}

// keyUpInboundAirport adds the airport to an arrival's check-in, unless it
// lands at the facility's own airport: "at six thousand, inbound
// Murfreesboro".
func (s *Sim) keyUpInboundAirport(ac *Aircraft, rt *speech.RadioTransmission) {
	if s.keyUpCenterVFRCheckIn(ac, rt) {
		return
	}
	if ac.TypeOfFlight != av.FlightTypeArrival || ac.ArrivalAirport == "" || s.isMainAirport(ac.ArrivalAirport) {
		return
	}
	rt.Add("[inbound|inbound to|landing] {airport}", ac.ArrivalAirport)
}

// keyUpIFRArrivalToUncontrolled reports whether the aircraft is an IFR
// aircraft landing at an airport without a tower.
func keyUpIFRArrivalToUncontrolled(ac *Aircraft) bool {
	return ac.FlightRules == av.FlightRulesIFR && isUncontrolledAirport(ac.ArrivalAirport)
}

// keyUpCommand runs the KeyUp commands and KeyUp's handling of the vice
// commands that it changes. handled is false for any other command.
func (s *Sim) keyUpCommand(tcw TCW, callsign av.ADSBCallsign, command string) (intent speech.CommandIntent, handled bool, err error) {
	// Said to center on the landline (keyup_center.go).
	if handled, err := s.keyUpCenterCommand(tcw, callsign, command); handled {
		return nil, true, err
	}
	// In the tower cab (keyup_cabradio.go).
	if ac, ok := s.Aircraft[callsign]; ok && ac.Cab != nil {
		if intent, handled, err := s.keyUpCabCommand(tcw, ac, command); handled {
			return intent, true, err
		}
		if strings.HasPrefix(command, "TW/") {
			return nil, true, nil
		}
	}
	if intent, handled, err := s.keyUpDepartureCommand(tcw, callsign, command); handled {
		return intent, true, err
	}
	if ac, ok := s.Aircraft[callsign]; ok {
		if command == "SAYAGAIN/FIX" || strings.HasPrefix(command, "RVF?") {
			// A fix speech recognition didn't understand: write down the
			// fixes it could hear, to see why (Sam, 10-12).
			s.lg.Warnf("KeyUp STT: %s: fix not understood (%s); fixes it knows: %v", callsign, command,
				s.keyUpSTTFixes(ac, ac.GetSTTFixes(db.DB.IsARTCC(s.State.Facility))))
		}
		if command == "SAYAGAIN/FIX" {
			// The second miss in a row: the pilot asks for it spelled, as
			// a real one would (Sam, 10-12).
			k := &ac.KeyUp
			if !k.FixMissAt.IsZero() && s.State.SimTime.Sub(k.FixMissAt) < 2*time.Minute {
				k.FixMissAt = Time{}
				return keyUpSayIntent{Text: "[say again, can you spell that fix?|I still didn't get that fix, " +
					"could you spell it?|sorry, can you spell the fix?]"}, true, nil
			}
			k.FixMissAt = s.State.SimTime
		}
		if intent, ok := s.keyUpVFROnCourse(ac, command); ok {
			return intent, true, nil
		}
		if intent, ok := s.keyUpClassBCommand(ac, command); ok {
			return intent, true, nil
		}
		s.keyUpTowerSwitchEarly(ac, command)
		if intent, handled := s.keyUpDiversionCommand(ac, command); handled {
			return intent, true, nil
		}
		if intent, handled, err := s.keyUpPopupCommand(ac, command); handled {
			return intent, true, err
		}
		if intent, handled := s.keyUpPatternEntry(tcw, ac, command); handled {
			return intent, true, nil
		}
	}
	switch {
	case command == "LAA" || command == "TAL":
		// "Low altitude alert, check your altitude immediately" / "traffic
		// alert": the coach notes it (keyup_rubric.go); the pilot acts on
		// the instructions with it.
		ac, ok := s.Aircraft[callsign]
		if !ok {
			return nil, true, av.ErrNoAircraftForCallsign
		}
		if command == "LAA" {
			ac.KeyUp.Rubric.LowAltSaidAt = s.State.SimTime
			return keyUpSayIntent{Text: "[checking our altitude|checking altitude now|roger, checking]"}, true, nil
		}
		ac.KeyUp.Rubric.TrafficAlertSaidAt, ac.KeyUp.Rubric.TrafficCalledAt = s.State.SimTime, s.State.SimTime
		return nil, true, nil

	case strings.HasPrefix(command, "EFC+"):
		// "Expect further clearance in 10 minutes".
		intent, err = s.keyUpEFCIn(tcw, callsign, command[4:])
		return intent, true, err

	case strings.HasPrefix(command, "EFC") && len(command) == 7:
		// "Expect further clearance 1530" (7110.65 4-6-4): the pilot
		// reads it back.
		intent, err = s.keyUpEFC(tcw, callsign, command[3:])
		return intent, true, err

	case command == "RCT":
		// "Radar contact": a departure from an airport without a tower
		// frees its airport.
		if ac, ok := s.Aircraft[callsign]; ok {
			s.keyUpDepartureRadarContact(ac)
		}
		return nil, true, nil

	case command == "ADV":
		intent, err = s.ChangeToAdvisory(tcw, callsign)
		return intent, true, err

	case command == "CXLR":
		intent, err = s.IFRCancellationReceived(tcw, callsign)
		return intent, true, err

	case command == "ADVWX":
		intent, err = s.AdviseWeather(tcw, callsign)
		return intent, true, err

	case command == "SQ1200":
		// Heard alone after the pilot cancelled IFR, "squawk VFR" is
		// what was understood of "IFR cancellation received, radar
		// service terminated, squawk VFR".
		if ac, ok := s.Aircraft[callsign]; ok && ac.KeyUp.IFRCancelled && ac.KeyUp.CancelAckedAt.IsZero() &&
			s.pendingFrequencyExit(callsign) == nil {
			ac.KeyUp.CancelAckedAt = s.State.SimTime
			if ac.KeyUp.Landed {
				s.leaveForAdvisory(ac)
				return keyUpGoodDayIntent{}, true, nil
			}
			intent, err = s.RadarServicesTerminated(tcw, callsign, 0)
			return intent, true, err
		}

	case command == "AFF":
		intent, err = s.ConfirmFacility(tcw, callsign)
		return intent, true, err

	case command == "ALTM":
		// An altimeter setting: the coach checks it (keyup_altimeter.go)
		// and the pilot reads it back if it was asked for.
		return nil, true, nil

	case command == "VR":
		intent, err = s.VectorReason(tcw, callsign)
		return intent, true, err

	case command == "FC":
		// "Frequency change approved" to an aircraft cleared for an
		// approach to an airport without a tower releases it to the
		// advisory frequency.
		if ac, ok := s.Aircraft[callsign]; ok && ac.Nav.Approach.Cleared && !s.trackHandedOff(ac) &&
			keyUpIFRArrivalToUncontrolled(ac) {
			intent, err = s.ChangeToAdvisory(tcw, callsign)
			return intent, true, err
		}

	case command == "TO" || strings.HasPrefix(command, "TO/"):
		// There is no tower to contact. The pilot goes to the advisory
		// frequency, and the controller is told what to say instead.
		ac, ok := s.Aircraft[callsign]
		if !ok || !keyUpIFRArrivalToUncontrolled(ac) || ac.KeyUp.AdvisoryApproved {
			break
		}
		var freq int
		if f, ok := strings.CutPrefix(command, "TO/"); ok {
			if freq, err = strconv.Atoi(f); err != nil {
				return nil, true, ErrInvalidCommandSyntax
			}
		}
		from := TCP(ac.ControllerFrequency)
		intent, err = s.ContactTower(tcw, callsign, av.Frequency(freq))
		if err == nil && ac.GotContactTower && ac.ControllerFrequency != from {
			s.approveAdvisory(ac, from, false)
			s.keyUpHint(ac, from, hintNoTower, fmt.Sprintf("%s has no control tower: say \"change to advisory frequency approved\" (7110.65 4-8-8)",
				db.AirportDisplayId(ac.ArrivalAirport)))
		}
		return intent, true, err
	}
	return nil, false, nil
}

// ChangeToAdvisory approves the aircraft's change to the advisory
// frequency of the airport it is landing at (7110.65 4-8-8).
func (s *Sim) ChangeToAdvisory(tcw TCW, callsign av.ADSBCallsign) (speech.CommandIntent, error) {
	return s.dispatchControlledAircraftCommand(tcw, callsign,
		func(tcw TCW, ac *Aircraft) speech.CommandIntent {
			k := &ac.KeyUp
			if k.IFRCancelled {
				// "Frequency change approved" after the cancellation: the
				// pilot leaves. "Radar service terminated" would have
				// done that already. On the ground there is no radar
				// service to terminate.
				if k.Landed {
					s.leaveForAdvisory(ac)
					if k.CancelAckedAt.IsZero() {
						return keyUpGoodDayIntent{}
					}
					return nil // "good day" was said for the cancellation
				}
				if s.pendingFrequencyExit(ac.ADSBCallsign) == nil {
					s.keyUpHint(ac, k.CancelTCP, hintRadarTerminated, fmt.Sprintf("%s: after an IFR cancellation, say \"radar service terminated\" (7110.65 5-1-9)",
						ac.ADSBCallsign))
				}
				s.leaveForAdvisory(ac)
				return advisoryFrequencyIntent{VFR: true}
			}
			if k.Landed {
				return speech.MakeUnableIntent("[standby, we're about to cancel|we're on the ground, we'll cancel in a moment]")
			}
			if unable := advisoryRefusal(ac); unable != nil {
				return unable
			}
			if ac.FlightRules == av.FlightRulesVFR {
				// The VFR pilot leaves the frequency once they have read
				// back.
				s.cancelFutureFrequencyChange(ac.ADSBCallsign)
				s.FutureFrequencyChanges = append(s.FutureFrequencyChanges, FutureFrequencyChange{
					ADSBCallsign: ac.ADSBCallsign,
					Time:         s.State.SimTime.Add(s.frequencySwitchDelay()),
				})
				return advisoryFrequencyIntent{VFR: true}
			}
			if s.approveAdvisory(ac, TCP(ac.ControllerFrequency), true) {
				return advisoryFrequencyIntent{CancelNow: true}
			}
			return advisoryFrequencyIntent{}
		})
}

// advisoryReadback is the pilot's readback of a change to the advisory
// frequency to make later, at fix if it is given, or their refusal.
func (s *Sim) advisoryReadback(ac *Aircraft, fix string) speech.CommandIntent {
	if unable := advisoryRefusal(ac); unable != nil {
		return unable
	}
	return advisoryFrequencyIntent{AtFix: fix, VFR: ac.FlightRules == av.FlightRulesVFR}
}

// advisoryRefusal returns the pilot's refusal to change to the advisory
// frequency, or nil if they can.
func advisoryRefusal(ac *Aircraft) speech.CommandIntent {
	if ac.FlightRules == av.FlightRulesVFR {
		return nil
	}
	if !isUncontrolledAirport(ac.ArrivalAirport) {
		return speech.MakeUnableIntent("unable. {airport} has a tower, should we contact tower?", ac.ArrivalAirport)
	}
	return ac.towerContactRefusal()
}

// approveAdvisory releases an IFR aircraft to the advisory frequency; it
// will cancel IFR with the controller at tcp. In VMC the pilot may cancel
// at once, if cancelNow allows it: then it stays on the frequency and true
// is returned. Otherwise the pilot cancels later, in the air or after
// landing.
func (s *Sim) approveAdvisory(ac *Aircraft, tcp TCP, cancelNow bool) bool {
	k := &ac.KeyUp
	k.AdvisoryApproved = true
	if tcp != "" && tcp != "_TOWER" && tcp != advisoryFrequency {
		k.CancelTCP = tcp
	}
	ac.GotContactTower = true

	if s.airportIsVMC(ac.ArrivalAirport) {
		_, human := s.ControlPositions[k.CancelTCP]
		human = human && !s.isVirtualController(k.CancelTCP)
		near := math.NMDistance2LL(ac.Position(), ac.ArrivalAirportLocation()) < immediateCancelDistance
		switch u := s.Rand.Float32(); {
		case cancelNow && human && near && u < immediateCancelChance:
			k.IFRCancelled = true
			k.CancelledAt = s.State.SimTime
			return true
		case k.AirborneCancelAt.IsZero() && u < immediateCancelChance+airborneCancelChance:
			delay := s.Rand.Float32Range(10, 60)
			k.AirborneCancelAt = s.State.SimTime.Add(time.Duration(delay * float32(time.Second)))
		}
	}
	s.setControllerFrequency(ac, advisoryFrequency)
	return false
}

// AdviseWeather asks the pilot of an IFR arrival to advise when they have
// the weather at the airport and their approach request. Most call back
// with it a little later; some have it already.
func (s *Sim) AdviseWeather(tcw TCW, callsign av.ADSBCallsign) (speech.CommandIntent, error) {
	return s.dispatchControlledAircraftCommand(tcw, callsign,
		func(tcw TCW, ac *Aircraft) speech.CommandIntent {
			if ac.FlightRules != av.FlightRulesIFR {
				return speech.MakeUnableIntent("unable. We're VFR")
			}
			if !ac.IsArrival() {
				return notLandingHere
			}
			if s.Rand.Float32() < haveWeatherChance {
				return weatherReportIntent{Approach: s.requestedApproach(ac)}
			}
			delay := s.Rand.Float32Range(20, 60)
			ac.KeyUp.WeatherReportAt = s.State.SimTime.Add(time.Duration(delay * float32(time.Second)))
			return weatherWilcoIntent{}
		})
}

// IFRCancellationReceived acknowledges the pilot's cancellation of IFR
// (7110.65 4-2-10). The controller also says "radar service terminated".
func (s *Sim) IFRCancellationReceived(tcw TCW, callsign av.ADSBCallsign) (speech.CommandIntent, error) {
	return s.dispatchControlledAircraftCommand(tcw, callsign,
		func(tcw TCW, ac *Aircraft) speech.CommandIntent {
			k := &ac.KeyUp
			if !k.IFRCancelled {
				return speech.MakeUnableIntent("[we haven't cancelled IFR yet|say again, we're still IFR]")
			}
			k.CancelAckedAt = s.State.SimTime
			if k.Landed {
				// On the ground, radar service has ended with the landing
				// (7110.65 5-1-9): the pilot is done.
				s.leaveForAdvisory(ac)
				return keyUpGoodDayIntent{}
			}
			return nil
		})
}

// keyUpHoldLanded is called when an aircraft lands. An IFR aircraft that
// lands at an airport without a tower and has not cancelled IFR stays on
// the ground until it has, and true is returned. It is no longer flown.
func (s *Sim) keyUpHoldLanded(ac *Aircraft) bool {
	k := &ac.KeyUp
	if k.IFRCancelled || k.Landed || !keyUpIFRArrivalToUncontrolled(ac) {
		return false
	}
	if !k.AdvisoryApproved {
		// Landed still on the approach frequency, so the controller never
		// released the pilot; they cancel there.
		tcp := TCP(ac.ControllerFrequency)
		if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
			return false
		}
		k.CancelTCP = tcp
		s.keyUpHint(ac, tcp, hintLandedWithoutRelease, fmt.Sprintf("%s landed at %s without a change to the advisory frequency (7110.65 4-8-8)",
			ac.ADSBCallsign, db.AirportDisplayId(ac.ArrivalAirport)))
	}

	now := s.State.SimTime
	k.Landed = true
	// Most pilots cancel within half a minute; a few take up to a minute.
	u := s.Rand.Float32()
	k.GroundCancelAt = now.Add(time.Duration((5 + 55*u*u) * float32(time.Second)))

	// Stop on the runway, with the transponder off.
	fs := &ac.Nav.FlightState
	fs.Altitude = fs.ArrivalAirportElevation
	fs.PrevAltitude = fs.Altitude
	fs.IAS, fs.GS, fs.AltitudeRate = 0, 0, 0
	ac.Nav.Approach.Cleared = false
	ac.Mode = av.TransponderModeStandby
	ac.ConditionalContact = nil
	return true
}

// keyUpUpdate runs once a second. It has pilots call to cancel IFR, and
// takes landed aircraft off the airport once they have.
func (s *Sim) keyUpUpdate() {
	now := s.State.SimTime
	s.keyUpAutoControl()
	s.keyUpPopupSpawn()
	s.keyUpDiversionSpawn()
	s.keyUpAlertUpdate()
	s.keyUpRubricUpdate()
	if !s.State.LaunchConfig.KeyUpAutoControl { // not on the home screen's background
		s.keyUpSeparationCheck()
		s.keyUpSnapshot()
	}
	for _, callsign := range util.SortedMapKeys(s.Aircraft) {
		ac, ok := s.Aircraft[callsign]
		if !ok {
			continue
		}
		if ac.Cab != nil {
			continue // keyup_cab.go works it
		}
		k := &ac.KeyUp
		s.keyUpDepartureUpdate(ac)
		s.keyUpPopupUpdate(ac)
		s.keyUpDiversionUpdate(ac)
		s.keyUpCenterUpdate(ac)
		if s.keyUpVFRArrivalUpdate(ac); s.Aircraft[callsign] == nil {
			continue // it left the sim at its field
		}
		s.keyUpClassBUpdate(ac)
		s.keyUpSOPUpdate(ac)
		if !k.WeatherReportAt.IsZero() && now.After(k.WeatherReportAt) {
			k.WeatherReportAt = Time{}
			tcp := TCP(ac.ControllerFrequency)
			if _, ok := s.ControlPositions[tcp]; ok && !s.isVirtualController(tcp) {
				s.enqueuePilotTransmission(callsign, tcp, PendingTransmissionWeatherReport)
			}
		}
		if !k.AdvisoryApproved && !k.Landed {
			continue
		}

		if !k.IFRCancelled {
			if !k.CancelQueued {
				airborne := !k.Landed && !k.AirborneCancelAt.IsZero() && now.After(k.AirborneCancelAt)
				ground := k.Landed && now.After(k.GroundCancelAt)
				if airborne || ground {
					s.queueCancelIFR(ac)
				}
			} else if k.Landed && now.Sub(k.CancelQueuedAt) > cancelQueuedTimeout {
				// The frequency was never free; the pilot cancelled by
				// phone.
				s.deleteAircraft(ac, DeleteLanded)
			}
			continue
		}

		terminated := ac.ControllerFrequency == "" || ac.ControllerFrequency == advisoryFrequency ||
			s.pendingFrequencyExit(callsign) != nil
		if !k.Landed && !k.CancelAckedAt.IsZero() && !terminated && now.Sub(k.CancelAckedAt) > radarTerminatedGrace {
			s.keyUpHint(ac, k.CancelTCP, hintRadarTerminated, fmt.Sprintf("%s: after \"IFR cancellation received\", also say \"radar service terminated\" (7110.65 5-1-9)",
				callsign))
			s.leaveForAdvisory(ac)
			terminated = true
		}

		if k.Landed {
			if ac.ControllerFrequency == "" || ac.ControllerFrequency == advisoryFrequency {
				s.deleteAircraft(ac, DeleteLanded)
			} else if now.Sub(k.CancelledAt) > cancelUnansweredTimeout {
				s.keyUpHint(ac, k.CancelTCP, hintCancelUnanswered, fmt.Sprintf("%s's IFR cancellation was not answered (7110.65 4-2-10)", callsign))
				s.deleteAircraft(ac, DeleteLanded)
			}
		} else if !terminated && ac.ControllerFrequency == ControlPosition(k.CancelTCP) &&
			now.Sub(k.CancelledAt) > cancelUnansweredTimeout {
			s.keyUpHint(ac, k.CancelTCP, hintCancelUnanswered, fmt.Sprintf("%s's IFR cancellation was not answered (7110.65 4-2-10)", callsign))
			s.leaveForAdvisory(ac)
		}
	}
}

// queueCancelIFR has the pilot go back to the approach frequency and call
// to cancel IFR.
func (s *Sim) queueCancelIFR(ac *Aircraft) {
	k := &ac.KeyUp
	tcp := k.CancelTCP
	if tcp == "" && ac.FlightPlan != nil {
		tcp = ac.FlightPlan.TrackingController
	}
	if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
		// Nobody to call: the pilot cancels with flight service.
		k.IFRCancelled = true
		k.CancelledAt = s.State.SimTime
		if k.Landed {
			s.deleteAircraft(ac, DeleteLanded)
		}
		return
	}
	k.CancelTCP = tcp
	k.CancelQueued = true
	k.CancelQueuedAt = s.State.SimTime
	s.setControllerFrequency(ac, tcp)
	s.enqueuePilotTransmission(ac.ADSBCallsign, tcp, PendingTransmissionCancelIFR)
}

// leaveForAdvisory has a pilot who cancelled IFR go back to the advisory
// frequency.
func (s *Sim) leaveForAdvisory(ac *Aircraft) {
	s.cancelFutureFrequencyChange(ac.ADSBCallsign)
	s.setControllerFrequency(ac, advisoryFrequency)
}

// keyUpCancelTransmission is what the pilot says to cancel IFR.
func (s *Sim) keyUpCancelTransmission(ac *Aircraft) *speech.RadioTransmission {
	if ac.KeyUp.Landed {
		return speech.MakeContactTransmission("[on the ground at {airport}|we're down at {airport}|landed {airport}], [cancel IFR|cancelling IFR|please cancel our IFR]",
			ac.ArrivalAirport)
	}
	miles := int(math.NMDistance2LL(ac.Position(), ac.ArrivalAirportLocation()) + 0.5)
	return speech.MakeContactTransmission("[{num} miles out, we'd like to cancel IFR in the air|we'd like to cancel IFR now, {num} miles from the field|field in sight {num} miles out, cancel IFR in the air]",
		max(miles, 1))
}

// keyUpWeatherTransmission is the pilot's call with the weather and their
// approach request.
func (s *Sim) keyUpWeatherTransmission(ac *Aircraft, r *rand.Rand) *speech.RadioTransmission {
	rt := speech.MakeContactTransmission("[we have the weather at {airport}|we've got the weather at {airport}|we have the weather for {airport}]",
		ac.ArrivalAirport)
	speech.ApproachRequestIntent{Approach: s.requestedApproach(ac)}.Render(rt, r)
	return rt
}

// keyUpGoAround is called when the aircraft goes around: a pilot who had
// not yet cancelled IFR is back with the controller for another approach.
func (ac *Aircraft) keyUpGoAround() {
	if k := &ac.KeyUp; !k.IFRCancelled {
		*k = KeyUpArrival{CancelTCP: k.CancelTCP, HintsGiven: k.HintsGiven}
	}
}

// keyUpCancelDelivered is called once the pilot has said that they cancel
// IFR.
func (s *Sim) keyUpCancelDelivered(ac *Aircraft) {
	ac.KeyUp.IFRCancelled = true
	ac.KeyUp.CancelledAt = s.State.SimTime
}

// keyUpCheckRelease warns the controller who released an IFR departure
// from an airport without a tower while an IFR arrival there has not yet
// cancelled ("one in, one out").
func (s *Sim) keyUpCheckRelease(dep *Aircraft, tcp TCP) {
	if dep.FlightRules != av.FlightRulesIFR || !isUncontrolledAirport(dep.DepartureAirport) {
		return
	}
	for _, callsign := range util.SortedMapKeys(s.Aircraft) {
		ac := s.Aircraft[callsign]
		if ac == dep || ac.ArrivalAirport != dep.DepartureAirport || ac.FlightRules != av.FlightRulesIFR ||
			ac.KeyUp.IFRCancelled {
			continue
		}
		if ac.KeyUp.AdvisoryApproved || ac.KeyUp.Landed || ac.Nav.Approach.Cleared {
			s.eventStream.Post(Event{
				Type:         StatusMessageEvent,
				ToController: tcp,
				WrittenText: fmt.Sprintf("KeyUp: %s released while %s, inbound to %s, has not cancelled IFR (one in, one out)",
					dep.ADSBCallsign, callsign, db.AirportDisplayId(dep.DepartureAirport)),
			})
			return
		}
	}
}

// keyUpHint posts a training hint about the aircraft to the controller at
// tcp, once per aircraft and hint.
func (s *Sim) keyUpHint(ac *Aircraft, tcp TCP, hint uint8, text string) {
	if ac.KeyUp.HintsGiven&hint != 0 {
		return
	}
	ac.KeyUp.HintsGiven |= hint
	// In the coach window with the other hints, not among the messages
	// (Sam, 14-12).
	s.keyUpCoachHint(tcp, text)
}

// keyUpGoodDayIntent is a pilot's goodbye on leaving the frequency.
type keyUpGoodDayIntent struct{}

func (keyUpGoodDayIntent) Render(rt *speech.RadioTransmission, r *rand.Rand) {
	rt.Add("[good day|thanks, good day|good day, thanks for the help]")
}

// weatherWilcoIntent is the pilot's answer to "advise when you have the
// weather".
type weatherWilcoIntent struct{}

func (weatherWilcoIntent) Render(rt *speech.RadioTransmission, r *rand.Rand) {
	rt.Add("[wilco|will do|we'll advise|we'll call you with the weather]")
}

// weatherReportIntent is the pilot's answer to "advise when you have the
// weather" when they already have it.
type weatherReportIntent struct {
	Approach string
}

func (w weatherReportIntent) Render(rt *speech.RadioTransmission, r *rand.Rand) {
	rt.Add("[we already have the weather|we have the weather already|we've got the weather]")
	speech.ApproachRequestIntent{Approach: w.Approach}.Render(rt, r)
}

// advisoryFrequencyIntent is the pilot's readback of a change to the
// advisory frequency.
type advisoryFrequencyIntent struct {
	AtFix     string // for a change at a fix
	VFR       bool
	CancelNow bool // the pilot cancels IFR right away and stays on frequency
}

func (a advisoryFrequencyIntent) Render(rt *speech.RadioTransmission, r *rand.Rand) {
	switch {
	case a.CancelNow:
		rt.Add("[we'd like to cancel IFR now|we have the field, we can cancel IFR now|we'll cancel IFR now if that works]")
		return
	case a.AtFix != "":
		rt.Add("[advisory at {fix}|at {fix} we'll go to advisory|switching to advisory at {fix}]", a.AtFix)
	case a.VFR:
		rt.Add("[frequency change approved, good day|switching, good day|thanks, good day]")
		return
	default:
		rt.Add("[change to advisory approved|going to advisory|over to advisory|switching to advisory]")
	}
	rt.Add("[we'll report the cancel|will report cancellation|we'll cancel with you|]")
}

// keyUpSequenceRe is a sequence number in a transmission: "number two".
var keyUpSequenceRe = regexp.MustCompile(`\bnumber (one|two|three|four|five|six|1|2|3|4|5|6)\b`)

// keyUpUncontrolledVisualCoach checks a visual approach clearance to an
// airport without a tower: as ZME trains it, "cleared visual approach at
// the Lebanon airport", without a runway and without a sequence number
// (Sam, 15-12).
func (s *Sim) keyUpUncontrolledVisualCoach(ac *Aircraft, tcp TCP, executed []string, said string) {
	if !isUncontrolledAirport(ac.ArrivalAirport) {
		return
	}
	visual := ""
	for _, cmd := range executed {
		if appr, _, ok := s.parseApproachClearance(cmd); ok && strings.HasPrefix(appr, "_VIS") {
			visual = cmd
		}
	}
	if visual == "" {
		return
	}
	name := faaID(ac.ArrivalAirport)
	if v := speech.GetAirportTelephonyVariants(string(ac.ArrivalAirport)); len(v) > 0 {
		name = v[0]
	}
	var what []string
	if visual != "CVA" || strings.Contains(said, "runway") {
		what = append(what, "no runway")
	}
	if keyUpSequenceRe.MatchString(said) {
		what = append(what, "no sequence number")
	}
	if len(what) > 0 {
		s.keyUpCoachHint(tcp, fmt.Sprintf("%s: a visual approach to an airport without a tower takes %s: \"cleared visual approach at the %s airport\" (ZME)",
			ac.ADSBCallsign, strings.Join(what, " and "), name))
	}
}
