"""Keeps PiCouch's state in sync: live over the event socket, with a slow poll as a safety net."""

from __future__ import annotations

import asyncio
from dataclasses import dataclass
from datetime import datetime, timedelta
import logging
from typing import Any

from homeassistant.config_entries import ConfigEntry
from homeassistant.core import HomeAssistant
from homeassistant.helpers.update_coordinator import DataUpdateCoordinator, UpdateFailed
from homeassistant.util import dt as dt_util

from .api import PiCouchClient, PiCouchError
from .const import DOMAIN

_LOGGER = logging.getLogger(__name__)

POLL_INTERVAL = timedelta(seconds=60)
RECONNECT_MIN = 2
RECONNECT_MAX = 60

# Event type → key in the /api/state document.
EVENT_KEYS = {"player": "player", "music": "music", "youtube": "youtube", "cec": "tv", "profile": "profile"}


@dataclass
class PiCouchData:
    """A snapshot of /api/state plus when the playback position was last seen."""

    state: dict[str, Any]
    position_updated_at: datetime | None = None

    @property
    def app(self) -> str:
        return self.state.get("app", "home")

    @property
    def player(self) -> dict[str, Any]:
        """What's playing: the video player, or else the music playing behind the shell."""
        return _playing(self.state) or self.state.get("player") or {"state": "idle"}

    @property
    def tv(self) -> dict[str, Any]:
        return self.state.get("tv") or {}

    @property
    def profile(self) -> dict[str, Any] | None:
        return self.state.get("profile")


def _active(part: dict[str, Any] | None) -> bool:
    return (part or {}).get("state", "idle") != "idle"


def _playing(state: dict[str, Any]) -> dict[str, Any] | None:
    for key in ("player", "music"):
        if _active(state.get(key)):
            return state[key]
    return None


def current_app(state: dict[str, Any]) -> str:
    """Mirror of the daemon's rule for what's on screen."""
    if _active(state.get("player")):
        return "player"
    if (state.get("youtube") or {}).get("visible"):
        return "youtube"
    if _active(state.get("music")):
        return "music"
    return "home"


type PiCouchConfigEntry = ConfigEntry[PiCouchCoordinator]


class PiCouchCoordinator(DataUpdateCoordinator[PiCouchData]):
    """Owns the client and the live event connection."""

    config_entry: PiCouchConfigEntry

    def __init__(self, hass: HomeAssistant, entry: PiCouchConfigEntry, client: PiCouchClient) -> None:
        super().__init__(
            hass, _LOGGER, config_entry=entry, name=DOMAIN, update_interval=POLL_INTERVAL
        )
        self.client = client

    async def _async_update_data(self) -> PiCouchData:
        try:
            state = await self.client.state()
        except PiCouchError as err:
            raise UpdateFailed(str(err)) from err
        return self._with_position_time(state)

    def _with_position_time(self, state: dict[str, Any]) -> PiCouchData:
        stamp = None
        if _playing(state) is not None:
            stamp = dt_util.utcnow()
        return PiCouchData(state=state, position_updated_at=stamp)

    def _apply_event(self, event: dict[str, Any]) -> None:
        key = EVENT_KEYS.get(event.get("type", ""))
        if key is None or self.data is None:
            return
        state = {**self.data.state, key: event.get("data")}
        state["app"] = current_app(state)
        if key in ("player", "music"):
            data = self._with_position_time(state)
        else:
            # Only player and music events carry a fresh position; keep the old timestamp so HA's clock stays right.
            data = PiCouchData(state=state, position_updated_at=self.data.position_updated_at)
        self.async_set_updated_data(data)

    async def async_listen(self) -> None:
        """Follow the event socket forever, reconnecting with backoff."""
        delay = RECONNECT_MIN
        while True:
            try:
                connected = False
                async for event in self.client.events():
                    if not connected:
                        connected = True
                        delay = RECONNECT_MIN
                        # Catch up on anything that changed while we were away.
                        await self.async_request_refresh()
                    self._apply_event(event)
                # A clean close (PiCouch restarting) — refresh so entities go unavailable if it's gone.
                await self.async_request_refresh()
            except PiCouchError as err:
                _LOGGER.debug("PiCouch event socket: %s", err)
            except asyncio.CancelledError:
                raise
            except Exception:  # noqa: BLE001 - never let the listener die
                _LOGGER.exception("Unexpected error in the PiCouch event listener")
            await asyncio.sleep(delay)
            delay = min(delay * 2, RECONNECT_MAX)
