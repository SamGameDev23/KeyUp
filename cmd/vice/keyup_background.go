// cmd/vice/keyup_background.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The live background of KeyUp's home screen, debrief and New simulation
// window (Sam, 14-12): a real STARS scope, dimmed, of a sim that the sim
// works itself (sim/keyup_autocontrol.go), moving from place to place in
// ZME. Each scene is one of BNA (maps 1, 2 or 3), Memphis (north or south)
// and Huntsville (north or south), never the same facility twice in a row,
// seen either whole (the TRACON) or as the final box, picked at random each
// time, but always with at least four aircraft in sight (Sam, 15-12): the
// final box (of the busiest final) only when it has four, and a scene that
// stays below four for ten seconds ends early. After a minute or so the
// next one fades in. The next scene is made while the current one shows,
// and run fifteen minutes ahead first so that there is traffic when it
// appears. Traffic only to and from the main airport; no sound, no input,
// no alerts, no weather.

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	av "github.com/mmp/vice/aviation"
	"github.com/mmp/vice/client"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/math"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/renderer"
	"github.com/mmp/vice/scope"
	"github.com/mmp/vice/server"
	"github.com/mmp/vice/sim"
	"github.com/mmp/vice/stars"

	"github.com/AllenDang/cimgui-go/imgui"
)

// keyUpBgScene is a sim the background can show.
type keyUpBgScene struct {
	facility, scenario string
	airport            string // its main airport
	label              string // shown at the bottom right
}

// keyUpBgFacilities are the scenes, by facility.
var keyUpBgFacilities = [][]keyUpBgScene{
	{
		{"BNA", "KBNA North 2L-2R", "KBNA", "BNA TRACON · 2L-2R"},
		{"BNA", "KBNA South", "KBNA", "BNA TRACON · 20L-20R"},
		{"BNA", "KBNA North 2C-2R", "KBNA", "BNA TRACON · 2C-2R"},
	},
	{
		{"M03", "M03 MEM North+9 Sats North", "KMEM", "MEMPHIS TRACON · NORTH"},
		{"M03", "M03 MEM South+27 Sats South", "KMEM", "MEMPHIS TRACON · SOUTH"},
	},
	{
		{"HSV", "NORTH", "KHSV", "HUNTSVILLE TRACON · NORTH"},
		{"HSV", "SOUTH", "KHSV", "HUNTSVILLE TRACON · SOUTH"},
	},
}

// The views of a scene: the whole TRACON, and the final box, how far out
// on a final it is centered and its range.
const (
	keyUpBgTraconRange = 30
	keyUpBgFinalOut    = 7
	keyUpBgFinalRange  = 12
	keyUpBgMinInSight  = 3 // aircraft (Sam, 15-12: fewer, but flying well)
	keyUpBgViewTime    = 45 * time.Second
)

const (
	keyUpBgFastForward = 60 // times 15 seconds: fifteen minutes of traffic first
	keyUpBgFade        = 0.7
)

// keyUpBgSim is one scene's sim, while it is made and while it shows.
type keyUpBgSim struct {
	scene    keyUpBgScene
	facility string // for MakeNewSimConfiguration
	cfg      *NewSimConfiguration
	asked    time.Time
	result   chan keyUpBgResult
	client   *client.ControlClient
	startAt  sim.Time
	failed   bool
}

type keyUpBgResult struct {
	client *client.ControlClient
	err    error
}

var keyUpBg struct {
	cur, next *keyUpBgSim
	scope     *stars.Scope
	plat      *keyUpMutedPlatform
	lastFac   int
	viewEnd   time.Time
	// view is where the scope looks and how far; fewSince is since when
	// fewer than keyUpBgMinInSight aircraft are in it (zero if not).
	viewCenter math.Point2LL
	viewRange  float32
	fewSince   time.Time
	// fade is how dark the background is drawn over, 1 = black; it goes
	// to fadeTo, and when it gets to 1, then is done.
	fade, fadeTo float32
	then         func()
	stopped      bool
	retryAt      time.Time
}

// keyUpMutedPlatform is the platform for the background: everything but
// sound.
type keyUpMutedPlatform struct {
	platform.Platform
}

