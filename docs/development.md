# Development

PiCouch is developed in a Debian 13 VM that mimics the Pi, then deployed to real hardware.

## Tools

- Go (see `daemon/go.mod`) and Node.js LTS
- QEMU/KVM and `xorriso` for the dev VM

To keep Go and Node off your machine, use the dev container (needs Podman, defined in
`.devcontainer/`; dev-container editors can open it too):

```sh
./dev.sh check   # type-check the UI
./dev.sh test    # UI tests, go vet, Go tests
./dev.sh build   # build into build/
./dev.sh shell
```

`make deploy` and the VM still run on the host (they need your SSH keys).

## Dev VM

1. Download the Debian 13 **generic** (not genericcloud, which has no GPU drivers) cloud image
   and create an overlay disk:
   ```sh
   curl -LO https://cloud.debian.org/images/cloud/trixie/latest/debian-13-generic-amd64.qcow2
   qemu-img create -f qcow2 -F qcow2 -b debian-13-generic-amd64.qcow2 picouch.qcow2 16G
   ```
2. Create a cloud-init seed ISO with a `picouch` user (passwordless sudo, groups
   `video render input audio`) and your SSH key:
   ```sh
   xorriso -as genisoimage -output seed.iso -volid cidata -joliet -rock user-data meta-data
   ```
3. Boot it with a virtio GPU window acting as the TV and SSH forwarded to port 2222:
   ```sh
   qemu-system-x86_64 -enable-kvm -machine q35 -cpu host -smp 4 -m 4096 \
     -drive file=picouch.qcow2,if=virtio -drive file=seed.iso,media=cdrom,readonly=on \
     -nic user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:2222-:22,hostfwd=tcp:127.0.0.1:8099-:8099 \
     -device virtio-vga-gl,xres=1920,yres=1080 -display gtk,gl=on \
     -device virtio-keyboard-pci -device virtio-tablet-pci -name "PiCouch TV"
   ```

## Build and deploy

```sh
make test            # build UI, vet and test the daemon
make deploy          # build for amd64 and install into the dev VM (picouch@localhost:2222)
make deploy HOST=pi@192.168.1.50   # build for arm64 and install on a Pi
```

`make deploy` runs `install/install.sh`, which is idempotent.

**Wi-Fi:** Choose Settings → Network → Wi-Fi, or use Wi-Fi on the welcome or
“Who's watching?” screen when Jellyfin is unreachable. Select a visible home
network, enter its password with the remote and choose Connect. NetworkManager
remembers the connection for the TV user. Use the physical TV remote when
switching networks; the Home Assistant remote may lose contact with the Pi.
Changing Wi-Fi doesn't change the saved Jellyfin address.

`GET` and `POST /api/system/wifi` are loopback-only even with `--allow-remote`.
The installer allows the TV user to scan, activate connections and manage its
own profiles via polkit. `nmcli --ask` reads passwords from stdin, not arguments.

The installer turns on `unattended-upgrades` for Debian security and stable updates
and the Raspberry Pi archive (kernel, firmware). `picouch-reboot.timer` runs around
04:30–05:00 and reboots only if an update needs it (`/run/reboot-required`, or a new
Chromium, mpv or sway since boot) and nothing is playing; otherwise it tries the
next night. Logs: `journalctl -u picouch-reboot` and
`/var/log/unattended-upgrades/`.

`picouchd` also checks for pending updates (`apt-get -s full-upgrade`, every 3 hours)
and shows them in Settings → Updates, with a dot on the settings button. "Update and
restart" calls `POST /api/system/updates`, which starts `picouch-update.service`
(allowed for the PiCouch user by `/etc/polkit-1/rules.d/50-picouch.rules`). The
service runs `/usr/local/sbin/picouch-update`, writes progress to
`/run/picouch-update/status.json` (shown full-screen on the TV) and reboots when done.
Log: `/var/log/picouch-update.log`.

For quick UI work, run `npm run dev` in `ui/`. Vite proxies `/api` to a `picouchd`
on `localhost:8099`; the VM forwards that port.

## Debugging the VM

- Drive the UI like a remote from the host:
  `ssh -p 2222 picouch@localhost "curl -XPOST -d '{\"key\":\"right\"}' localhost:8099/api/input"`
  (keys: up, down, left, right, select, back, home, menu, playpause, …).
