"""Unit tests for HomelabOS v2 unified MCP gateway & safety guardrails."""
from __future__ import annotations

import json
import unittest
from unittest import mock

from bridge import adapters_fnos, adapters_k3s, adapters_ops, unified_mcp


class UnifiedMCPTests(unittest.TestCase):
    def test_initialize_and_tools_list_merges_remote_and_local(self) -> None:
        init = unified_mcp.handle_message(
            {"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-03-26"}}
        )
        assert init is not None
        self.assertEqual(init["result"]["serverInfo"]["name"], "homelab-os-unified")

        fake_remote = [{"name": "homelab_overview", "description": "router", "inputSchema": {"type": "object"}}]
        with mock.patch("bridge.remote_mcp.fetch_remote_tools", return_value=(fake_remote, None)):
            res = unified_mcp.handle_message({"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": {}})
        assert res is not None
        names = [t["name"] for t in res["result"]["tools"]]
        self.assertIn("homelab_overview", names)
        self.assertIn("fnos_status", names)
        self.assertIn("k3s_overview", names)
        self.assertIn("thermal_status", names)
        self.assertIn("ops_tri_layer_status", names)

    def test_tools_list_degrades_gracefully_when_remote_offline(self) -> None:
        with mock.patch("bridge.remote_mcp.fetch_remote_tools", return_value=([], "timeout")):
            res = unified_mcp.handle_message({"jsonrpc": "2.0", "id": 3, "method": "tools/list", "params": {}})
        assert res is not None
        names = [t["name"] for t in res["result"]["tools"]]
        self.assertEqual(len(names), len(unified_mcp.LOCAL_TOOL_SPECS))

    def test_security_guardrails_block_m2_and_destructive_ops(self) -> None:
        # M2 blocked in thermal & ops
        for name, args in [
            ("thermal_status", {"host": "m2"}),
            ("thermal_set_policy", {"host": "m2", "thermal": "server_balanced"}),
            ("ops_tri_layer_status", {"only": "m5,m2"}),
            ("ops_ego_check", {"node": "m2"}),
            # Protected K3s namespace blocked
            ("k3s_rollout_restart", {"namespace": "kube-system", "deployment": "coredns"}),
            ("k3s_rollout_restart", {"namespace": "longhorn-system", "deployment": "engine"}),
            # Destructive docker action blocked
            ("fnos_docker_action", {"profile": "ha500", "container": "memfw-ollama", "action": "rm"}),
            # Path traversal blocked
            ("fnos_files", {"profile": "ha500", "path": "/vol1/../../etc/passwd"}),
            # Unknown fnOS profile blocked
            ("fnos_status", {"profile": "evil;rm"}),
        ]:
            res = unified_mcp.handle_message(
                {"jsonrpc": "2.0", "id": 9, "method": "tools/call", "params": {"name": name, "arguments": args}}
            )
            assert res is not None
            self.assertTrue(res["result"]["isError"], f"Expected error for {name}({args})")

    def test_fnos_docker_graceful_non_docker_nas(self) -> None:
        with mock.patch("bridge.adapters_fnos.run_fnos", side_effect=RuntimeError("errno 266240 dockermgr")):
            out = adapters_fnos.fnos_docker_ls("gen8")
        self.assertFalse(out["available"])
        self.assertEqual(out["containers"], [])

    def test_remote_tool_forwards_to_n100(self) -> None:
        fake = {"jsonrpc": "2.0", "id": 7, "result": {"content": [{"type": "text", "text": "{}"}], "isError": False}}
        with mock.patch("bridge.remote_mcp.call_remote_rpc", return_value=fake) as m:
            res = unified_mcp.handle_message(
                {"jsonrpc": "2.0", "id": 7, "method": "tools/call", "params": {"name": "homelab_overview", "arguments": {}}}
            )
        self.assertEqual(res, fake)
        m.assert_called_once()


if __name__ == "__main__":
    unittest.main()