func (keyUpMutedPlatform) PlayAudioOnce(int)            {}
func (keyUpMutedPlatform) StartPlayAudioContinuous(int) {}
func (keyUpMutedPlatform) StopPlayAudio(int)            {}
func (keyUpMutedPlatform) SetAudioVolume(int)           {}
func (keyUpMutedPlatform) AppendSpeechPCM([]int16)      {}
func (keyUpMutedPlatform) StopSpeech()                  {}
func (keyUpMutedPlatform) SetSpeechGarbled(bool)        {}
func (keyUpMutedPlatform) IsPlayingSpeech() bool        { return false }
func (keyUpMutedPlatform) TryEnqueueSpeechPCM([]int16, func()) error {
	return nil
}

// keyUpBackgroundUpdate runs the background while no sim of the user's is
// running, and stops it when one is.
func keyUpBackgroundUpdate(mgr *client.ConnectionManager, userClient *client.ControlClient, p platform.Platform,
	r renderer.Renderer, lg *log.Logger) {
	bg := &keyUpBg
	if userClient != nil {
		keyUpBackgroundStop()
		return
	}
	if mgr == nil || mgr.LocalServer == nil {
		return
	}
	bg.stopped = false
	if bg.plat == nil {
		bg.plat = &keyUpMutedPlatform{Platform: p}
	}
	if bg.scope == nil {
		bg.scope = stars.NewScope()
		bg.scope.Activate(r, bg.plat, lg)
	}

	// The fade.
	step := imgui.CurrentIO().DeltaTime() / float32(keyUpBgFade)
	if bg.fade < bg.fadeTo {
		bg.fade = min(bg.fadeTo, bg.fade+step)
	} else if bg.fade > bg.fadeTo {
		bg.fade = max(bg.fadeTo, bg.fade-step)
	}
	if bg.fade >= 1 && bg.then != nil {
		then := bg.then
		bg.then = nil
		then()
	}

	// The scene being made (after one failed, the next waits a little).
	if bg.next == nil && time.Now().After(bg.retryAt) {
		bg.next = keyUpBgNewSim(lg)
	}
	if bg.next != nil {
		keyUpBgPrepare(mgr, bg.next, lg)
		if bg.next.failed {
			bg.next = nil
			bg.retryAt = time.Now().Add(5 * time.Second)
		}
	}

	// The scene shown.
	if bg.cur != nil {
		bg.cur.client.GetUpdates(bg.plat, func(error) {})
	}
	now := time.Now()
	switch {
	case bg.cur == nil && bg.next != nil && keyUpBgReady(bg.next):
		bg.fade, bg.fadeTo = 1, 1
		keyUpBgShow(bg.next, lg)
		bg.next = nil
	case bg.cur != nil && bg.then == nil && (now.After(bg.viewEnd) || keyUpBgTooFew(now)) &&
		bg.next != nil && keyUpBgReady(bg.next):
		bg.fadeTo = 1
		next := bg.next
		bg.next = nil
		bg.then = func() {
			keyUpBgDisconnect(bg.cur)
			keyUpBgShow(next, lg)
		}
	}
}

// keyUpBackgroundShowing reports whether the background has a scope to
// draw.
func keyUpBackgroundShowing() bool {
	return keyUpBg.cur != nil && keyUpBg.cur.client != nil && keyUpBg.scope != nil && !keyUpBg.stopped
}

// keyUpBackgroundDraw draws the background's scope.
func keyUpBackgroundDraw(r renderer.Renderer, lg *log.Logger) renderer.Stats {
	bg := &keyUpBg
	events := bg.cur.client.DrainEvents()
	return scope.KeyUpDrawBackground(bg.scope, bg.plat, r, bg.cur.client, events, lg)
}

// keyUpBackgroundLabel is where the background looks, for the bottom of
// the home screen.
func keyUpBackgroundLabel() string {
	if !keyUpBackgroundShowing() {
		return ""
	}
	return keyUpBg.cur.scene.label
}

// keyUpBackgroundFade is how dark the background is to be drawn over
// while it changes scene, 0 to 1.
func keyUpBackgroundFade() float32 {
	if !keyUpBackgroundShowing() {
		return 0
	}
	return keyUpBg.fade
}

