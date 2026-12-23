# Home Assistant

PiCouch has its own Home Assistant integration. Once it's added, Home Assistant
can see what's playing, control playback, send remote keys, switch between
PiCouch and YouTube, and turn the TV on and off over HDMI-CEC. Updates are pushed
over a live connection, so there is no polling delay.

## Install

The integration lives in this repository under `custom_components/picouch`.

**With [HACS](https://hacs.xyz)** (recommended):

1. HACS → ⋮ → **Custom repositories** → add `https://github.com/itsjaspermilan/picouch`
   with type **Integration**.
2. Search for **PiCouch**, download it and restart Home Assistant.

**By hand:** copy `custom_components/picouch` into the `custom_components` folder of
your Home Assistant config directory and restart.

## Add your PiCouch

PiCouch announces itself on the network (`_picouch._tcp`), so Home Assistant
normally finds it by itself: **Settings → Devices & services** shows *PiCouch
discovered*. Click **Add**.

If it isn't found (for example, Home Assistant is on another VLAN), click
**Add integration → PiCouch** and enter its IP address and port `8099`. If the IP
changes later, discovery updates it automatically.

## What you get

| Entity | What it does |
| --- | --- |
| `media_player.<name>` | **State:** `off` (TV in standby), `idle` (home screen), `playing` / `paused` / `buffering`, or `on` (YouTube). Shows title, series, season, episode (or artist and album for music), position and artwork. Play, pause, stop, seek, next/previous while something plays (on Live TV they change channel). **Source:** PiCouch or YouTube. **Turn on/off** powers the TV via HDMI-CEC. **Volume** up/down and mute go to the soundbar (or the TV) over HDMI-CEC; the level shows when the soundbar reports it. The active profile is in the `profile` attribute. |
| `remote.<name>` | `remote.send_command` with the keys below. Activities: PiCouch, YouTube. Turn on/off powers the TV. |

Keys for `remote.send_command`: `up`, `down`, `left`, `right`, `select` (or `ok`),
`back`, `home`, `menu`, `playpause`, `next`, `previous`, `stop`, `power`, `profiles`,
`volumeup`, `volumedown`, `mute`. Keys go to whatever is on screen: the PiCouch UI,
the player or YouTube. `power` and `profiles` log off: they stop playback and go back to
"Who's watching?" (the TV stays on). The volume keys go to the soundbar, or to the
TV when there is no soundbar.

TV power and volume, and the turn on/off features, only appear when PiCouch has an
HDMI-CEC connection to the TV.

## Examples

Pause when the doorbell rings:

```yaml
automation:
  - alias: Pause PiCouch for the doorbell
    triggers:
      - trigger: state
        entity_id: binary_sensor.doorbell
        to: "on"
    conditions:
      - condition: state
        entity_id: media_player.picouch
        state: playing
    actions:
      - action: media_player.media_pause
        target:
          entity_id: media_player.picouch
```

Dim the lights while a film plays:

```yaml
automation:
  - alias: Movie lights
    triggers:
      - trigger: state
        entity_id: media_player.picouch
        to: playing
    conditions:
      - condition: state
        entity_id: media_player.picouch
        attribute: media_content_type
        state: movie
    actions:
      - action: light.turn_on
        target:
          area_id: living_room
        data:
          brightness_pct: 10
          transition: 3
```

Open YouTube from a button or voice assistant:

```yaml
action: media_player.select_source
target:
  entity_id: media_player.picouch
data:
  source: YouTube
```

## Dashboard card

The integration comes with a remote card, loaded on every dashboard
automatically. It works like the Apple TV remote:

- a big touchpad: swipe to move (a long swipe moves several times), tap to select
- on a computer, a d-pad with OK in the middle instead; once you click the card,
  the arrow keys, Enter, Backspace/Esc (Back) and Space (Play/Pause) work too
- Back, Home and Play/Pause buttons (hold Home to go back to "Who's watching?"), volume down / mute / up (with the soundbar's
  level), and TV power in the corner
- what's playing along the top

In the Home Assistant app on a phone, swipes and taps vibrate lightly.
Add it with **Edit dashboard → Add card → PiCouch remote**, or in YAML:

```yaml
type: vertical-stack
cards:
  - type: media-control
    entity: media_player.picouch
  - type: custom:picouch-remote-card
    entity: remote.picouch
```

`media_player` is optional; by default the card uses the media player with the
same name as the remote. The card picks touchpad or d-pad by whether the device
has a mouse; add `mode: touchpad` or `mode: buttons` to choose.

For a remote that fills the screen and doesn't scroll, give it a view of its
own: **Edit dashboard → Add view**, set **View type** to **Panel (single card)**
and add the PiCouch remote card. In YAML:

```yaml
views:
  - title: Remote
    type: panel
    cards:
      - type: custom:picouch-remote-card
        entity: remote.picouch
```

The card fills the space in a panel view by itself; `fill: true` or `fill: false`
overrides that.

Replace `picouch` with your entity names; you can see them on the device page.

## Security

The control API on port 8099 has no login. Anything on your local network can
press keys, control playback and turn the TV on or off, the same as with most TV
boxes and Chromecasts. It can't reach your Jellyfin account, profiles, settings
or Seerr; those are only available on the device itself. Don't forward port 8099
to the internet.

## Troubleshooting

- **Not discovered:** check that `avahi-daemon` runs on the Pi
  (`systemctl status avahi-daemon`) and that mDNS isn't blocked between the
  networks. Adding it by IP always works.
- **Entities unavailable:** Home Assistant can't reach `http://<pi>:8099/api/status`.
  It reconnects on its own when PiCouch comes back.
- **TV power does nothing:** see the HDMI-CEC notes in
  [development.md](development.md). Some TVs need CEC turned on in their settings
  (Anynet+, SimpLink, Bravia Sync…).

## Developing the integration

```sh
python3 -m venv .venv && .venv/bin/pip install -r tests/ha/requirements.txt
cd tests/ha && ../../.venv/bin/pytest
```
