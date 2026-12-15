// cmd/vice/keyup_music.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// The menu music (Sam, 14-12): calm music on KeyUp's own screens (home,
// New simulation, the debrief), the tracks in a shuffled order, one
// fading over into the next. When a session starts it fades out calmly;
// on the pause screen it comes back after a few seconds, softly, and
// fades out again when the session goes on. The tracks are in
// resources/music, all made as loud as each other (about -21 LUFS, one
// channel, 44.1 kHz); their credits are in resources/music/CREDITS.md and
// NOTICE.md, and the one playing is named on the home screen.

import (
	"io/fs"
	gomath "math"
	"sync"
	"time"

	"github.com/mmp/vice/client"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform/audio"
	"github.com/mmp/vice/rand"
	"github.com/mmp/vice/util"

	"github.com/tosone/minimp3"
)

type keyUpTrack struct {
	file, title, artist, source string // artist and source may be empty
}

var keyUpTracks = []keyUpTrack{
	{"light-between-us.mp3", "Light Between Us", "Abstract Aprils", "Uppbeat"},
	{"bap.mp3", "Bap", "Walz", "Uppbeat"},
	{"golden-skies.mp3", "Golden Skies", "Pryces", "Uppbeat"},
	{"tranquil-breeze.mp3", "Tranquil Breeze", "Oleksii Holubiev", "Pixabay"},
	{"chillwave-driving.mp3", "Chillwave Driving", "", ""}, // came without a credit
}

// How loud, as a gain on the tracks: on the home screens at the default
// volume setting, and on the pause screen as a part of that; and how long
// the fades take (from nothing to the home level; the gain goes as the
// square of a level that moves evenly, so that it starts and ends
// softly).
const (
	keyUpMusicHome       = 0.8
	keyUpMusicPausePart  = 0.4
	keyUpMusicFadeIn     = 3 * time.Second
	keyUpMusicFadeOut    = 3 * time.Second
	keyUpMusicPauseFade  = 10 * time.Second
	keyUpMusicPauseDelay = 4 * time.Second
	keyUpMusicCrossfade  = 6 * time.Second
	keyUpMusicAhead      = audio.SampleRate / 4 // queued ahead
)

// keyUpMusicSink is what the audio engine offers for the music
// (platform/sdl2/audio.go).
type keyUpMusicSink interface {
	AppendMusicPCM(pcm []int16)
	QueuedMusicSamples() int
}

var keyUpMusic struct {
	mu   sync.Mutex
	sink keyUpMusicSink
	lg   *log.Logger

	// Set by the UI.
	target   float32       // the gain to go to
	fadeTime time.Duration // from nothing to keyUpMusicHome
	pausedAt time.Time     // when the pause screen came up, or zero

	// The feeder's.
	level    float32 // sqrt of the gain now
	order    []int
	cur      *keyUpMusicTrack
	next     *keyUpMusicTrack
	loading  bool
	failed   int // tracks that could not be read; it gives up after a few
	nowTrack int // the track named on screen
	nowSince time.Time
}

type keyUpMusicTrack struct {
	index int
	pcm   []int16
	pos   int
}

// keyUpMusicStart starts the music, if the audio engine can play it.
func keyUpMusicStart(snd audio.Engine, lg *log.Logger) {
	sink, ok := snd.(keyUpMusicSink)
	if !ok {
		return
	}
	m := &keyUpMusic
	m.mu.Lock()
	m.sink, m.lg = sink, lg
	m.target, m.fadeTime = keyUpMusicHome, keyUpMusicFadeIn
	m.nowTrack = -1
	m.mu.Unlock()
	go keyUpMusicFeed()
}

// The volume settings (Settings > Audio), 0 to 100; at the defaults the
// music is as loud as it was made to be.
const (
	keyUpMenuMusicDefault    = 80
	keyUpSessionMusicDefault = 35
)

// keyUpMusicGain is the gain for a volume setting: the default is the home
// level, 100 is about 2 dB above it, and it goes as the square of the
// setting below that, so that half way is much softer.
func keyUpMusicGain(volume int32) float32 {
	v := float32(max(0, min(100, volume))) / keyUpMenuMusicDefault
	return keyUpMusicHome * v * v
}

// keyUpMusicUpdate sets where the music is to go, each frame: up on
// KeyUp's own screens, down in a session (or, if the user wants music
// while controlling, to that volume), softly up on the pause screen after
// a few seconds.
func keyUpMusicUpdate(c *client.ControlClient, config *Config) {
	if !config.KeyUpMusicDefaults {
		config.KeyUpMenuMusicVolume = keyUpMenuMusicDefault
		config.KeyUpSessionMusicVolume = keyUpSessionMusicDefault
		config.KeyUpMusicDefaults = true
	}
	menu := keyUpMusicGain(config.KeyUpMenuMusicVolume)
	session := float32(0)
	if config.KeyUpMusicWhileControlling {
		session = keyUpMusicGain(config.KeyUpSessionMusicVolume)
	}

	m := &keyUpMusic
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case c == nil:
		m.pausedAt = time.Time{}
		m.target, m.fadeTime = menu, keyUpMusicFadeIn
	case c.Connected() && c.State.Paused:
		if m.pausedAt.IsZero() {
			m.pausedAt = time.Now()
		}
		if pause := max(session, menu*keyUpMusicPausePart); time.Since(m.pausedAt) > keyUpMusicPauseDelay {
			m.target, m.fadeTime = pause, keyUpMusicPauseFade
		} else if session > 0 {
			m.target = session // as before the pause until then
		}
	default:
		m.pausedAt = time.Time{}
		m.target, m.fadeTime = session, keyUpMusicFadeOut
	}
}

