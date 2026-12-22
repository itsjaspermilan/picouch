"""The PiCouch integration: control a PiCouch TV box from Home Assistant."""

from __future__ import annotations

import hashlib
from pathlib import Path

from homeassistant.components.frontend import add_extra_js_url
from homeassistant.components.http import StaticPathConfig
from homeassistant.const import CONF_HOST, CONF_PORT, Platform
from homeassistant.core import HomeAssistant
from homeassistant.helpers import config_validation as cv
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from homeassistant.helpers.typing import ConfigType

from .api import PiCouchClient
from .const import DOMAIN
from .coordinator import PiCouchConfigEntry, PiCouchCoordinator

PLATFORMS = [Platform.MEDIA_PLAYER, Platform.REMOTE]
CONFIG_SCHEMA = cv.config_entry_only_config_schema(DOMAIN)

CARD = Path(__file__).parent / "frontend" / "picouch-remote-card.js"
CARD_URL = "/picouch/picouch-remote-card.js"


async def async_setup(hass: HomeAssistant, config: ConfigType) -> bool:
    """Serve the remote card and load it on every dashboard."""
    digest = await hass.async_add_executor_job(lambda: hashlib.sha256(CARD.read_bytes()).hexdigest()[:8])
    await hass.http.async_register_static_paths([StaticPathConfig(CARD_URL, str(CARD), False)])
    # The hash makes browsers fetch the card again after an update.
    add_extra_js_url(hass, f"{CARD_URL}?v={digest}")
    return True


async def async_setup_entry(hass: HomeAssistant, entry: PiCouchConfigEntry) -> bool:
    client = PiCouchClient(async_get_clientsession(hass), entry.data[CONF_HOST], entry.data[CONF_PORT])
    coordinator = PiCouchCoordinator(hass, entry, client)
    await coordinator.async_config_entry_first_refresh()
    entry.runtime_data = coordinator

    entry.async_create_background_task(hass, coordinator.async_listen(), "picouch events")
    await hass.config_entries.async_forward_entry_setups(entry, PLATFORMS)
    return True


async def async_unload_entry(hass: HomeAssistant, entry: PiCouchConfigEntry) -> bool:
    return await hass.config_entries.async_unload_platforms(entry, PLATFORMS)
