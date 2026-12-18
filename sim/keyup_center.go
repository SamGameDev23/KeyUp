// sim/keyup_center.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package sim

// KeyUp: APREQs and point outs to center on the landline (bouw C, gesprekken
// 5 en 6, agreed with Sam on 12-12):
//
//	S: "Razorback, Nashville Approach, APREQ"
//	C: "Go for Razorback"
//	S: "APREQ N123AB, 15 miles northeast of Nashville, request climb to 11,000"
//	C: approved (as requested), stand by and call back, radar contact (the
//	   controller hands off), "send me a point out", or unable
//
//	S: "Razorback, Nashville Approach, point out, 5 miles south of Smyrna,
//	   N123AB, 4,000"
//	C: "N123AB point out approved, (initials)" / unable
//
// The client (client/keyup_landline.go) turns what is said on the landline
// into the commands ZLCALL, ZLAPREQ[/C110][/DSYI][/PRNAV.36], ZLPO and
// ZLSAY. A point out with STARS goes to a center that is online (in the
// BNA overlay only Razorback, C22) and is accepted, or one in twenty
// refused; see keyUpCenterPointOut. Center speaks in its own voice, like
// the towers.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/speech"
	"github.com/mmp/vice/util"
)

// KeyUpCenter is an aircraft's coordination with center.
type KeyUpCenter struct {
	// Phase is where the APREQ stands; Due when center calls back
	// (centerStandby), or when the coach checks the handoff
	// (centerRadarContact).
	Phase int
	Due   Time
	// Request is the restated request, "climb to {alt}", with its
	// arguments; empty for "as requested".
	Request     string
	RequestArgs []any
}

const (
	centerNone = iota
	centerStandby
	centerWaitPointOut
	centerRadarContact
)

// keyUpCenterTCP is center's position: Razorback (132.55), or else the
// first center position there is.
func (s *Sim) keyUpCenterTCP() (ControlPosition, *av.Controller) {
	var first ControlPosition
	for pos, ctrl := range util.SortedMap(s.State.Controllers) {
		if !ctrl.ERAMFacility {
			continue
		}
		if int(ctrl.Frequency) == 132550 {
			return pos, ctrl
		}
		if first == "" {
			first = pos
		}
	}
	return first, s.State.Controllers[first]
}

// keyUpCenterName is center's station name, "Razorback" for "ZME 22
// Razorback".
func (s *Sim) keyUpCenterName() string {
	if _, ctrl := s.keyUpCenterTCP(); ctrl != nil {
		if f := strings.Fields(ctrl.Callsign); len(f) >= 3 {
			return strings.Join(f[2:], " ")
		}
	}
	return "Memphis Center"
}

// keyUpIsCenter reports whether pos is center's position.
func (s *Sim) keyUpIsCenter(pos ControlPosition) bool {
	c, _ := s.keyUpCenterTCP()
	return c != "" && pos == c
}

// keyUpCenterVoice is the voice of center on the landline.
func (s *Sim) keyUpCenterVoice() string {
	return s.VoiceAssigner.GetVoice(av.ADSBCallsign("KEYUP_CTR_"+strings.ToUpper(s.keyUpCenterName())), s.textRand)
}

// keyUpCenterInitials are the operating initials of the center
// controller, the same all session.
func (s *Sim) keyUpCenterInitials() string {
	if s.keyUpCenterOIs == "" {
		letters := "ABCDEFGHJKLMNPRSTW"
		s.keyUpCenterOIs = string(letters[s.Rand.Intn(len(letters))]) + string(letters[s.Rand.Intn(len(letters))])
	}
	return s.keyUpCenterOIs
}

// keyUpCenterSay queues what center says on the landline. The text is made
// now, so that it does not change before it is said.
func (s *Sim) keyUpCenterSay(ac *Aircraft, tcp TCP, text string, args ...any) {
	s.addPendingContact(PendingContact{
		ADSBCallsign:         ac.ADSBCallsign,
		TCP:                  tcp,
		ReadyTime:            s.State.SimTime.Add(s.Rand.DurationRange(1*time.Second, 3*time.Second)),
		Type:                 PendingTransmissionCenterLine,
		PrebuiltTransmission: speech.MakeContactTransmission(text, args...),
	})
}

