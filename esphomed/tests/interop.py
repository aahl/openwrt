#!/usr/bin/env python3
"""Interoperability test: connect to esphomed with the real Home Assistant
client library (aioesphomeapi) over Noise encryption."""

from __future__ import annotations

import argparse
import asyncio
import os
import sys

import yaml
from aioesphomeapi import APIClient, RequiresEncryptionAPIError


async def run(args: argparse.Namespace) -> None:
    with open(args.config) as f:
        cfg = yaml.safe_load(f)
    address, port = args.address.rsplit(":", 1)

    # Reproduce HA's first config-flow probe: unencrypted connection must be
    # rejected with a Noise frame so HA switches to the encryption-key step.
    probe = APIClient(address, int(port), "", noise_psk=None)
    try:
        await probe.connect()
        raise AssertionError("plaintext probe should require encryption")
    except RequiresEncryptionAPIError:
        pass
    finally:
        if probe.is_connected:
            await probe.disconnect()

    client = APIClient(
        address,
        int(port),
        "",
        noise_psk=cfg["encryption_key"],
        expected_name=cfg["name"],
    )
    await client.connect()
    entities = []
    states: dict[int, object] = {}
    try:
        info = await client.device_info()
        assert info.name == cfg["name"], f"unexpected name {info.name!r}"
        assert info.friendly_name == cfg["friendly_name"], info.friendly_name
        assert info.model == cfg["model"], info.model
        assert info.mac_address.upper() == cfg["mac"].upper(), info.mac_address
        assert info.api_encryption_supported, "device should advertise Noise support"

        entities, _services = await client.list_entities_services()
        assert len(entities) == 27, f"expected 27 entities, got {len(entities)}"
        for required in ("battery_level", "uptime", "cpu_temperature", "lte_rsrp", "operator", "wwan_connected", "wifi_ap_up", "restart_system", "restart_wifi"):
            assert any(getattr(e, "object_id", "") == required for e in entities), f"missing entity {required}"

        def on_state(state):
            states[state.key] = state

        client.subscribe_states(on_state)

        # Buttons are command-only entities and never report state.
        stateful = [e for e in entities if type(e).__name__ != "ButtonInfo"]

        uptime_key = by_key_key(entities, "uptime") if os.path.exists("/proc/uptime") else None
        deadline = asyncio.get_running_loop().time() + 5.0
        while asyncio.get_running_loop().time() < deadline:
            states_ready = len(states) >= len(stateful)
            uptime_ready = uptime_key is None or (
                uptime_key in states and not getattr(states[uptime_key], "missing_state", True)
            )
            if states_ready and uptime_ready:
                break
            await asyncio.sleep(0.1)
        assert len(states) >= len(stateful), f"got states for {len(states)}/{len(stateful)} entities"

        # Require host data only where the Linux procfs/sysfs fixtures exist.
        if uptime_key is not None:
            uptime = states[uptime_key]
            assert not getattr(uptime, "missing_state", True), "uptime should be available on Linux"

        caps = await client.device_capabilities()
        assert caps is not None

        print(f"interop ok: {len(entities)} entities, {len(states)} states")
    finally:
        if client.is_connected:
            await client.disconnect()


def by_key_key(entities, object_id: str) -> int:
    for e in entities:
        if getattr(e, "object_id", "") == object_id:
            return e.key
    raise KeyError(object_id)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--config", default="tests/testdata/config.yaml")
    parser.add_argument("--address", default="127.0.0.1:16053")
    args = parser.parse_args()
    try:
        asyncio.run(run(args))
    except Exception as exc:  # noqa: BLE001
        print(f"interop FAILED: {type(exc).__name__}: {exc}", file=sys.stderr)
        raise
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
