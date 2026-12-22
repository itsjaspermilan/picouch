"""PiCouch as a media player: what's on, transport controls, TV power and source."""

from __future__ import annotations

from datetime import datetime
from typing import Any

from homeassistant.components.media_player import (
    MediaPlayerDeviceClass,
    MediaPlayerEntity,
    MediaPlayerEntityFeature,
    MediaPlayerState,
    MediaType,
)
from homeassistant.core import HomeAssistant
from homeassistant.exceptions import HomeAssistantError
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback

from .api import PiCouchError
from .const import APPS
from .coordinator import PiCouchConfigEntry, PiCouchCoordinator
from .entity import PiCouchEntity

PLAYER_STATES = {
    "playing": MediaPlayerState.PLAYING,
    "paused": MediaPlayerState.PAUSED,
    "loading": MediaPlayerState.BUFFERING,
    "error": MediaPlayerState.IDLE,
}
TRANSPORT = (
    MediaPlayerEntityFeature.PLAY
    | MediaPlayerEntityFeature.PAUSE
    | MediaPlayerEntityFeature.STOP
    | MediaPlayerEntityFeature.SEEK
    | MediaPlayerEntityFeature.NEXT_TRACK
    | MediaPlayerEntityFeature.PREVIOUS_TRACK
)
SOURCE_TO_APP = {name: app for app, name in APPS.items()}


async def async_setup_entry(
    hass: HomeAssistant, entry: PiCouchConfigEntry, async_add_entities: AddConfigEntryEntitiesCallback
) -> None:
    async_add_entities([PiCouchMediaPlayer(entry.runtime_data)])


async def _call(coro: Any) -> None:
    try:
        await coro
    except PiCouchError as err:
        raise HomeAssistantError(str(err)) from err


class PiCouchMediaPlayer(PiCouchEntity, MediaPlayerEntity):
    _attr_name = None
    _attr_device_class = MediaPlayerDeviceClass.TV
    _attr_source_list = list(APPS.values())

    def __init__(self, coordinator: PiCouchCoordinator) -> None:
        super().__init__(coordinator, "media_player")

    @property
    def _player(self) -> dict[str, Any]:
        return self.coordinator.data.player

    @property
    def _playing(self) -> bool:
        return self._player.get("state", "idle") != "idle"

    @property
    def state(self) -> MediaPlayerState:
        data = self.coordinator.data
        if data.tv.get("available") and data.tv.get("tv") == "standby":
            return MediaPlayerState.OFF
        if self._playing:
            return PLAYER_STATES.get(self._player["state"], MediaPlayerState.IDLE)
        if data.app == "youtube":
            return MediaPlayerState.ON
        return MediaPlayerState.IDLE

    @property
    def supported_features(self) -> MediaPlayerEntityFeature:
        features = MediaPlayerEntityFeature.SELECT_SOURCE
        if self._playing:
            features |= TRANSPORT
        if self.coordinator.data.tv.get("available"):
            features |= (
                MediaPlayerEntityFeature.TURN_ON
                | MediaPlayerEntityFeature.TURN_OFF
                | MediaPlayerEntityFeature.VOLUME_STEP
                | MediaPlayerEntityFeature.VOLUME_MUTE
            )
        return features

    @property
    def volume_level(self) -> float | None:
        # Only known when a soundbar reports it over HDMI-CEC.
        volume = self.coordinator.data.tv.get("volume")
        return volume / 100 if volume is not None else None

    @property
    def is_volume_muted(self) -> bool | None:
        tv = self.coordinator.data.tv
        return bool(tv.get("muted")) if tv.get("volume") is not None else None

    @property
    def source(self) -> str | None:
        return APPS["youtube"] if self.coordinator.data.app == "youtube" else APPS["home"]

    @property
    def app_name(self) -> str | None:
        return {"player": "Jellyfin", "music": "Music", "youtube": "YouTube"}.get(self.coordinator.data.app, "PiCouch")

    @property
    def media_content_id(self) -> str | None:
        return self._player.get("itemId") if self._playing else None

    @property
    def media_content_type(self) -> MediaType | str | None:
        if not self._playing:
            return None
        kind = self._player.get("type")
        if kind == "Audio":
            return MediaType.MUSIC
        if kind == "Episode":
            return MediaType.TVSHOW
        if kind == "Movie":
            return MediaType.MOVIE
        return MediaType.VIDEO

    @property
    def media_title(self) -> str | None:
        return self._player.get("title") if self._playing else None

    @property
    def media_artist(self) -> str | None:
        return self._player.get("artist") or None if self._playing else None

    @property
    def media_album_name(self) -> str | None:
        return self._player.get("album") or None if self._playing else None

    @property
    def media_series_title(self) -> str | None:
        return self._player.get("series") or None if self._playing else None

    @property
    def media_season(self) -> str | None:
        season = self._player.get("season")
        return str(season) if self._playing and season else None

    @property
    def media_episode(self) -> str | None:
        episode = self._player.get("episode")
        return str(episode) if self._playing and episode else None

    @property
    def media_duration(self) -> int | None:
        duration = self._player.get("duration")
        return int(duration) if self._playing and duration else None

    @property
    def media_position(self) -> int | None:
        return int(self._player.get("position") or 0) if self._playing else None

    @property
    def media_position_updated_at(self) -> datetime | None:
        return self.coordinator.data.position_updated_at if self._playing else None

    @property
    def media_image_url(self) -> str | None:
        # Songs show their album's cover.
        item = self._player.get("imageId") or self._player.get("itemId")
        return self.coordinator.client.image_url(item) if self._playing and item else None

    @property
    def media_image_remotely_accessible(self) -> bool:
        return False

    @property
    def extra_state_attributes(self) -> dict[str, Any]:
        profile = self.coordinator.data.profile
        return {"profile": profile.get("name") if profile else None}

    async def async_media_play(self) -> None:
        await _call(self.coordinator.client.command("play"))

    async def async_media_pause(self) -> None:
        await _call(self.coordinator.client.command("pause"))

    async def async_media_stop(self) -> None:
        await _call(self.coordinator.client.command("stop"))

    async def async_media_next_track(self) -> None:
        await _call(self.coordinator.client.command("next"))

    async def async_media_previous_track(self) -> None:
        await _call(self.coordinator.client.command("previous"))

    async def async_media_seek(self, position: float) -> None:
        await _call(self.coordinator.client.command("seek", position))

    async def async_turn_on(self) -> None:
        await _call(self.coordinator.client.tv_power(True))
        await self.coordinator.async_request_refresh()

    async def async_turn_off(self) -> None:
        await _call(self.coordinator.client.tv_power(False))
        await self.coordinator.async_request_refresh()

    async def async_volume_up(self) -> None:
        await _call(self.coordinator.client.key("volumeup"))

    async def async_volume_down(self) -> None:
        await _call(self.coordinator.client.key("volumedown"))

    async def async_mute_volume(self, mute: bool) -> None:
        # HDMI-CEC only toggles mute.
        if self.is_volume_muted != mute:
            await _call(self.coordinator.client.key("mute"))

    async def async_select_source(self, source: str) -> None:
        app = SOURCE_TO_APP.get(source)
        if app is None:
            raise HomeAssistantError(f"Unknown source {source!r}; choose one of {', '.join(APPS.values())}")
        await _call(self.coordinator.client.app(app))