// keyUpMusicNowPlaying returns the credit of the track playing and how far
// it has faded in or out (0 to 1) for showing it, or "" when none plays.
func keyUpMusicNowPlaying() (string, float32) {
	m := &keyUpMusic
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nowTrack < 0 || m.nowTrack >= len(keyUpTracks) {
		return "", 0
	}
	t := keyUpTracks[m.nowTrack]
	// In over a second when it changes; out with the music.
	alpha := min(float32(time.Since(m.nowSince).Seconds()), 1)
	if m.level == 0 {
		alpha = 0
	}
	credit := "Music: " + t.title
	if t.artist != "" {
		credit += " · " + t.artist
	}
	if t.source != "" {
		credit += " · " + t.source
	}
	return credit, alpha
}

// keyUpMusicFeed keeps the audio engine's music queue a little ahead,
// for as long as KeyUp runs.
func keyUpMusicFeed() {
	const chunk = 2048
	buf := make([]int16, chunk)
	for {
		time.Sleep(30 * time.Millisecond)
		m := &keyUpMusic
		q := m.sink.QueuedMusicSamples()
		if q < 0 {
			continue // no audio device
		}
		for q < keyUpMusicAhead {
			m.mu.Lock()
			ok := keyUpMusicFill(buf)
			m.mu.Unlock()
			if !ok {
				break
			}
			m.sink.AppendMusicPCM(buf)
			q += len(buf)
		}
	}
}

// keyUpMusicFill makes the next samples of the music, with the fades; it
// returns false when there is nothing to play (silent, or the first track
// is still loading). m.mu is held.
func keyUpMusicFill(buf []int16) bool {
	m := &keyUpMusic
	if m.level == 0 && m.target == 0 {
		return false // silent: the track waits where it is
	}
	if m.cur == nil {
		if m.failed > 2*len(keyUpTracks) {
			return false
		}
		if !m.loading {
			keyUpMusicLoadNext()
		}
		if m.next == nil {
			return false
		}
		m.cur, m.next = m.next, nil
		m.nowTrack, m.nowSince = m.cur.index, time.Now()
	}

	cross := int(keyUpMusicCrossfade.Seconds() * audio.SampleRate)
	goal := float32(gomath.Sqrt(float64(m.target)))
	step := float32(gomath.Sqrt(keyUpMusicHome)) / float32(m.fadeTime.Seconds()*audio.SampleRate)
	for i := range buf {
		if m.level < goal {
			m.level = min(goal, m.level+step)
		} else if m.level > goal {
			m.level = max(goal, m.level-step)
		}

		left := len(m.cur.pcm) - m.cur.pos
		if left <= cross*3 && m.next == nil && !m.loading {
			keyUpMusicLoadNext() // ahead, so that it is there for the fade
		}
		var v float32
		if left <= cross && m.next != nil {
			// Over into the next one: an equal-power crossfade.
			t := float32(cross-left) / float32(cross)
			a := float32(gomath.Cos(float64(t) * gomath.Pi / 2))
			b := float32(gomath.Sin(float64(t) * gomath.Pi / 2))
			v = a*float32(m.cur.pcm[m.cur.pos]) + b*float32(m.next.pcm[m.next.pos])
			m.next.pos++
			if t >= 0.5 && m.nowTrack != m.next.index {
				m.nowTrack, m.nowSince = m.next.index, time.Now()
			}
		} else {
			v = float32(m.cur.pcm[m.cur.pos])
		}
		m.cur.pos++
		if m.cur.pos >= len(m.cur.pcm) {
			if m.next == nil {
				// The next one is not there yet: start this one over.
				m.cur.pos = 0
			} else {
				m.cur, m.next = m.next, nil
				m.nowTrack = m.cur.index
			}
		}
		buf[i] = int16(max(-32768, min(32767, v*m.level*m.level)))
	}
	return true
}

// keyUpMusicLoadNext decodes the next track in the order, in the
// background, into m.next. m.mu is held.
func keyUpMusicLoadNext() {
	m := &keyUpMusic
	if len(m.order) == 0 {
		// A new shuffled order, not starting with the one just played.
		last := -1
		if m.cur != nil {
			last = m.cur.index
		}
		r := rand.Make()
		for {
			m.order = make([]int, len(keyUpTracks))
			for i := range m.order {
				m.order[i] = i
			}
			for i := len(m.order) - 1; i > 0; i-- { // shuffle
				j := r.Intn(i + 1)
				m.order[i], m.order[j] = m.order[j], m.order[i]
			}
			if len(m.order) < 2 || m.order[0] != last {
				break
			}
		}
	}
	index := m.order[0]
	m.order = m.order[1:]
	m.loading = true
	go func() {
		pcm := keyUpMusicDecode(index)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.loading = false
		if len(pcm) > 0 {
			m.next = &keyUpMusicTrack{index: index, pcm: pcm}
		} else {
			m.failed++
		}
	}()
}

// keyUpMusicDecode reads and decodes a track; nil if it can't.
func keyUpMusicDecode(index int) []int16 {
	lg := keyUpMusic.lg
	b, err := fs.ReadFile(util.GetResourcesFS(), "music/"+keyUpTracks[index].file)
	if err != nil {
		lg.Warnf("menu music: %v", err)
		return nil
	}
	dec, pcm, err := minimp3.DecodeFull(b)
	if err != nil || dec.Channels != 1 || dec.SampleRate != audio.SampleRate {
		lg.Warnf("menu music %s: can't play it (%v)", keyUpTracks[index].file, err)
		return nil
	}
	out := make([]int16, len(pcm)/2)
	for i := range out {
		out[i] = int16(pcm[2*i]) | int16(pcm[2*i+1])<<8
	}
	return out
}
