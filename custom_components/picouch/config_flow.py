"""Add PiCouch by hand or accept it when Home Assistant finds it on the network."""

from __future__ import annotations

from typing import Any

import voluptuous as vol

from homeassistant.config_entries import ConfigFlow, ConfigFlowResult
from homeassistant.const import CONF_HOST, CONF_PORT
from homeassistant.helpers.aiohttp_client import async_get_clientsession
from homeassistant.helpers.service_info.zeroconf import ZeroconfServiceInfo

from .api import PiCouchClient, PiCouchConnectionError, PiCouchError
from .const import DEFAULT_PORT, DOMAIN


class PiCouchConfigFlow(ConfigFlow, domain=DOMAIN):
    VERSION = 1

    def __init__(self) -> None:
        self._host: str | None = None
        self._port: int = DEFAULT_PORT
        self._name: str | None = None

    async def _status(self, host: str, port: int) -> dict[str, Any]:
        return await PiCouchClient(async_get_clientsession(self.hass), host, port).status()

    async def async_step_user(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        errors: dict[str, str] = {}
        if user_input is not None:
            host, port = user_input[CONF_HOST].strip(), user_input[CONF_PORT]
            try:
                status = await self._status(host, port)
            except PiCouchConnectionError:
                errors["base"] = "cannot_connect"
            except PiCouchError:
                errors["base"] = "not_picouch"
            else:
                if not isinstance(status, dict) or not status.get("id"):
                    errors["base"] = "not_picouch"
                else:
                    await self.async_set_unique_id(status["id"])
                    self._abort_if_unique_id_configured(updates={CONF_HOST: host, CONF_PORT: port})
                    return self.async_create_entry(
                        title=status.get("hostname") or host, data={CONF_HOST: host, CONF_PORT: port}
                    )
        defaults = user_input or {}
        schema = vol.Schema(
            {
                vol.Required(CONF_HOST, default=defaults.get(CONF_HOST, "")): str,
                vol.Required(CONF_PORT, default=defaults.get(CONF_PORT, DEFAULT_PORT)): vol.All(
                    vol.Coerce(int), vol.Range(min=1, max=65535)
                ),
            }
        )
        return self.async_show_form(step_id="user", data_schema=schema, errors=errors)

    async def async_step_zeroconf(self, discovery_info: ZeroconfServiceInfo) -> ConfigFlowResult:
        if discovery_info.ip_address.version == 6:
            return self.async_abort(reason="ipv6_not_supported")
        host, port = str(discovery_info.ip_address), discovery_info.port or DEFAULT_PORT
        try:
            status = await self._status(host, port)
        except PiCouchError:
            return self.async_abort(reason="cannot_connect")
        if not isinstance(status, dict) or not status.get("id"):
            return self.async_abort(reason="not_picouch")
        await self.async_set_unique_id(status["id"])
        self._abort_if_unique_id_configured(updates={CONF_HOST: host, CONF_PORT: port})
        self._host, self._port = host, port
        self._name = status.get("hostname") or host
        self.context["title_placeholders"] = {"name": self._name}
        return await self.async_step_zeroconf_confirm()

    async def async_step_zeroconf_confirm(self, user_input: dict[str, Any] | None = None) -> ConfigFlowResult:
        if user_input is not None:
            return self.async_create_entry(
                title=self._name or "PiCouch", data={CONF_HOST: self._host, CONF_PORT: self._port}
            )
        self._set_confirm_only()
        return self.async_show_form(step_id="zeroconf_confirm", description_placeholders={"name": self._name})
