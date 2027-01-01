<p align="center">
  <img src="platform/glfw/keyup-icon-256.png" width="120" alt="KeyUp">
</p>

<h1 align="center">KeyUp</h1>

<p align="center">
  An ATC trainer for VATSIM controllers. You work the traffic by voice, from ground to TRACON.
</p>

<p align="center">
  <a href="https://github.com/SamGameDev23/KeyUp/releases"><b>Download</b></a> &nbsp;·&nbsp;
  <a href="#first-session">First session</a> &nbsp;·&nbsp;
  <a href="#playing-together">Playing together</a> &nbsp;·&nbsp;
  <a href="#keys">Keys</a>
</p>

![The home screen of KeyUp](docs/images/home.png)

KeyUp is for practising on your own between sessions with a mentor. The pilots
listen and read back, the displays work the way CRC's do, and a coach points
out what an instructor would, with phraseology from FAA JO 7110.65.

> **Early development (pre-1.0).** KeyUp is made for two facilities of ZME:
> **Nashville (BNA)** and **Memphis (M03 and MEM)**. ZME center is planned.
> Things will change, and some will not work right yet.

## What you can work

| | Nashville | Memphis |
|---|---|---|
| **Ground** | KBNA | KMEM |
| **Tower** | KBNA | KMEM |
| **Tower and ground** together | yes | yes |
| **Finals** | yes | yes |
| **TRACON**, all of it or the satellites only | yes | yes |
| **TRACON and the tower cab** together | yes | yes |

Each of them in both flows. The computer works the positions that you don't
take.

- **On the ground:** pushbacks with a direction, taxi routes, crossings with
  Local over the landline, give way and follow.
- **In the tower:** sequencing, line up and wait, wake turbulence, VFR traffic
  and pattern work, go-arounds.
- **In the TRACON:** vectors and approaches, releases for the satellites,
  pop-up IFR, flight following, and arrivals to airports without a tower.
- **The coach** writes down what you missed while you work, and the debrief
  puts it together at the end.

<!-- SCREENSHOT docs/images/tower.png: KMEM Tower with ASDE-X, STARS and the tower cab -->
<!-- SCREENSHOT docs/images/tracon.png: a busy final, with the messages and the coach -->

## Installing

For Windows 10 and 11. You need a microphone.

1. Download **KeyUp-Setup.exe** from
   [Releases](https://github.com/SamGameDev23/KeyUp/releases) and run it. It
   has everything in it, so it is a large file.
2. Windows may warn about an unknown publisher: choose **More info**, then
   **Run anyway**.
3. Start KeyUp from the desktop or the Start menu.

**Updating:** when there is a new release, KeyUp says so when it starts and
installs it with one click. You can also run **KeyUp-Update.exe** yourself and
choose the folder that KeyUp is in. Your settings stay as they are.

## First session

1. In **Settings**, set a push-to-talk key and choose your microphone. The
   same page shows what KeyUp heard of you, and what it made of it.
2. Choose **New simulation**, a facility and a scenario, and then the traffic.
   Start with *Easy* or *Medium*.
3. The first time at a place you set up your screens: see
   [Your screens](#your-screens).
4. Hold the push-to-talk key and talk as you would on the network:

   > *"Delta twenty-six seventy-nine, Memphis Tower, runway three six left, cleared to land."*

**Ctrl+P** pauses the scenario. From there you can go on, change your screens,
or end the session and see the debrief.

## Your screens

![Arrange screens](docs/images/arrange-screens.png)

Choose a preset, or drag a display from the list to your monitor: next to
another one, above or below it, or on top of it as a tab. You can use the
ASDE-X and the Tower Cab more than once. The messages, the coach and the
controller list are small windows that you put where you like. It works over
more than one monitor as well, full screen or in windows.

KeyUp keeps your layouts for each kind of position, and asks which one you
want if you have more than one. There is **STARS**, **ASDE-X** or **SAID**,
and the **Tower Cab**.

<!-- SCREENSHOT docs/images/cab.png: the tower cab close up, with the aerial photo -->

## Playing together

![Choosing positions](docs/images/positions.png)

One of you hosts, the others join, and everybody picks positions. Who has no
position can watch. Everyone needs the same version of KeyUp.

Choose **Multiplayer** and **Host a game**: the lobby shows the address for
your friends. That works on the same network, or over a private one such as
Tailscale. The connection is not encrypted, so rather not open a port to the
whole internet.

## Keys

You can do everything with the mouse, apart from talking and pausing.

| | |
|---|---|
| **Your push-to-talk key** | Talk to the pilots; the landline has its own key |
| **Ctrl+P** | Pause, and go on |
| **Ctrl+F** | 15 seconds ahead |
| **Alt+Enter** | Full screen |
| **Ctrl+click** on an aircraft | Flight plan |
| **Ctrl+L** | Controller list |
| **Ctrl+F8** | DCB on STARS |
| **Ctrl+T** | Top-down mode on STARS |
| **Mouse wheel** on a DCB | Goes along it where it does not fit |

On STARS you type commands as on the real one and in CRC.

## Building it yourself

GitHub Actions builds KeyUp for Windows at every push
([trainer.yml](.github/workflows/trainer.yml)); the same workflow makes the
installers. On your own computer it builds the way vice does: see
[vice's README](https://github.com/mmp/vice#building-vice), with this
repository in the place of vice's.

## Credits and license

KeyUp is a modified version of **[vice](https://github.com/mmp/vice)**, by Matt
Pharr and the vice contributors. The simulation of the aircraft, the radar
scopes and the speech recognition are built on their work. [NOTICE.md](NOTICE.md)
lists what KeyUp changes and credits the music, and CREDITS.txt has the
libraries and data behind vice.

Like vice, KeyUp is licensed under the GNU General Public License, version 3:
see [LICENSE.txt](LICENSE.txt).

KeyUp is not affiliated with or endorsed by vice, VATSIM, vNAS or CRC. What
works the way it does in CRC was built from its
[public documentation](https://docs.virtualnas.net/crc) and from using it;
there is no CRC code in KeyUp. The maps of the airport surfaces come from ZME's
facility files. **It is for simulation only, not for real-world
air traffic control.**
