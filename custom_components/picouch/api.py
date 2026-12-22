"""Small client for PiCouch's local HTTP + WebSocket API."""

from __future__ import annotations

import asyncio
from collections.abc import AsyncIterator
from typing import Any

import aiohttp

TIMEOUT = aiohttp.ClientTimeout(total=10)


class PiCouchError(Exception):
    """PiCouch answered, but refused the request."""


class PiCouchConnectionError(PiCouchError):
    """PiCouch could not be reached."""


class PiCouchClient:
    """Talks to one PiCouch device."""

    def __init__(self, session: aiohttp.ClientSession, host: str, port: int) -> None:
        self._session = session
        self.host = host
        self.port = port
        if ":" in host and not host.startswith("["):
            host = f"[{host}]"
        self.base_url = f"http://{host}:{port}"

    async def _request(self, method: str, path: str, body: dict[str, Any] | None = None) -> Any:
        try:
            async with self._session.request(
                method, self.base_url + path, json=body, timeout=TIMEOUT
            ) as resp:
                if resp.status >= 400:
                    try:
                        message = (await resp.json()).get("error", resp.reason)
                    except (aiohttp.ContentTypeError, ValueError):
                        message = resp.reason
                    raise PiCouchError(f"{message} (HTTP {resp.status})")
                if resp.status == 204 or resp.content_type != "application/json":
                    return None
                return await resp.json()
        except (aiohttp.ClientError, asyncio.TimeoutError) as err:
            raise PiCouchConnectionError(f"Can't reach PiCouch at {self.base_url}: {err}") from err

    async def status(self) -> dict[str, Any]:
        """Identity and version; used to validate a host."""
        return await self._request("GET", "/api/status")

    async def state(self) -> dict[str, Any]:
        """Everything a controller needs: app, player, YouTube, TV and profile."""
        return await self._request("GET", "/api/state")

    async def key(self, key: str) -> None:
        await self._request("POST", "/api/input", {"key": key})

    async def command(self, command: str, position: float | None = None) -> None:
        body: dict[str, Any] = {"command": command}
        if position is not None:
            body["position"] = position
        await self._request("POST", "/api/player/command", body)

    async def app(self, app: str) -> None:
        await self._request("POST", "/api/app", {"app": app})

    async def tv_power(self, on: bool) -> None:
        await self._request("POST", "/api/tv/power", {"on": on})

    def image_url(self, item_id: str, kind: str = "Primary", width: int = 600) -> str:
        return f"{self.base_url}/api/images/{item_id}/{kind}?w={width}"

    async def events(self) -> AsyncIterator[dict[str, Any]]:
        """Yield live events until the connection drops."""
        try:
            async with self._session.ws_connect(
                self.base_url + "/api/events", heartbeat=30, timeout=aiohttp.ClientWSTimeout(ws_close=10)
            ) as ws:
                async for msg in ws:
                    if msg.type == aiohttp.WSMsgType.TEXT:
                        try:
                            data = msg.json()
                        except ValueError:
                            continue
                        if isinstance(data, dict):
                            yield data
                    elif msg.type in (aiohttp.WSMsgType.CLOSED, aiohttp.WSMsgType.ERROR):
                        break
        except (aiohttp.ClientError, asyncio.TimeoutError) as err:
            raise PiCouchConnectionError(str(err)) from err
