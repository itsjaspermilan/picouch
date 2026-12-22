"""Constants for the PiCouch integration."""

DOMAIN = "picouch"
DEFAULT_PORT = 8099

# Keys PiCouch's remote API understands (POST /api/input).
KEYS = (
    "up",
    "down",
    "left",
    "right",
    "select",
    "back",
    "home",
    "menu",
    "playpause",
    "next",
    "previous",
    "stop",
    "power",
    "volumeup",
    "volumedown",
    "mute",
)
# Friendly aliases people tend to type in automations.
KEY_ALIASES = {
    "ok": "select",
    "enter": "select",
    "play_pause": "playpause",
    "prev": "previous",
    "volume_up": "volumeup",
    "volume_down": "volumedown",
    "profiles": "power",
}

# What can be put on screen (POST /api/app) and how it's shown in Home Assistant.
APPS = {"home": "PiCouch", "youtube": "YouTube"}