// keyUpCenterCommand handles what the controller said to center on the
// landline. handled is false for anything else.
func (s *Sim) keyUpCenterCommand(tcw TCW, callsign av.ADSBCallsign, command string) (handled bool, err error) {
	if !strings.HasPrefix(command, "ZL") {
		return false, nil
	}
	ac, ok := s.Aircraft[callsign]
	if !ok {
		return true, av.ErrNoAircraftForCallsign
	}
	tcp := s.keyUpLandlineTCP(tcw, ac)
	if tcp == "" {
		// Center answers on the controller's frequency: the aircraft is
		// someone else's; any on the controller's frequency will carry it.
		ac = s.keyUpLandlineCarrier(tcw)
		if ac == nil {
			return true, nil
		}
		tcp = TCP(ac.ControllerFrequency)
	}
	// What center had still to say is moot now that the controller spoke
	// again (Sam, 12-12: a late "Razorback" to an earlier call).
	for tcp, pcs := range s.PendingContacts {
		s.PendingContacts[tcp] = slices.DeleteFunc(pcs, func(pc PendingContact) bool {
			return pc.Type == PendingTransmissionCenterLine
		})
	}
	cs := speech.CallsignArg{Callsign: callsign}
	ois := s.keyUpCenterInitials()
	c := &s.Aircraft[callsign].KeyUp.Center

	switch {
	case command == "ZLCALL":
		s.keyUpCenterSay(ac, tcp, "[go for "+s.keyUpCenterName()+"|"+s.keyUpCenterName()+"|"+
			s.keyUpCenterName()+", go ahead]")

	case command == "ZLSAY":
		s.keyUpCenterSay(ac, tcp, "[say again the callsign?|say again, which aircraft?|who was that?]")

	case strings.HasPrefix(command, "ZLAPREQ"):
		c.Request, c.RequestArgs = keyUpCenterRequest(command)
		switch r := s.Rand.Float32(); {
		case r < 0.60:
			s.keyUpCenterApproved(ac, tcp, callsign, "")
		case r < 0.80:
			c.Phase, c.Due = centerStandby, s.State.SimTime.Add(s.Rand.DurationRange(15*time.Second, 60*time.Second))
			s.keyUpCenterSay(ac, tcp, "[stand by|standby|"+s.keyUpCenterName()+", stand by|stand by, let me look]")
		case r < 0.88:
			c.Phase, c.Due = centerRadarContact, s.State.SimTime.Add(2*time.Minute)
			s.keyUpCenterSay(ac, tcp, "[{callsign} radar contact|radar contact {callsign}], "+ois, cs)
		case r < 0.95:
			c.Phase = centerWaitPointOut
			s.keyUpCenterSay(ac, tcp, "[send me a point out on him|point him out to me|can you point him out?|"+
				"I don't see him, point him out]")
		default:
			c.Phase = centerNone
			s.keyUpCenterUnable(ac, tcp, "")
		}

	case command == "ZLPO":
		// A point out said on the landline.
		if c.Phase == centerWaitPointOut {
			s.keyUpCenterApproved(ac, tcp, callsign, "")
			break
		}
		if s.Rand.Float32() < 0.92 {
			s.Aircraft[callsign].KeyUp.Rubric.PointedOut = true
			s.keyUpCenterSay(ac, tcp, "[{callsign} point out approved|point out approved {callsign}|"+
				"{callsign}, point out approved], "+ois, cs)
		} else {
			s.keyUpCenterSay(ac, tcp, "[unable, I've got traffic there|unable on {callsign}, traffic], "+ois, cs)
		}

	default:
		return false, nil
	}
	return true, nil
}

// keyUpLandlineTCP is the controller's position that has ac, or "".
func (s *Sim) keyUpLandlineTCP(tcw TCW, ac *Aircraft) TCP {
	if s.State.TCWControlsPosition(tcw, ac.ControllerFrequency) {
		return TCP(ac.ControllerFrequency)
	}
	return ""
}

// keyUpLandlineCarrier is an aircraft on the controller's frequency, to
// carry what center says that is about no aircraft ("go for Razorback").
func (s *Sim) keyUpLandlineCarrier(tcw TCW) *Aircraft {
	for _, ac := range util.SortedMap(s.Aircraft) {
		if s.State.TCWControlsPosition(tcw, ac.ControllerFrequency) {
			return ac
		}
	}
	return nil
}

// keyUpCenterRequest is the request of a ZLAPREQ command restated:
// ZLAPREQ/C110/DSYI is "climb to 11,000, direct SYI", ZLAPREQ/PRNAV.36
// "RNAV runway three six approach".
func keyUpCenterRequest(command string) (string, []any) {
	var parts []string
	var args []any
	for _, f := range strings.Split(command, "/")[1:] {
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case 'C', 'E', 'A':
			alt, err := strconv.Atoi(f[1:])
			if err != nil {
				continue
			}
			parts = append(parts, map[byte]string{'C': "climb to {alt}", 'E': "descend to {alt}", 'A': "{alt}"}[f[0]])
			args = append(args, alt*100)
		case 'D':
			parts = append(parts, "direct {fix}")
			args = append(args, f[1:])
		case 'P':
			// An approach: PRNAV.36, PILS.20L.
			typ, rwy, ok := strings.Cut(f[1:], ".")
			if !ok || rwy == "" {
				continue
			}
			words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "niner"}
			var said []string
			for _, r := range rwy {
				switch {
				case r >= '0' && r <= '9':
					said = append(said, words[r-'0'])
				case r == 'L':
					said = append(said, "left")
				case r == 'R':
					said = append(said, "right")
				case r == 'C':
					said = append(said, "center")
				}
			}
			if typ == "LOCALIZER" {
				typ = "localizer"
			} else if typ == "VISUAL" {
				typ = "visual"
			}
			parts = append(parts, typ+" runway "+strings.Join(said, " ")+" approach")
		}
	}
	return strings.Join(parts, ", "), args
}

