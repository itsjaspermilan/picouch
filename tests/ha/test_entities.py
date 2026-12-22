import copy

import pytest
from homeassistant.components.media_player import ATTR_INPUT_SOURCE, ATTR_MEDIA_SEEK_POSITION, MediaPlayerEntityFeature
from homeassistant.const import ATTR_ENTITY_ID, ATTR_SUPPORTED_FEATURES
from homeassistant.core import HomeAssistant
from homeassistant.exceptions import HomeAssistantError, ServiceValidationError

from .conftest import IDLE_STATE, PLAYING

MP = "media_player.picouch_dev"
REMOTE = "remote.picouch_dev"


async def setup(hass: HomeAssistant, entry) -> None:
    entry.add_to_hass(hass)
    assert await hass.config_entries.async_setup(entry.entry_id)
    await hass.async_block_till_done()


async def push(hass: HomeAssistant, events, type_: str, data) -> None:
    await events.queue.put({"type": type_, "data": data})
    await hass.async_block_till_done()


async def test_idle_then_playing_over_events(hass: HomeAssistant, client, events, entry) -> None:
    await setup(hass, entry)
    state = hass.states.get(MP)
    assert state.state == "idle"
    assert state.attributes["source"] == "PiCouch"
    assert state.attributes["profile"] == "Jasper"
    assert not state.attributes[ATTR_SUPPORTED_FEATURES] & MediaPlayerEntityFeature.PAUSE

    await push(hass, events, "player", PLAYING)
    state = hass.states.get(MP)
    assert state.state == "playing"
    assert state.attributes["media_series_title"] == "American Dad!"
    assert state.attributes["media_season"] == "17"
    assert state.attributes["media_episode"] == "10"
    assert state.attributes["media_position"] == 120
    assert state.attributes["media_content_type"] == "tvshow"
    assert state.attributes[ATTR_SUPPORTED_FEATURES] & MediaPlayerEntityFeature.PAUSE
    stamp = state.attributes["media_position_updated_at"]

    # A TV event mustn't move the position clock.
    await push(hass, events, "cec", {"available": True, "tv": "on", "active": True})
    assert hass.states.get(MP).attributes["media_position_updated_at"] == stamp

    await push(hass, events, "cec", {"available": True, "tv": "standby", "active": False})
    assert hass.states.get(MP).state == "off"
    assert hass.states.get(REMOTE).state == "off"


async def test_music_behind_the_shell(hass: HomeAssistant, client, events, entry) -> None:
    await setup(hass, entry)
    await push(hass, events, "music", {
        "state": "playing", "itemId": "song1", "imageId": "album1", "type": "Audio", "title": "Sweat",
        "artist": "Channel Tres", "album": "Head Rush", "position": 30, "duration": 200,
    })
    state = hass.states.get(MP)
    assert state.state == "playing"
    assert state.attributes["app_name"] == "Music"
    assert state.attributes["media_content_type"] == "music"
    assert state.attributes["media_artist"] == "Channel Tres"
    assert state.attributes["media_album_name"] == "Head Rush"
    assert state.attributes["media_position"] == 30
    entity = hass.data["entity_components"]["media_player"].get_entity(MP)
    assert entity.media_image_url.startswith("http://192.168.1.50:8099/api/images/album1/Primary")

    await push(hass, events, "music", {"state": "idle", "position": 0, "duration": 0})
    assert hass.states.get(MP).state == "idle"


async def test_transport_and_source(hass: HomeAssistant, client, events, entry) -> None:
    await setup(hass, entry)
    await push(hass, events, "player", PLAYING)

    await hass.services.async_call("media_player", "media_pause", {ATTR_ENTITY_ID: MP}, blocking=True)
    client.command.assert_awaited_with("pause")
    await hass.services.async_call(
        "media_player", "media_seek", {ATTR_ENTITY_ID: MP, ATTR_MEDIA_SEEK_POSITION: 300}, blocking=True
    )
    client.command.assert_awaited_with("seek", 300)
    await hass.services.async_call(
        "media_player", "select_source", {ATTR_ENTITY_ID: MP, ATTR_INPUT_SOURCE: "YouTube"}, blocking=True
    )
    client.app.assert_awaited_with("youtube")
    await hass.services.async_call("media_player", "turn_off", {ATTR_ENTITY_ID: MP}, blocking=True)
    client.tv_power.assert_awaited_with(False)


