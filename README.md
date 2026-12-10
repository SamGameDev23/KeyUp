KeyUp
=====

**KeyUp** is a voice-only ATC training tool for VATSIM controllers, to
practise on their own between mentor sessions. You work the traffic by
voice, with a workflow modelled on how CRC works on VATSIM and phraseology
following FAA JO 7110.65. A coach window points out what an instructor
would.

KeyUp is a modified version of **vice** by Matt Pharr and the vice
contributors (https://github.com/mmp/vice, https://pharr.org/vice). Like
vice it is licensed under the GNU General Public License, version 3 (see
LICENSE.txt). NOTICE.md lists everything KeyUp changes.

> **Status: early development (pre-1.0).** KeyUp is made for **Nashville
> TRACON (BNA), ZME Memphis ARTCC** only. vice's other facilities are not
> adapted and are hidden in the scenario selection (Settings: "Show
> unsupported scenarios"). Memphis TRACON and ZME center are planned.

KeyUp is not affiliated with or endorsed by vice, VATSIM, vNAS or CRC.
Features that work the way CRC does were built from CRC's public
documentation (https://docs.virtualnas.net/crc) and from using it; KeyUp
contains no CRC code, files or images.

## What you can practise (BNA)

- **IFR departures from airports without a tower**: clearance by voice
  (clearance limit, route, altitude, frequency, squawk, hold for release),
  release with a void time and a heading, radar identification and
  sending them on their way. Pilots ask for what you left out.
- **Releases for Smyrna and John Tune tower** over a landline with its own
  push-to-talk key.
- **IFR arrivals to airports without a tower**: advisory frequency, IFR
  cancellation, one in, one out.
- **Pop-up IFR** and **VFR flight following**, with the terrain and
  obstruction clearance question below the MVA.
- **Coach**: hints in a window of its own (CRAFT, void time, altitude
  verification, facility name, vector purpose, MVA, handoffs, radar
  service terminated, ...).
- Traffic presets: "OTS realistic" and "Satellite training".

## Keys and commands

| | |
|---|---|
| Ctrl+T | Top-down mode (ground targets at satellites in their call) |
| Ctrl+click on a target | Flight plan window |
| Ctrl+Shift+click on a target | Start a track |
| Ctrl+F8 | Show/hide the DCB |
| Ctrl+F9 | Range ring spacing |
| `.ff FIX`, `.marker FIX`, `.markers FIX FIX ...` | Toggle a marker at a fix, NAVAID or airport |
| `.nomarkers` | Remove all markers |
| `.find FIX` | Show a fix, NAVAID or airport blinking for a few seconds |
| Landline push-to-talk | Set in Settings, next to the radio push-to-talk |

## Installing

KeyUp is built by GitHub Actions ("KeyUp Windows build"): download the
`keyup-app` artifact of the latest run and unzip it. The BNA scenario
comes as an overlay for now; set its folder as the resources overlay.

## Credits

- vice: Matt Pharr and the vice contributors (GPL-3.0); the credits for the
  libraries and data vice builds on are in CREDITS.txt.
- CRC / vNAS: the model for the flight plan window, top-down mode, scope
  markers and key bindings.
- KeyUp: SamGameDev23.

---

vice
====

![vice icon](https://github.com/mmp/vice/blob/master/cmd/vice/icons/generic/vice-icon-256.png?raw=true)

*A fun folly writing an ATC simulator*. See the [vice
website](https://pharr.org/vice) for more information and documentation
about how to use vice.

[<img src="https://flathub.org/api/badge?locale=en">](https://flathub.org/en/apps/io.github.mmp.Vice)

[<img src="https://github.com/mmp/vice/actions/workflows/ci.yml/badge.svg">](https://github.com/mmp/vice/actions/workflows/ci.yml)

# Building vice

To build *vice* from scratch:
- First make sure that you have a recent *go* compiler installed: ([go compiler downloads](https://go.dev/dl/))
- Make sure that you have [git lfs](https://git-lfs.com) installed and run `git lfs install`
- Clone the *vice* repository to a folder on your computer. Note that you must use the `--recursive` flag so that you also check out submodules that *vice* requires:
```bash
$ git clone --recursive https://github.com/mmp/vice.git
```

If you accidentally clone *vice* without using ``--recursive`` (or to update the source tree after a new submodule has been added, 
run `git submodule update --init --recursive`.

## Windows

To build *vice*, you must also have the *mingw64* compiler installed.  Make sure
that your `PATH` environment variable includes the *mingw64* `bin` directory.

Next, make sure that [SDL](https://www.libsdl.org) is installed on your
system. You may build it from source, though installing prebuilt binaries
is easier.  You can download [prebuilt binaries](https://github.com/libsdl-org/SDL/releases/download/release-2.24.0/SDL2-devel-2.24.0-mingw.zip)
from the [libsdl releases page](https://github.com/libsdl-org/SDL/releases/tag/release-2.24.0).
  
You will then need to set the following environment variables, with **INSTALL**
in the following replaced with the directory where you installed `SDL2-devel`:
  * `CGO_CFLAGS`: `'-I INSTALL/SDL2-2.24.0/x86_64-w64-mingw32/include'`
  * `CGO_CPPFLAGS`: `'-I INSTALL/SDL2-2.24.0/x86_64-w64-mingw32/include'`
  * `CGO_LDFLAGS`: `'-L INSTALL/SDL2-2.24.0/x86_64-w64-mingw32/lib'`

To build *vice*, run the command `./build.bat` from a command shell in the repository directory.

## Mac OSX

If you have [homebrew](https://brew.sh) installed, running `brew
install sdl2` will install SDL2. Otherwise, consult your package manager
documentation or install [SDL](https://www.libsdl.org) from source.

From a command shell in the repository directory, run `./build.sh` to build a *vice* executable.

## Linux

On Ubuntu, `sudo apt install xorg-dev libsdl2-dev` will install the necessary libraries.
Then, from a command shell in the repository directory, run `./build.sh` to
build a *vice* executable.

### Vulkan
For better speech to text performance, you can compile vice with vulkan support if you have a vulkan compatible gpu.
On Ubuntu, in addition to the above dependencies, install `libvulkan-dev` and then run `./build.sh --vulkan`.

## Docker

Docker can be used to build a binary without installing build time dependencies. To build via docker run `make docker`.
Vice will be compiled in a container and then the resulting binary will be copied to your local machine.

## Release Builds

For *vice* releases, there are a few more steps in the build process so
that the executable has an icon and that OSX builds are universal binaries
that run on both Intel and Apple CPUs.  See the scripts in the
[osx](https://github.com/mmp/vice/tree/master/osx) and
[windows](https://github.com/mmp/vice/tree/master/windows) directories for
details.  See also the [github workflow for the Windows
build](https://github.com/mmp/vice/blob/master/.github/workflows/ci-windows.yml)
for details about how the Windows *vice* installer is created.