- Screenshots: install `grim` in the VM and run it with `WAYLAND_DISPLAY=wayland-1`.
- Chrome DevTools for the shell: put `PICOUCH_SHELL_ARGS=--remote-debugging-port=9222`
  in `/etc/picouch/shell.env`, restart with `systemctl --user restart picouch-shell`,
  then tunnel it with `ssh -p 2222 -L 9222:localhost:9222 picouch@localhost`.
- Daemon flags go in `/etc/picouch/picouchd.env` as `PICOUCHD_ARGS=...`.
- Avoid `wtype` in the VM: its virtual keyboard breaks every new Chromium window
  started afterwards (they segfault) until sway is restarted.

## Debugging the player

- `picouchd` runs one mpv in idle mode, with its IPC socket at
  `$XDG_RUNTIME_DIR/picouch/mpv.sock` (`/run/user/1000/picouch/mpv.sock` in the VM).
  You can send it commands directly, e.g.
  `echo '{"command":["seek",1300,"absolute"]}' | socat - /run/user/1000/picouch/mpv.sock`.
- `GET /api/player` shows the player state; `POST /api/player/play` with
  `{"id":"…"}` starts playback without the UI.
- The OSD (scrub bar, menus, Up Next, skip buttons) is drawn by picouchd through
  mpv overlays, so it doesn't show up in Chromium screenshots. Use
  `{"command":["screenshot-to-file","/tmp/osd.png","window"]}` on the mpv socket instead.
- Up Next shows at the start of Jellyfin's Outro segment and plays the next episode
  15s later. Without an Outro segment it shows 30s before the end (15s for items
  under 10 min) and lets the episode play to the end, so a scene after the credits
  isn't cut off. Autoplay has no episode limit.
- Extra mpv options can go in `/etc/picouch/mpv.conf`; mpv warnings show up in
  `journalctl --user -u picouchd`.
- `sudo touch /etc/picouch/debug` turns on detailed logs: sway at debug level in
  `journalctl -t sway` (from the next session start) and a verbose mpv log in
  `~/.local/state/picouch/mpv.log` (the previous mpv's is `mpv.log.1`).
- If mpv's picture isn't on screen 1.5s after a file loads, picouchd restarts its
  video output and logs mpv's video state and sway's windows ("video isn't on screen").
  The known cause was sway handing fullscreen from the shell to mpv's new window, so the
  shell is never fullscreen (see the sway config in `install/install.sh`).
- mpv decodes HEVC in hardware with `--hwdec=drm-copy`. The decoder outputs
  Broadcom's SAND layout, which the Vulkan renderer can't import directly (`--hwdec=drm`
  plays a blank screen with sound; the log says `DRM modifier 0x07 0x4 not available`).
  OpenGL can import it, but under sway Mesa's EGL picks llvmpipe, so mpv falls back to
  `wlshm` (all on the CPU). Copying the frames back costs about a quarter of a core.
- Player controls (`daemon/internal/player/controls.go`): OK or Up shows the scrub bar
  (◀▶ scrub, OK pauses); Down (or the remote's menu key) moves to the control row under it:
  Subtitles · Audio · Speed · Info · Next episode. OK opens a panel on the right, where
  ▲▼ move, OK picks, ▶ opens a submenu (Subtitles › Size), ◀▶ change a value (subtitle
  timing, audio sync; OK resets it) and Back goes up one level. Speed and sync are
  per-video (passed as loadfile options, so they reset with the next file); subtitle
  size, "Even out volume" and "Night mode" are device settings. Info shows what mpv is actually
  doing (resolution, codec, hardware or software decoding, bitrate, dropped frames).
- The OSD animates by redrawing: mpv renders overlays at a fixed time, so ASS `\fad`/`\t`
  don't run. While something moves (the bar fading, a panel sliding in, the play/pause
  badge in the middle of the screen), `redraw` asks for another frame every 33 ms
  (`daemon/internal/player/anim.go`); otherwise it redraws on the 250 ms tick.
- Music (`daemon/internal/player/music.go`) runs in a second, windowless mpv
  (`mpv-music.sock`; with debug on, its log is `~/.local/state/picouch/mpv-music.log`), so
  the shell stays on screen and keeps the arrow keys. The whole queue is loaded into mpv's
  playlist, so songs play gaplessly. Each song is reported to Jellyfin on its own, and
  "Even out volume" applies the song's Jellyfin `NormalizationGain` as mpv's `volume-gain`.
  While music plays and no video or YouTube is showing, the remote's play/pause, next,
  previous and stop keys go to the music, and HA's transport controls fall back to it.
  Starting a video or YouTube stops the music, and starting music stops the video.
- Music API: `GET /api/music` (state) and `/api/music/queue` (state plus tracks);
  `POST /api/music/play` with `{"id":…, "startId":…, "shuffle":bool, "favorites":bool}`,
  where `id` is an album, artist, playlist or song (a song plays its album from there),
  or empty with shuffle for everything; `favorites` (without `id`) plays the profile's
  favourite songs, from `startId` or shuffled; `POST /api/music/command` with `{"command":"play"|"pause"|
  "playpause"|"next"|"previous"|"stop"|"seek"|"index", "position":s, "index":n}`;
  `GET /api/music/favorites` (favourite songs by artist, album and track),
  `/api/music/albums/{id}/tracks` and `/api/music/artists/{id}/albums`. Events are
  type `music`. The state and tracks carry `favorite`; `PUT /api/items/{id}/favorite`
  on a song also updates it in the queue, so Now Playing's heart follows.
  `GET /api/music/lyrics/{id}` returns `{"synced":bool, "lines":[{"text":…, "at":s}]}`
  from Jellyfin's `/Audio/{id}/Lyrics` (`at` only when every line is timed; no lyrics is
  an empty list). Jellyfin needs a lyrics source, such as `.lrc`/`.txt` files next to the
  songs or the LrcLib plugin. In the shell,
  the menu key opens Now Playing while music plays.
