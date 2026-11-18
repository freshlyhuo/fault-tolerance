from __future__ import annotations

import importlib.util
import sys
import types
import unittest
from pathlib import Path
from typing import Any


def load_app_module() -> types.ModuleType:
    fake_vsoa = types.ModuleType("vsoa")
    fake_vsoa.METHOD_SET = 1
    fake_vsoa.Server = object
    sys.modules.setdefault("vsoa", fake_vsoa)

    app_path = Path(__file__).parent / "rootfs" / "apps" / "main.py"
    spec = importlib.util.spec_from_file_location("fault_repair_app", app_path)
    if spec is None or spec.loader is None:
        raise RuntimeError(f"failed to load {app_path}")

    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    spec.loader.exec_module(module)
    return module


class FakeClient:
    def __init__(self) -> None:
        self.calls: list[tuple[int, dict[str, Any], int]] = []

    def reply(self, seqno: int, payload: dict[str, Any], status: int = 0) -> bool:
        self.calls.append((seqno, payload, status))
        return True


class FakeRequest:
    seqno = 42


class ReplyPayloadTest(unittest.TestCase):
    def test_build_reply_payload_uses_object_param(self) -> None:
        app = load_app_module()

        body = {"ok": True, "data": {"sent": True, "bytes": 15}}

        self.assertEqual(app.build_reply_payload(body), {"param": body})

    def test_reply_sends_json_object_as_param(self) -> None:
        app = load_app_module()
        client = FakeClient()
        body = {"ok": True, "data": {"sent": True, "bytes": 15}}

        app.Service._reply(client, FakeRequest(), body)

        self.assertEqual(client.calls, [(42, {"param": body}, 0)])


if __name__ == "__main__":
    unittest.main()