async def test_youtube_is_on(hass: HomeAssistant, client, events, entry) -> None:
    await setup(hass, entry)
    await push(hass, events, "youtube", {"running": True, "visible": True, "loading": False})
    state = hass.states.get(MP)
    assert state.state == "on"
    assert state.attributes["source"] == "YouTube"
    assert hass.states.get(REMOTE).attributes["current_activity"] == "YouTube"


async def test_no_cec_hides_power(hass: HomeAssistant, client, entry) -> None:
    state = copy.deepcopy(IDLE_STATE)
    state["tv"] = {"available": False, "tv": "unknown"}
    client.state.return_value = state
    await setup(hass, entry)
    assert not hass.states.get(MP).attributes[ATTR_SUPPORTED_FEATURES] & MediaPlayerEntityFeature.TURN_OFF
    assert hass.states.get(REMOTE).state == "on"
    with pytest.raises(HomeAssistantError):
        await hass.services.async_call("remote", "turn_off", {ATTR_ENTITY_ID: REMOTE}, blocking=True)


async def test_remote_send_command(hass: HomeAssistant, client, entry) -> None:
    await setup(hass, entry)
    await hass.services.async_call(
        "remote", "send_command", {ATTR_ENTITY_ID: REMOTE, "command": ["down", "OK"], "delay_secs": 0}, blocking=True
    )
    assert [c.args[0] for c in client.key.await_args_list] == ["down", "select"]

    with pytest.raises(ServiceValidationError):
        await hass.services.async_call(
            "remote", "send_command", {ATTR_ENTITY_ID: REMOTE, "command": ["jump"]}, blocking=True
        )

    await hass.services.async_call(
        "remote", "turn_on", {ATTR_ENTITY_ID: REMOTE, "activity": "YouTube"}, blocking=True
    )
    client.tv_power.assert_awaited_with(True)
    client.app.assert_awaited_with("youtube")


async def test_unload(hass: HomeAssistant, client, entry) -> None:
    await setup(hass, entry)
    assert await hass.config_entries.async_unload(entry.entry_id)
    await hass.async_block_till_done()


async def test_serves_the_remote_card(hass: HomeAssistant, hass_client, client, entry) -> None:
    from homeassistant.components.frontend import DATA_EXTRA_MODULE_URL

    await setup(hass, entry)
    urls = [u for u in hass.data[DATA_EXTRA_MODULE_URL].urls if u.startswith("/picouch/")]
    assert len(urls) == 1
    res = await (await hass_client()).get(urls[0])
    assert res.status == 200
    assert "picouch-remote-card" in await res.text()


async def test_volume_over_cec(hass: HomeAssistant, client, events, entry) -> None:
    await setup(hass, entry)
    assert hass.states.get(MP).attributes.get("volume_level") is None
    await push(hass, events, "cec", {**IDLE_STATE["tv"], "volume": 30, "muted": False})
    attrs = hass.states.get(MP).attributes
    assert attrs["volume_level"] == 0.3
    assert attrs["is_volume_muted"] is False

    await hass.services.async_call("media_player", "volume_up", {ATTR_ENTITY_ID: MP}, blocking=True)
    client.key.assert_awaited_with("volumeup")
    client.key.reset_mock()
    await hass.services.async_call(
        "media_player", "volume_mute", {ATTR_ENTITY_ID: MP, "is_volume_muted": False}, blocking=True
    )
    client.key.assert_not_awaited()  # already unmuted; CEC can only toggle
    await hass.services.async_call(
        "media_player", "volume_mute", {ATTR_ENTITY_ID: MP, "is_volume_muted": True}, blocking=True
    )
    client.key.assert_awaited_with("mute")
