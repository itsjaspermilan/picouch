<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg" />
    <img src="assets/logo.svg" alt="PiCouch" height="96" />
  </picture>
</p>

# PiCouch

**An open-source living-room TV experience for the Raspberry Pi 5.**

PiCouch turns a Raspberry Pi into a TV box that feels like one product: one home
screen, one remote and one set of profiles across your
[Jellyfin](https://jellyfin.org) library, [Seerr](https://github.com/seerr-team/seerr)
requests, Live TV and YouTube, with HDMI-CEC and Home Assistant built in.

> **Status:** early development (milestone 8: playback, Seerr discovery, YouTube, HDMI-CEC and Home Assistant work). Not ready for daily use yet.

## Goals

- **Easy to use.** Big artwork, one obvious action per screen, and a remote that
  always behaves the same way. No file browsers, add-ons or skins to manage.
- **Made for Jellyfin.** Resume and Next Up work properly, with skip intro/credits,
  trickplay thumbnails and hardware HEVC playback. The player has the controls you'd
  expect from a streaming app: subtitle and audio tracks, subtitle size and timing,
  audio sync, playback speed, and an Up Next card. Videos play in the language they were made
  in when they have it, else in the profile's chosen language; each profile also picks
  whether subtitles show, and a change made mid-episode sticks for the rest of the
  show. Every show and film plays at the same
  volume (each one is measured once, like ReplayGain), surround mixes keep dialogue
  clear on stereo speakers, and Night mode tames loud scenes.
- **Music too.** Browse your Jellyfin albums, artists and favourite songs, or shuffle
  everything or just your favourites. The heart in Now Playing adds the playing song to
  your favourites, and songs with lyrics in Jellyfin show them there, scrolling along
  with the song when they're timed (the speech bubble switches to Up Next). Music plays gaplessly in the background while you
  keep browsing, with the volume levelled between songs, and the TV remote's play/pause
  and skip keys control it.
- **Live TV.** A guide of your Jellyfin Live TV channels with what's on now and next.
  Flick through channels with ▲▼ (or Channel Up/Down) while you watch, keep favourites
  handy, and find the channels you watch on Home under "On now".
- **Profiles that follow you.** Picking a profile switches Jellyfin, Seerr and YouTube at once.
- **Requests built in.** A Discover tab to browse what's trending, moods, genres, studios and decades — or roll the dice — and request anything missing via Seerr. Search covers your library and everything you could request.
- **YouTube, signed in per person.** YouTube's TV app with each profile's own Google
  account (and Premium). Sign in once from your phone; Home brings you back.
- **Plays nicely with your home.** HDMI-CEC power and TV remote control, plus a
  [Home Assistant integration](docs/home-assistant.md).
- **Open and hackable.** GPL-3.0, plain Debian underneath, and a system page that
  shows what's going on.

## Requirements

- Raspberry Pi 5 (4 GB or more), running Raspberry Pi OS Lite 64-bit (Debian 13 "trixie")
- A Jellyfin server (10.10 or newer). Seerr and Home Assistant are optional.

## Install

Release images and a one-line installer will come with the first release. Until
then, see [docs/development.md](docs/development.md).

## Architecture

| Part | Tech | Role |
| --- | --- | --- |
| `daemon/` | Go | `picouchd`: serves the UI and API; talks to Jellyfin, Seerr, mpv, CEC and Home Assistant |
| `ui/` | Svelte 5 + TypeScript | The 10-foot TV interface, shown in a Chromium kiosk |
| `custom_components/picouch/` | Python | Home Assistant integration (HACS) |
| `install/` | Bash | Turns a fresh Raspberry Pi OS Lite install into a PiCouch appliance (sway kiosk session) |

Video plays in mpv with hardware decoding. The UI is embedded in the `picouchd` binary.

## Contributing

PiCouch is in early development. Issues and ideas are welcome. See
[docs/development.md](docs/development.md) to get a dev environment running.

## Licence

[GPL-3.0](LICENSE). PiCouch is not affiliated with Jellyfin, Seerr, YouTube or Raspberry Pi Ltd.
