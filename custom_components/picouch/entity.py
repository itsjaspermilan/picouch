"""Shared base for PiCouch entities."""

from __future__ import annotations

from homeassistant.helpers.device_registry import DeviceInfo
from homeassistant.helpers.update_coordinator import CoordinatorEntity

from .const import DOMAIN
from .coordinator import PiCouchCoordinator


class PiCouchEntity(CoordinatorEntity[PiCouchCoordinator]):
    _attr_has_entity_name = True

    def __init__(self, coordinator: PiCouchCoordinator, key: str) -> None:
        super().__init__(coordinator)
        entry = coordinator.config_entry
        self._attr_unique_id = f"{entry.unique_id}_{key}"
        self._attr_device_info = DeviceInfo(
            identifiers={(DOMAIN, entry.unique_id)},
            name=coordinator.data.state.get("hostname") or entry.title,
            manufacturer="PiCouch",
            model="PiCouch",
            sw_version=coordinator.data.state.get("version"),
            configuration_url=coordinator.client.base_url,
        )
