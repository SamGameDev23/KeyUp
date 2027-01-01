// cmd/vice/keyup_update.go
// Copyright(c) KeyUp contributors, licensed under the GNU Public License, Version 3.
// SPDX: GPL-3.0-only

package main

// KeyUp: the updater (Sam, 1-1). When KeyUp starts it asks GitHub for the last
// release. If that is newer, a small window says so before the rest of KeyUp
// opens; one click downloads the update, installs it and starts KeyUp again.
// Only releases that were published count, not every build.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/pkg/browser"

	"github.com/mmp/vice/gui"
	"github.com/mmp/vice/log"
	"github.com/mmp/vice/platform"
	"github.com/mmp/vice/util"
)

// keyUpUpdater is the window about a release, and KeyUp's own window as it is
// to be after it.
type keyUpUpdater struct {
	release   *util.KeyUpRelease
	full      bool
	size, pos [2]int
	dir       string // where KeyUp is, if it can be updated from here
	busy      bool
	progress  atomic.Uint32 // thousandths
	done      chan keyUpDownload
	stop      context.CancelFunc
	err       string
}

type keyUpDownload struct {
	path string
	err  error
}

const (
	updateW = 480
	updateH = 300
)

// keyUpLookForUpdate returns the updater if there is a newer release, and has
// KeyUp start with a small window then. It waits a few seconds at most.
func keyUpLookForUpdate(config *Config, lg *log.Logger) *keyUpUpdater {
	if config.KeyUpNoUpdateCheck {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	r, err := util.KeyUpNewerRelease(ctx)
	if err != nil {
		lg.Infof("looking for an update: %v", err)
		return nil
	} else if r == nil {
		return nil
	}
	revision, _, _ := util.KeyUpBuild()
	if tag, from, _ := strings.Cut(config.KeyUpUpdated, " "); tag == r.TagName && from != revision {
		return nil // it was installed already
	}
	u := &keyUpUpdater{release: r, full: config.StartInFullScreen, size: config.InitialWindowSize, pos: config.InitialWindowPosition}
	u.dir = keyUpInstallDir()
	config.StartInFullScreen, config.InitialWindowSize = false, [2]int{updateW, updateH}
	return u
}

// keyUpInstallDir is the folder that KeyUp is in, or "" if the installer can
// do nothing with that: a build that has its resources elsewhere.
func keyUpInstallDir() string {
	exe, err := os.Executable()
	if err != nil || !keyUpCanInstall {
		return ""
	}
	dir := filepath.Dir(exe)
	if fi, err := os.Stat(filepath.Join(dir, "resources", "models")); err != nil || !fi.IsDir() {
		return ""
	}
	return dir
}

// run shows the window until one chooses. It reports whether KeyUp has to
// close, for the installer or because the window was closed.
func (u *keyUpUpdater) run(config *Config, p platform.Platform, lg *log.Logger) bool {
	restore := func() {
		config.StartInFullScreen, config.InitialWindowSize, config.InitialWindowPosition = u.full, u.size, u.pos
	}
	p.SetWindowTitle("KeyUp update")
	scale := p.KeyUpSmallWindow(updateW, updateH)
	for {
		p.ProcessEvents()
		p.NewFrame()
		imgui.NewFrame()
		later := u.draw(scale)
		p.RenderImgui()
		p.PostRender()

		select {
		case d := <-u.done:
			u.busy, u.done = false, nil
			if d.err == nil {
				restore()
				revision, _, _ := util.KeyUpBuild()
				config.KeyUpUpdated = u.release.TagName + " " + revision
				if err := config.Save(lg); err != nil {
					lg.Errorf("Error saving configuration file: %v", err)
				}
				if d.err = keyUpRunInstaller(d.path, u.dir); d.err == nil {
					return true
				}
			}
			lg.Errorf("update: %v", d.err)
			u.err = "That did not work. Check your connection and try again."
		default:
		}

		if p.ShouldStop() {
			if u.stop != nil {
				u.stop()
			}
			restore()
			return true
		}
		if later {
			restore()
			// Back to the window as it usually is.
			p.EnableFullScreen(u.full)
			return false
		}
	}
}

func (u *keyUpUpdater) download() {
	ctx, cancel := context.WithCancel(context.Background())
	u.busy, u.err, u.done, u.stop = true, "", make(chan keyUpDownload, 1), cancel
	u.progress.Store(0)
	done := u.done
	go func() {
		path, err := u.release.Download(ctx, filepath.Join(os.TempDir(), "KeyUp"), func(f float32) { u.progress.Store(uint32(f * 1000)) })
		done <- keyUpDownload{path, err}
	}()
}

// notes is what the release says is new, if somebody wrote that.
func (u *keyUpUpdater) notes() string {
	s := strings.TrimSpace(strings.ReplaceAll(u.release.Body, "\r", ""))
	if s == "" || strings.HasPrefix(s, "KeyUp-Setup.exe installs KeyUp.") {
		return ""
	}
	return strings.NewReplacer("**", "", "### ", "", "## ", "", "# ", "", "`", "").Replace(s)
}

// draw draws the window; it reports whether one goes on without the update.
func (u *keyUpUpdater) draw(s float32) (later bool) {
	vp := imgui.MainViewport()
	pos, size := vp.Pos(), vp.Size()
	keyUpPanel("##keyupupdate", pos, size, imgui.Vec4{X: 0.043, Y: 0.051, Z: 0.059, W: 1})
	defer keyUpEndPanel()
	at := func(x, y float32) { imgui.SetCursorPos(imgui.Vec2{X: x * s, Y: y * s}) }
	w, h := size.X/s, size.Y/s
	const in = 28

	at(in, 26)
	imgui.ImageWithBgV(*imgui.NewTextureRefTextureID(imgui.TextureID(ui.iconTextureID)), imgui.Vec2{X: 44 * s, Y: 44 * s},
		imgui.Vec2{}, imgui.Vec2{X: 1, Y: 1}, imgui.Vec4{}, imgui.Vec4{X: 1, Y: 1, Z: 1, W: 1})
	gui.PushFont(keyUpBoldFont(int(21*s + 0.5)))
	at(in+60, 26)
	imgui.Text("There is a new KeyUp")
	gui.PopFont()
	gui.PushFont(keyUpFont(int(14*s + 0.5)))
	defer gui.PopFont()
	at(in+60, 53)
	name := u.release.Name
	if name == "" {
		name = u.release.TagName
	}
	imgui.TextColored(keyUpMuted, name)

	at(in, 92)
	imgui.PushTextWrapPosV((w - in) * s)
	switch notes := u.notes(); {
	case u.err != "":
		imgui.TextColored(lobbyRed, u.err)
	case u.busy:
		imgui.Text("Downloading. KeyUp closes when it is ready, installs the\nupdate and starts again.")
	case u.dir == "":
		imgui.Text("This KeyUp can't update itself. You can get the new one from GitHub.")
	case notes != "":
		imgui.BeginChildStrV("##notes", imgui.Vec2{X: (w - 2*in) * s, Y: (h - 92 - 88) * s}, 0, 0)
		imgui.PushTextWrapPos()
		imgui.Text(notes)
		imgui.PopTextWrapPos()
		imgui.EndChild()
	default:
		imgui.Text("It is a small download. KeyUp installs it and starts again. Your settings and screens stay as they are.")
	}
	imgui.PopTextWrapPos()

	if u.busy {
		f := float32(u.progress.Load()) / 1000
		dl := imgui.WindowDrawList()
		p0 := imgui.Vec2{X: pos.X + in*s, Y: pos.Y + 156*s}
		p1 := imgui.Vec2{X: pos.X + (w-in)*s, Y: p0.Y + 8*s}
		dl.AddRectFilledV(p0, p1, imgui.ColorU32Vec4(imgui.Vec4{X: 1, Y: 1, Z: 1, W: 0.09}), 4*s, 0)
		if f > 0.01 {
			dl.AddRectFilledV(p0, imgui.Vec2{X: p0.X + (p1.X-p0.X)*f, Y: p1.Y}, imgui.ColorU32Vec4(keyUpAccent), 4*s, 0)
		}
	}

	y := h - 66
	imgui.BeginDisabledV(u.busy)
	at(in, y)
	label := "Update now"
	if u.dir == "" {
		label = "Open GitHub"
	} else if u.err != "" {
		label = "Try again"
	}
	if keyUpButton(label, keyUpPrimary, 150*s, 38*s) {
		if u.dir == "" {
			browser.OpenURL(u.release.Page)
			later = true
		} else {
			u.download()
		}
	}
	at(in+150+12, y)
	if keyUpButton("Not now", keyUpSecondary, 110*s, 38*s) {
		later = true
	}
	imgui.EndDisabled()
	return later && !u.busy
}
