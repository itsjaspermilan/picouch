"""PiCouch as a remote: send d-pad and media keys, switch apps, power the TV."""

from __future__ import annotations

import asyncio
from collections.abc import Iterable
from typing import Any

from homeassistant.components.remote import (
    ATTR_DELAY_SECS,
    ATTR_NUM_REPEATS,
    DEFAULT_DELAY_SECS,
    RemoteEntity,
    RemoteEntityFeature,
)
from homeassistant.core import HomeAssistant
from homeassistant.exceptions import HomeAssistantError, ServiceValidationError
from homeassistant.helpers.entity_platform import AddConfigEntryEntitiesCallback

from .api import PiCouchError
from .const import APPS, KEY_ALIASES, KEYS
from .coordinator import PiCouchConfigEntry, PiCouchCoordinator
from .entity import PiCouchEntity

ACTIVITY_TO_APP = {name: app for app, name in APPS.items()}


async def async_setup_entry(
    hass: HomeAssistant, entry: PiCouchConfigEntry, async_add_entities: AddConfigEntryEntitiesCallback
) -> None:
    async_add_entities([PiCouchRemote(entry.runtime_data)])


def resolve_key(command: str) -> str:
    key = command.strip().lower()
    key = KEY_ALIASES.get(key, key)
    if key not in KEYS:
        raise ServiceValidationError(f"Unknown PiCouch key {command!r}; use one of: {', '.join(KEYS)}")
    return key


class PiCouchRemote(PiCouchEntity, RemoteEntity):
    _attr_name = None
    _attr_activity_list = list(APPS.values())
    _attr_supported_features = RemoteEntityFeature.ACTIVITY

    def __init__(self, coordinator: PiCouchCoordinator) -> None:
        super().__init__(coordinator, "remote")

    @property
    def is_on(self) -> bool:
        tv = self.coordinator.data.tv
        return not (tv.get("available") and tv.get("tv") == "standby")

    @property
    def current_activity(self) -> str | None:
        return APPS["youtube"] if self.coordinator.data.app == "youtube" else APPS["home"]

    async def async_send_command(self, command: Iterable[str], **kwargs: Any) -> None:
        keys = [resolve_key(c) for c in command]
        repeats = kwargs.get(ATTR_NUM_REPEATS, 1)
        delay = kwargs.get(ATTR_DELAY_SECS, DEFAULT_DELAY_SECS)
        first = True
        try:
            for _ in range(repeats):
                for key in keys:
                    if not first and delay:
                        await asyncio.sleep(delay)
                    first = False
                    await self.coordinator.client.key(key)
        except PiCouchError as err:
            raise HomeAssistantError(str(err)) from err

    async def async_turn_on(self, activity: str | None = None, **kwargs: Any) -> None:
        try:
            if self.coordinator.data.tv.get("available"):
                await self.coordinator.client.tv_power(True)
            if activity:
                app = ACTIVITY_TO_APP.get(activity)
                if app is None:
                    raise ServiceValidationError(
                        f"Unknown activity {activity!r}; choose one of {', '.join(APPS.values())}"
                    )
                await self.coordinator.client.app(app)
        except PiCouchError as err:
            raise HomeAssistantError(str(err)) from err
        await self.coordinator.async_request_refresh()

    async def async_turn_off(self, **kwargs: Any) -> None:
        if not self.coordinator.data.tv.get("available"):
            raise HomeAssistantError("HDMI-CEC isn't available, so PiCouch can't turn the TV off")
        try:
            await self.coordinator.client.tv_power(False)
        except PiCouchError as err:
            raise HomeAssistantError(str(err)) from err
        await self.coordinator.async_request_refresh()
