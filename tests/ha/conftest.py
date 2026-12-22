"""Fixtures for the PiCouch Home Assistant integration tests."""

from __future__ import annotations

import asyncio
import copy
from collections.abc import AsyncIterator
from typing import Any
from unittest.mock import AsyncMock, patch

import pytest
from pytest_homeassistant_custom_component.common import MockConfigEntry

from custom_components.picouch.const import DOMAIN

DEVICE_ID = "a3c2647709c226cba3e4aec212728fa0"
STATUS = {"id": DEVICE_ID, "version": "0.1.0", "hostname": "picouch-dev"}
IDLE_STATE: dict[str, Any] = {
    "version": "0.1.0",
    "hostname": "picouch-dev",
    "profile": {"id": "u1", "name": "Jasper", "signedIn": True},
    "app": "home",
    "player": {"state": "idle", "position": 0, "duration": 0},
    "youtube": {"running": False, "visible": False, "loading": False},
    "tv": {"available": True, "tv": "on", "active": True},
}
PLAYING = {
    "state": "playing",
    "itemId": "ep1",
    "title": "Trophy Wife, Trophy Life",
    "type": "Episode",
    "series": "American Dad!",
    "season": 17,
    "episode": 10,
    "position": 120.5,
    "duration": 1320,
}


@pytest.fixture(autouse=True)
def auto_enable_custom_integrations(enable_custom_integrations):
    yield


class FakeEvents:
    """An event stream tests can push into."""

    def __init__(self) -> None:
        self.queue: asyncio.Queue[dict[str, Any]] = asyncio.Queue()

    async def stream(self) -> AsyncIterator[dict[str, Any]]:
        while True:
            yield await self.queue.get()


@pytest.fixture
def events() -> FakeEvents:
    return FakeEvents()


@pytest.fixture
def client(events: FakeEvents):
    """Patch every network call PiCouchClient makes."""
    base = "custom_components.picouch.api.PiCouchClient"
    with (
        patch(f"{base}.status", AsyncMock(return_value=STATUS)) as status,
        patch(f"{base}.state", AsyncMock(return_value=copy.deepcopy(IDLE_STATE))) as state,
        patch(f"{base}.key", AsyncMock()) as key,
        patch(f"{base}.command", AsyncMock()) as command,
        patch(f"{base}.app", AsyncMock()) as app,
        patch(f"{base}.tv_power", AsyncMock()) as tv_power,
        patch(f"{base}.events", lambda self: events.stream()),
    ):
        yield type(
            "Mocks",
            (),
            {"status": status, "state": state, "key": key, "command": command, "app": app, "tv_power": tv_power},
        )


@pytest.fixture
def entry() -> MockConfigEntry:
    return MockConfigEntry(
        domain=DOMAIN, unique_id=DEVICE_ID, title="picouch-dev", data={"host": "192.168.1.50", "port": 8099}
    )
