"""Wave 18 Regression Tests for Edge Python Scripts (HL-02, HL-15, HL-16)."""
from __future__ import annotations

import importlib.util
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent


def _load_script(name: str):
    p = ROOT / "scripts" / f"{name}.py"
    spec = importlib.util.spec_from_file_location(f"mod_{name}", p)
    assert spec and spec.loader
    mod = importlib.util.module_from_spec(spec)
    sys.modules[f"mod_{name}"] = mod
    spec.loader.exec_module(mod)
    return mod


def test_hl02_nucbox_boost_write_failure_reports_degraded_and_actual_readback(tmp_path, monkeypatch):
    mod = _load_script("nucbox_cpu_boost")
    pstate = tmp_path / "intel_pstate"
    pstate.mkdir()
    nt_file = pstate / "no_turbo"
    mp_file = pstate / "max_perf_pct"
    nt_file.write_text("0\n")
    mp_file.write_text("95\n")

    monkeypatch.setattr(mod, "STATE_DIR", tmp_path)
    monkeypatch.setattr(mod, "LEASES_FILE", tmp_path / "leases.json")
    monkeypatch.setattr(mod, "PSTATE", pstate)
    monkeypatch.setattr(mod, "pkg_temp_c", lambda: 82.5)
    monkeypatch.setattr(mod, "max_nvme_temp_c", lambda: 60.0)
    monkeypatch.setattr(mod, "avg_freq_mhz", lambda: 3200)
    monkeypatch.setattr(mod, "_set_profile", lambda name: (True, None))

    orig_write = Path.write_text

    def fail_no_turbo_write(self, data, *a, **kw):
        if self == nt_file:
            raise OSError("EACCES simulated sysfs error")
        return orig_write(self, data, *a, **kw)

    monkeypatch.setattr(Path, "write_text", fail_no_turbo_write)
    res = mod._apply({"l1": {"expiresAt": time.time() + 600, "pct": 95}})
    assert res["ok"] is False
    assert res["degraded"] is True
    assert res["no_turbo"] == "0"
    assert res["thermal_throttled"] is False
    assert res["thermal_throttle_requested"] is True
    assert any("no_turbo" in e for e in res["errors"])


def test_hl02_flash_boost_write_failure_reports_error(tmp_path, monkeypatch):
    mod = _load_script("flash_cpu_boost")
    pstate = tmp_path / "intel_pstate"
    pstate.mkdir()
    for fname, val in (("no_turbo", "0"), ("max_perf_pct", "90"), ("energy_efficiency", "0")):
        (pstate / fname).write_text(f"{val}\n")

    monkeypatch.setattr(mod, "STATE_DIR", tmp_path)
    monkeypatch.setattr(mod, "LEASE_DIR", tmp_path / "leases")
    monkeypatch.setattr(mod, "PSTATE", pstate)
    monkeypatch.setattr(mod, "pkg_temp_c", lambda: 83.0)
    monkeypatch.setattr(mod, "max_nvme_temp_c", lambda: 50.0)

    orig_write = Path.write_text

    def fail_nt(self, data, *a, **kw):
        if self == pstate / "no_turbo":
            raise PermissionError("simulated sysfs read-only")
        return orig_write(self, data, *a, **kw)

    monkeypatch.setattr(Path, "write_text", fail_nt)
    mode, active, throttled, errors = mod.prune_and_apply(time.time())
    assert throttled is True
    assert any("no_turbo" in e for e in errors)
    assert mod.read_sysfs("no_turbo") == "0"


def test_hl15_hdd_failed_standby_does_not_mark_standby_and_retries_quickly(tmp_path, monkeypatch):
    mod = _load_script("fleet_hdd_idle_standby")
    state_dir = tmp_path / "state"
    state_dir.mkdir()
    sys_block = tmp_path / "sys_block"
    sda_q = sys_block / "sda" / "queue"
    sda_q.mkdir(parents=True)
    (sda_q / "rotational").write_text("1\n")
    (sys_block / "sda" / "size").write_text("200000000\n")

    # Seed state at t=0 (active), now simulate t=600 with failed hdparm
    (state_dir / "sda").write_text("100+50 0 active 0\n")

    monkeypatch.setattr(mod, "STATE_DIR", state_dir)
    monkeypatch.setattr(mod, "read_diskstats", lambda: {"sda": (100, 50)})
    monkeypatch.setattr(mod, "mdstat_busy", lambda: False)
    monkeypatch.setattr(mod, "issue_standby", lambda dev: False)
    monkeypatch.setattr(mod, "time", type("T", (), {"time": staticmethod(lambda: 600)})())
    orig_glob = Path.glob

    def fake_glob(self, pattern):
        if str(self) == "/sys/block" and pattern == "sd*":
            return [sys_block / "sda"]
        return orig_glob(self, pattern)

    monkeypatch.setattr(Path, "glob", fake_glob)
    monkeypatch.setattr(subprocess, "run", lambda *a, **kw: subprocess.CompletedProcess(a, 0))

    rc = mod.main()
    assert rc == 1
    parts = (state_dir / "sda").read_text().strip().split()
    assert parts[2] != "standby", f"Failed hdparm must not record standby: {parts}"

    # Verify next tick (t=660) immediately retries standby instead of waiting 600s!
    action, next_flag, _, _ = mod.evaluate_hdd_idle_step(
        100, 50, 100, 50, int(parts[1]), parts[2], int(parts[3]), 660, False, 300, 600, 32
    )
    assert action == "standby"


def test_hl16_local_pipeline_stage_timeout_returns_stage_result_exit_124(tmp_path, monkeypatch):
    mod = _load_script("homelab_pipeline")
    monkeypatch.setattr(sys, "platform", "darwin")

    def fake_run(*a, **kw):
        raise subprocess.TimeoutExpired(cmd="sleep 10", timeout=1, output="partial out", stderr="partial err")

    monkeypatch.setattr(subprocess, "run", fake_run)
    st = mod.PipelineStage(name="macos-unit", cmd="sleep 10", os="macos", timeout=1)
    res = mod.run_one_stage(st, tmp_path, "demo", "pipe_1", "test", False, 0.0, True)
    assert res.status == "fail"
    assert res.exit_code == 124
    assert "TIMEOUT" in res.summary
    assert "partial out" in res.output_tail