- In the shell, `ui/src/lib/motion.ts` has `cascade` (items that arrive after a row or
  grid is on screen rise in one after another) and the press squeeze on OK. Both use the
  `translate`/`scale` properties so they don't fight focus transforms, and both respect
  `prefers-reduced-motion`.
- The focused button is white with an accent ring. The Up Next card's buttons (Watch
  credits · Play now) only look focused when OK goes to them, i.e. while the controls
  are hidden; its countdown pauses while a panel is open.
- Jellyfin ignores resume points below 5% of the runtime, so stopping early
  doesn't add an item to Continue Watching.

## Profiles, theme and settings

- Each profile has an accent colour, picked in Settings (the gear next to the avatar).
  It is stored in the daemon's state, keyed by Jellyfin user, and survives sign-out.
  `PUT /api/profiles/{id}/accent {"accent":"#4c9dff"}` sets it (`""` means the default amber).
  Profiles in `GET /api/profiles` and `activeProfile` in `GET /api/status` carry `accent`.
- The shell sets `--accent` on `<html>` (`ui/src/lib/theme.ts`). It is a registered
  `@property`, so it fades between colours. "Who's watching?" switches to the colour of
  whoever has focus. Use `var(--accent)` or `color-mix()` with it, never a fixed amber.
- The player OSD (bar, Up Next, menu checks) uses the active profile's accent too.
- Device-wide settings live at `GET/PUT /api/settings`
  (`{"levelVolume": true, "nightMode": false, "subtitleSize": ""}`; PUT changes only the
  fields it sends; sizes are `small`, `""`, `large` and `larger`). Changes apply to the
  video that's playing.
- The same endpoint carries the active profile's track choices: `originalAudio` (bool),
  `audioLanguage` (ISO 639-2 such as `eng` or `tam`), `subtitles` (bool) and
  `subtitleLanguage`. They are stored per Jellyfin user in the daemon's state
  (`trackPrefs`, survives sign-out), default to the original audio, else English, with
  subtitles off, and apply from the next video. PUTting them needs a signed-in profile.
- The player picks tracks itself (`daemon/internal/player/prefs.go`). Audio: with
  `originalAudio`, the language the title was made in (TMDB's `originalLanguage`, looked
  up through Seerr by the movie's or show's TMDB id and cached for a day); then
  `audioLanguage`; then Jellyfin's default track. Commentary tracks are avoided. Without
  Seerr the original isn't known, so `audioLanguage` decides. Subtitles in the chosen
  language when on (non-forced first). With subtitles off, a forced track in the audio's
  language still shows (signs, foreign dialogue). For a transcode it asks Jellyfin again
  with the chosen indexes. Changing audio or subtitles in the player carries over to the
  next episodes of that show for that profile, until another title plays or 3 hours
  after playback stops.

### Sound

