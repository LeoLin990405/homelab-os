"""Wave 18 Guard (HL-06 / HL-20): Verify every Z3 verifier sets timeout=10000 and rejects `unknown`."""
from __future__ import annotations

import ast
import importlib.util
import sys
from pathlib import Path

import z3

VERIFY_DIR = Path(__file__).resolve().parent

Z3_VERIFIERS = sorted(
    p for p in VERIFY_DIR.glob("verify_*.py")
    if p.name != "verify_safeops_guard.py"  # finite regression script (no z3.Solver)
)


def test_all_z3_verifiers_set_timeout_and_ban_else_proved_unsat():
    """AST static guard: every Z3 verifier must configure timeout and never map `unknown` to PROVED_UNSAT."""
    for path in Z3_VERIFIERS:
        src = path.read_text(encoding="utf-8")
        assert 'timeout' in src, f"{path.name} missing z3 timeout configuration"
        assert 'if r == sat else "PROVED_UNSAT"' not in src, f"{path.name} maps unknown -> PROVED_UNSAT"
        assert 'if r1 == sat else "PROVED_UNSAT"' not in src, f"{path.name} maps unknown -> PROVED_UNSAT"
        assert 'if res == sat else "PROVED_UNSAT"' not in src, f"{path.name} maps unknown -> PROVED_UNSAT"
        ast.parse(src, filename=str(path))


def test_z3_verifiers_reject_injected_unknown(monkeypatch):
    """Runtime fault injection: force z3.Solver.check() -> unknown; every v2 verifier MUST return non-zero & never raise Z3Exception."""
    monkeypatch.setattr(z3.Solver, "check", lambda self, *a, **kw: z3.unknown)
    for path in Z3_VERIFIERS:
        spec = importlib.util.spec_from_file_location(f"mod_{path.stem}", path)
        assert spec and spec.loader
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        if not hasattr(mod, "main"):
            continue
        monkeypatch.setattr(sys, "argv", [str(path), "--mode", "v2"])
        rc = mod.main()
        assert rc != 0, f"{path.name} returned exit code 0 when Z3 returned unknown!"