// keyUpBackgroundStop ends the background's sims (a sim of the user's
// starts).
func keyUpBackgroundStop() {
	bg := &keyUpBg
	if bg.stopped {
		return
	}
	keyUpBgDisconnect(bg.cur)
	keyUpBgDisconnect(bg.next)
	bg.cur, bg.next, bg.then = nil, nil, nil
	bg.fade, bg.fadeTo = 1, 1
	bg.stopped = true
}

// keyUpBgNewSim picks the next scene: another facility than the last.
func keyUpBgNewSim(lg *log.Logger) *keyUpBgSim {
	r := rand.Make()
	fac := keyUpBg.lastFac
	for fac == keyUpBg.lastFac {
		fac = r.Intn(len(keyUpBgFacilities))
	}
	keyUpBg.lastFac = fac
	scenes := keyUpBgFacilities[fac]
	sc := scenes[r.Intn(len(scenes))]
	return &keyUpBgSim{scene: sc, facility: "BNA"}
}

// keyUpBgPrepare moves a scene that is being made along: its weather and
// start time, the sim, then ten minutes of traffic.
func keyUpBgPrepare(mgr *client.ConnectionManager, s *keyUpBgSim, lg *log.Logger) {
	switch {
	case s.cfg == nil:
		s.cfg = MakeNewSimConfiguration(mgr, &s.facility, lg)
		s.cfg.keyUpAllFacilities = true
		s.cfg.SetScenarioByName(s.scene.facility, s.scene.scenario)
		if s.cfg.Facility != s.scene.facility || s.cfg.ScenarioName != s.scene.scenario {
			s.failed = true
			return
		}
		s.asked = time.Now()

	case s.result == nil && s.client == nil:
		// Wait for a start time that fits the scenario's weather.
		s.cfg.mu.Lock(s.cfg.lg)
		start := s.cfg.StartTime
		failed := s.cfg.fetchMETARError != nil
		s.cfg.mu.Unlock(s.cfg.lg)
		if failed || (start.IsZero() && time.Since(s.asked) > 20*time.Second) {
			s.failed = true
			return
		}
		if start.IsZero() {
			return
		}
		req, err := keyUpBgRequest(s.cfg)
		if err != nil {
			lg.Warnf("background %s: %v", s.scene.scenario, err)
			s.failed = true
			return
		}
		s.result = make(chan keyUpBgResult, 1)
		go func() {
			c, err := mgr.KeyUpBackgroundSim(req, lg)
			s.result <- keyUpBgResult{c, err}
		}()

	case s.client == nil:
		select {
		case res := <-s.result:
			if res.err != nil {
				lg.Warnf("background %s: %v", s.scene.scenario, res.err)
				s.failed = true
				return
			}
			s.client = res.client
			s.startAt = s.client.State.SimTime
			for range keyUpBgFastForward {
				s.client.FastForward()
			}
		default:
		}

	default:
		// Running ahead; keep its state coming in.
		s.client.GetUpdates(keyUpBg.plat, func(error) {})
		s.client.DrainEvents()
	}
}

// keyUpBgReady reports whether a scene has run its ten minutes ahead.
func keyUpBgReady(s *keyUpBgSim) bool {
	return s.client != nil && s.client.State.SimTime.Sub(s.startAt) >= time.Duration(keyUpBgFastForward-4)*15*time.Second
}

// keyUpBgRequest is the new-sim request for a background scene: the
// scenario with calm traffic that the sim works itself.
func keyUpBgRequest(cfg *NewSimConfiguration) (req server.NewSimRequest, err error) {
	req = cfg.NewSimRequest
	spec := *cfg.ScenarioSpec
	// The launch configuration is changed, so it is copied (its maps are
	// the scenario catalog's).
	b, err := json.Marshal(spec.LaunchConfig)
	if err != nil {
		return req, err
	}
	var lc sim.LaunchConfig
	if err := json.Unmarshal(b, &lc); err != nil {
		return req, err
	}
	lc.TrafficSource = sim.TrafficSourceScenario
	sim.KeyUpBackgroundTraffic(&lc, 20, 12) // (Sam, 15-12: no queues at 4000)
	spec.LaunchConfig = lc
	req.ScenarioSpec = &spec
	req.Initials = "KU"
	req.NewSimName = fmt.Sprintf("keyup-background-%d", time.Now().UnixNano())
	return req, nil
}