- **Even out volume** (on by default) plays every video at -20 LUFS with one fixed gain
  per audio track, like ReplayGain, instead of riding the volume while it plays.
  `internal/loudness` measures each track once (EBU R128 integrated loudness): Jellyfin
  makes an audio-only Opus copy (`/Audio/{id}/stream.ogg`, up to 5.1) and a niced mpv
  runs it through `ebur128` with `--ao-null-untimed`, about 20 s for a 22-minute episode.
  Results are cached in `loudness.json` next to the state file, keyed by item, media
  source and audio stream. What's playing is measured first, then the next episode,
  then Continue Watching, Next Up and recently added (scanned every 20 minutes).
  Gain is clamped to -15…+8 dB. A track measured while it plays eases to its gain over
  2 s with `af-command`; an unmeasured one plays at 0 dB. Failures are retried after 6 h.
- The player's af chain is `format=channels=stereo` (only for surround tracks when
  PipeWire's default sink, from `wpctl inspect`, is stereo), then one lavfi graph
  labelled `@picouch`: `volume` (the gain), `acompressor` (Night mode) and `alimiter`
  so boosts can't clip. mpv runs with `--audio-swresample-o=center_mix_level=1,surround_mix_level=0.5`,
  so 5.1 is mixed to stereo with the centre (dialogue) channel at full level and the
  surrounds at -6 dB. The measurement uses the same mix.
- **Night mode** (off by default) compresses above -26 dBFS at 3:1 and lifts everything 6 dB.
- Music uses each song's Jellyfin `NormalizationGain` instead (see Music).

## Live TV

Live TV uses Jellyfin's Live TV (any tuner and guide Jellyfin supports, e.g. an M3U
playlist with an XMLTV guide).

- `GET /api/live?hours=N` (default 3, up to 12) lists the channels in number order
  (5 < 5.1 < 12, unnumbered last) with each one's programmes from the current half
  hour for N hours. `hours=0` gives just what's on now; Home's "On now" row uses it
  for recently watched channels, then favourites.
- The Live TV tab fetches 4 hours and shows 2. The grid is one focusable element that
  moves its own selection, and only rows near it are drawn, so 300 channels stay
  quick. Menu toggles a channel's favourite (Jellyfin's favourite flag).
- Channels play their stream directly: PlaybackInfo without `AutoOpenLiveStream`
  returns the channel's own URL as `MediaSources[0].Path`, which mpv opens with
  `start=none` (the live edge). Opening the stream through Jellyfin takes ~6s and
  transcodes; that's only the fallback when there is no `http(s)` path.
- While watching, ▲▼, `next`/`previous` and the TV remote's Channel Up/Down change
  channel (wrapping around). Up to 5 channels that fail to play are skipped in the
  direction you were going. The bar shows the channel, programme, a progress bar
  for it, LIVE with its times, and what's next; seeking is off.
- The player keeps the channel line-up for 10 minutes and refreshes now/next as
  programmes end.

## Seerr

Seerr is optional. Connect it on the Discover tab (it is auto-detected on the
Jellyfin host on port 5055) or with `POST /api/seerr {"address": "…"}`.

There are no Seerr passwords to type: when a profile first needs Seerr, `picouchd`
starts a Seerr Jellyfin login with a Quick Connect code and approves that code
itself using the profile's Jellyfin token. Each profile gets its own Seerr session,
so requests, permissions and auto-approval follow the person. The Jellyfin user
needs to have been imported into Seerr (or Seerr must allow new Jellyfin sign-ins).

- Discover rows, tiles and title pages are under `/api/discover/…` and cached briefly
  per profile; requesting clears the cache.
- `picouchd` polls the profile's requests every minute and publishes `notify` events
  ("ready to watch", declined) and a `requests` event when anything changes.
- Requests are real: Seerr hands them to Radarr/Sonarr. Test the request flow against
  a test Seerr, not your own.

## YouTube

On the YouTube tab, Down (or OK) opens YouTube's TV app (`youtube.com/tv`): the
red tile grows to fill the screen and stays there until YouTube has loaded, then
shrinks back when you return. It runs in a separate Chromium that `picouchd` starts
and controls over `--remote-debugging-pipe` (no open port).

- Each profile has its own browser data in `~/.local/share/picouch/youtube/<profile id>`,
  so everyone keeps their own Google account and Premium. Sign in with the code on
  screen at yt.be/activate. Settings → "Sign out of YouTube" deletes that directory.
- After YouTube loads and whenever you leave it, `picouchd` checks whether YouTube
  holds an account (its `available-identities` in local storage) and keeps a
  `.picouch-signed-in` marker in the profile's directory. The tab's wording and the
  Settings entry follow it (`signedIn` in the state).
