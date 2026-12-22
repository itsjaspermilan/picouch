from ipaddress import ip_address

from homeassistant import config_entries
from homeassistant.core import HomeAssistant
from homeassistant.data_entry_flow import FlowResultType
from homeassistant.helpers.service_info.zeroconf import ZeroconfServiceInfo

from custom_components.picouch.api import PiCouchConnectionError
from custom_components.picouch.const import DOMAIN

from .conftest import DEVICE_ID


def zeroconf(ip: str) -> ZeroconfServiceInfo:
    return ZeroconfServiceInfo(
        ip_address=ip_address(ip),
        ip_addresses=[ip_address(ip)],
        hostname="picouch-dev.local.",
        name="PiCouch on picouch-dev._picouch._tcp.local.",
        port=8099,
        type="_picouch._tcp.local.",
        properties={"path": "/api"},
    )


async def test_user_flow(hass: HomeAssistant, client) -> None:
    result = await hass.config_entries.flow.async_init(DOMAIN, context={"source": config_entries.SOURCE_USER})
    assert result["type"] is FlowResultType.FORM

    client.status.side_effect = PiCouchConnectionError("nope")
    result = await hass.config_entries.flow.async_configure(result["flow_id"], {"host": "10.0.0.9", "port": 8099})
    assert result["errors"] == {"base": "cannot_connect"}

    client.status.side_effect = None
    result = await hass.config_entries.flow.async_configure(result["flow_id"], {"host": " 10.0.0.9 ", "port": 8099})
    assert result["type"] is FlowResultType.CREATE_ENTRY
    assert result["title"] == "picouch-dev"
    assert result["data"] == {"host": "10.0.0.9", "port": 8099}
    assert result["result"].unique_id == DEVICE_ID


async def test_zeroconf_flow_and_host_update(hass: HomeAssistant, client, entry) -> None:
    result = await hass.config_entries.flow.async_init(
        DOMAIN, context={"source": config_entries.SOURCE_ZEROCONF}, data=zeroconf("192.168.1.50")
    )
    assert result["step_id"] == "zeroconf_confirm"
    result = await hass.config_entries.flow.async_configure(result["flow_id"], {})
    assert result["type"] is FlowResultType.CREATE_ENTRY

    # The same box shows up on a new IP: update the entry instead of adding another.
    created = hass.config_entries.async_entries(DOMAIN)[0]
    result = await hass.config_entries.flow.async_init(
        DOMAIN, context={"source": config_entries.SOURCE_ZEROCONF}, data=zeroconf("192.168.1.77")
    )
    assert result["type"] is FlowResultType.ABORT
    assert result["reason"] == "already_configured"
    assert created.data["host"] == "192.168.1.77"


async def test_zeroconf_ignores_ipv6(hass: HomeAssistant, client) -> None:
    result = await hass.config_entries.flow.async_init(
        DOMAIN, context={"source": config_entries.SOURCE_ZEROCONF}, data=zeroconf("fe80::1")
    )
    assert result["reason"] == "ipv6_not_supported"