// keyUpBgShow puts a scene on the scope and fades it in.
func keyUpBgShow(s *keyUpBgSim, lg *log.Logger) {
	bg := &keyUpBg
	bg.cur = s
	bg.scope.ResetSim(s.client, bg.plat, lg)
	keyUpBgSetView(s)
}

// keyUpBgSetView looks at a scene and fades it in: from the final box of
// its busiest final, half the time, if that has enough aircraft in it, else
// at the whole TRACON.
func keyUpBgSetView(s *keyUpBgSim) {
	bg := &keyUpBg
	center, rng := keyUpBgAirport(s), float32(keyUpBgTraconRange)
	if rand.Make().Intn(2) == 0 {
		best := 0
		for _, c := range keyUpBgFinals(s) {
			if n := keyUpBgInSight(s, c, keyUpBgFinalRange); n > best {
				center, best = c, n
			}
		}
		if best >= keyUpBgMinInSight {
			rng = keyUpBgFinalRange
		} else {
			center = keyUpBgAirport(s)
		}
	}
	bg.viewCenter, bg.viewRange, bg.fewSince = center, rng, time.Time{}
	bg.scope.KeyUpBackgroundView(s.client.State.ControllerDefaultVideoMaps, center, rng)
	bg.viewEnd = time.Now().Add(keyUpBgViewTime)
	bg.fadeTo = 0
}

// keyUpBgTooFew reports whether the scene shown has had fewer than
// keyUpBgMinInSight aircraft in sight for ten seconds.
func keyUpBgTooFew(now time.Time) bool {
	bg := &keyUpBg
	if bg.cur == nil || bg.cur.client == nil || bg.fade > 0 {
		return false
	}
	if keyUpBgInSight(bg.cur, bg.viewCenter, bg.viewRange) >= keyUpBgMinInSight {
		bg.fewSince = time.Time{}
		return false
	}
	if bg.fewSince.IsZero() {
		bg.fewSince = now
	}
	return now.Sub(bg.fewSince) > 10*time.Second
}

// keyUpBgInSight counts the aircraft in the air within rng nm of center.
func keyUpBgInSight(s *keyUpBgSim, center math.Point2LL, rng float32) int {
	st := &s.client.State
	n := 0
	for _, trk := range st.Tracks {
		if trk.IsUnsupportedDB() || trk.TrueAltitude < trk.ArrivalAirportElevation+300 &&
			trk.TrueAltitude < trk.DepartureAirportElevation+300 {
			continue
		}
		if math.NMDistance2LL(trk.Location, center) < rng {
			n++
		}
	}
	return n
}

// keyUpBgAirport is the scene's main airport.
func keyUpBgAirport(s *keyUpBgSim) math.Point2LL {
	st := &s.client.State
	if ap, ok := st.Airports[av.ICAOAirportCode(s.scene.airport)]; ok {
		return ap.Location
	}
	return st.Center
}

// keyUpBgFinals are the centers of the final boxes of the scene's main
// airport: a point keyUpBgFinalOut nm out on the final of each runway it
// lands on.
func keyUpBgFinals(s *keyUpBgSim) []math.Point2LL {
	st := &s.client.State
	ap, ok := st.Airports[av.ICAOAirportCode(s.scene.airport)]
	if !ok {
		return nil
	}
	var centers []math.Point2LL
	for _, ar := range st.ArrivalRunways {
		if string(ar.Airport) != s.scene.airport {
			continue
		}
		num := strings.TrimRightFunc(string(ar.Runway.Base()), func(r rune) bool { return !unicode.IsDigit(r) })
		n, err := strconv.Atoi(num)
		if err != nil {
			continue
		}
		// Runway 20 lands toward 200, so the final lies toward 020 (near
		// enough; the few degrees of variation don't matter here).
		final := math.TrueHeading(float32((n*10 + 180) % 360))
		centers = append(centers, math.Offset2LL(ap.Location, final, keyUpBgFinalOut))
	}
	return centers
}

// keyUpBgDisconnect ends a scene's sim, without waiting for it.
func keyUpBgDisconnect(s *keyUpBgSim) {
	switch {
	case s == nil:
	case s.client != nil:
		c := s.client
		go c.Disconnect()
	case s.result != nil:
		// Still being made: end it once it is there.
		ch := s.result
		go func() {
			if res := <-ch; res.client != nil {
				res.client.Disconnect()
			}
		}()
	}
}