- The browser identifies as Cobalt, YouTube's own TV runtime; that is what gets the
  current TV app with phone sign-in (older TV identities show "This device no longer
  fully supports YouTube"). A small script catches leaving: Back in the sidebar of
  YouTube's home screen (instead of YouTube's account switcher), or YouTube exiting
  itself (`window.close()`, or the `tizen` API, which it stubs). Either calls back
  into `picouchd`, which returns to the shell.
- The window lives on its own sway workspace (`youtube`); the shell is on workspace `1`.
  Leaving YouTube pauses any video and keeps the browser running, so reopening is
  instant. Switching profile closes it.
- While YouTube is showing, remote keys go to it as key events (arrows, Enter, Escape,
  media keys). `home` always returns to the shell; the Home key on a keyboard does too.
- `GET /api/youtube` shows the state; `POST /api/youtube/open` and `/hide` work
  without the UI. Use `picouchd --browser` to pick another Chromium binary.
- Paid movies and other DRM content need Widevine, which Debian's Chromium doesn't
  ship. Raspberry Pi OS has it (`libwidevinecdm0`).

## HDMI-CEC

`picouchd` talks to the TV through the kernel's CEC API (`/dev/cecN`; the `picouch`
user is in the `video` group). It claims a Playback Device address named "PiCouch"
and is the adapter's only follower, so don't run `cec-client`/libCEC alongside it.

- TV remote buttons arrive as `<User Control Pressed>` and go through the same key
  router as every other remote. Held arrows repeat even on TVs that don't repeat presses.
  Holding Back for 0.7s means Home. Channel Up/Down are `next`/`previous`. The remote's power button (if the TV forwards it)
  logs off to "Who's watching?".
- Starting playback or opening YouTube sends `<Image View On>` and `<Active Source>`
  (One Touch Play), so playing from a phone or Home Assistant turns the TV on.
- When the TV goes to standby (or PiCouch turns it off), playback stops with its
  position saved, YouTube hides and PiCouch logs off to "Who's watching?".
- If the TV was showing PiCouch when it went to standby, PiCouch asks the TV's power
  every 2s (and whenever anything else on the bus stirs) and sends `<Active Source>`
  as soon as it is on again. Otherwise TVs like Samsung's keep the remote to themselves
  until they've rescanned every device (10+ seconds). Once another device (usually
  the soundbar) speaks up more than 5s after standby, PiCouch asks every 0.5s and
  sends `<Active Source>` with each ask for up to 15s, so the TV hears it the moment
  it boots. Messages from the TV itself don't count: they're its answers to that
  claiming. While the TV rescans PiCouch, the shell shows "Connecting to the TV
  remote…", then "Remote ready" (300ms after the TV's `<Give Deck Status>`, after a
  key, or 2s after it is on). At start-up PiCouch sends
  `<Request Active Source>`; if nobody answers within 3s while the TV is on, it
  assumes the TV is showing it.
- The keys `volumeup`, `volumedown` and `mute` (`POST /api/input`) are User Control
  presses sent to the Audio System (logical address 5) once it has spoken on the bus,
  otherwise to the TV. PiCouch then asks `<Give Audio Status>`; the soundbar's
  `<Report Audio Status>` sets `volume` (0-100) and `muted` in `GET /api/cec`.
- `GET /api/cec` shows the adapter, physical address, TV power (`on`, `standby` or
  `unknown`), whether the TV is showing PiCouch, and `remote` (`waking`/`ready`)
  after a wake. `POST /api/tv/power {"on": true}`
  turns the TV on (and over to PiCouch); `false` turns it off.
- The adapter is picked automatically (the one with a TV connected). Override it with
  `PICOUCHD_ARGS=--cec=/dev/cec1` in `/etc/picouch/picouchd.env`, or `--cec=off`.

### A fake TV in the VM

The VM has no HDMI, but the kernel's `vivid` test driver provides a virtual CEC bus.
`make fake-tv` loads it, runs `cec-follower` as a TV on `/dev/cec0` and points
`picouchd` at `/dev/cec1`. Then, in the VM:

```sh
cec-ctl -d0 -t4 --user-control-pressed ui-cmd=down --user-control-released   # remote button
cec-ctl -d0 -t15 --standby                                                    # TV turns off
sudo cec-ctl -d0 -M                                                           # watch the bus
```

The fake TV doesn't survive a reboot; run `make fake-tv` again.