// keyUpCenterApproved is center approving the APREQ, restating the request
// when it knows it (7110.65 2-1-18). prefix starts a call back.
func (s *Sim) keyUpCenterApproved(ac *Aircraft, tcp TCP, callsign av.ADSBCallsign, prefix string) {
	c := &s.Aircraft[callsign].KeyUp.Center
	args := []any{speech.CallsignArg{Callsign: callsign}}
	text := "[{callsign} approved as requested|approved as requested|{callsign} approved]"
	if c.Request != "" && s.Rand.Float32() < 0.6 {
		text = "{callsign} " + c.Request + " approved"
		args = append(args, c.RequestArgs...)
	}
	c.Phase, c.Request, c.RequestArgs = centerNone, "", nil
	s.keyUpCenterSay(ac, tcp, prefix+text+", "+s.keyUpCenterInitials(), args...)
}

// keyUpCenterUnable is center refusing the APREQ.
func (s *Sim) keyUpCenterUnable(ac *Aircraft, tcp TCP, prefix string) {
	c := &ac.KeyUp.Center
	c.Phase, c.Request, c.RequestArgs = centerNone, "", nil
	s.keyUpCenterSay(ac, tcp, prefix+"[unable, traffic|unable, I've got traffic in that area|"+
		"unable on {callsign}, keep him in your airspace], "+s.keyUpCenterInitials(),
		speech.CallsignArg{Callsign: ac.ADSBCallsign})
}

// keyUpCenterUpdate runs once a second for each aircraft: center calls back
// after "stand by", and the coach checks the handoff after "radar contact".
func (s *Sim) keyUpCenterUpdate(ac *Aircraft) {
	c := &ac.KeyUp.Center
	if c.Phase == centerNone || c.Phase == centerWaitPointOut || s.State.SimTime.Before(c.Due) {
		return
	}
	tcp := TCP(ac.ControllerFrequency)
	if _, ok := s.ControlPositions[tcp]; !ok || s.isVirtualController(tcp) {
		c.Phase = centerNone // no longer the user's
		return
	}
	switch c.Phase {
	case centerStandby:
		prefix := "[" + s.keyUpCity() + ", " + s.keyUpCenterName() + ", |" + s.keyUpCenterName() + ", |]"
		if s.Rand.Float32() < 0.85 {
			s.keyUpCenterApproved(ac, tcp, ac.ADSBCallsign, prefix)
		} else {
			s.keyUpCenterUnable(ac, tcp, prefix)
		}
	case centerRadarContact:
		c.Phase = centerNone
		if fp := ac.FlightPlan; fp != nil && fp.HandoffController == "" && TCP(fp.TrackingController) == tcp {
			s.keyUpCoachHint(tcp, fmt.Sprintf("%s: %s said radar contact, so they take him: flash the handoff "+
				"and switch him to their frequency", ac.ADSBCallsign, s.keyUpCenterName()))
		}
	}
}

// keyUpCenterPointOut is center taking a point out made with STARS; it
// reports whether center keeps it (accepted is false when center refuses
// it, one in twenty). An APREQ waiting for the point out gets its answer.
func (s *Sim) keyUpCenterPointOut(fp *FlightPlan, po PointOut) (handled, accepted bool) {
	if !s.keyUpIsCenter(po.ToController) {
		return false, false
	}
	ac := s.keyUpAircraftForFP(fp)
	if ac != nil && ac.KeyUp.Center.Phase == centerWaitPointOut {
		if tcp := TCP(ac.ControllerFrequency); !s.isVirtualController(tcp) {
			s.keyUpCenterApproved(ac, tcp, ac.ADSBCallsign, "")
		}
		ac.KeyUp.Rubric.PointedOut = true
		return true, true
	}
	if s.Rand.Float32() < 0.05 {
		return true, false
	}
	if ac != nil {
		ac.KeyUp.Rubric.PointedOut = true
	}
	return true, true
}

// keyUpAircraftForFP is the aircraft with the flight plan fp.
func (s *Sim) keyUpAircraftForFP(fp *FlightPlan) *Aircraft {
	for _, ac := range util.SortedMap(s.Aircraft) {
		if ac.FlightPlan == fp || ac.FlightPlan != nil && ac.FlightPlan.ACID == fp.ACID {
			return ac
		}
	}
	return nil
}

// keyUpLandlineOnly reports whether a transmission was only said to center
// on the landline (the coach has nothing to check).
func keyUpLandlineOnly(executed []string) bool {
	return len(executed) > 0 && !slices.ContainsFunc(executed, func(c string) bool { return !strings.HasPrefix(c, "ZL") })
}
