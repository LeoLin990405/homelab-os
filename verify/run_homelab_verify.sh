#!/usr/bin/env bash
set -euo pipefail

export PATH="$HOME/.elan/bin:$HOME/.local/bin:/opt/homebrew/bin:$PATH"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "=== [1/4] Z3 SMT: models_scheduler v2.0 (UNSAT proofs) ==="
uv run --project /Users/leo/.gemini/antigravity/scratch/verify-lab python verify/verify_models_scheduler.py --mode v2

echo "=== [2/4] Safeops Guardrails v2.0 (0 bypasses) ==="
uv run --project /Users/leo/.gemini/antigravity/scratch/verify-lab python verify/verify_safeops_guard.py --mode v2

echo "=== [3/4] Hypothesis + pytest: live ~/bin/homelab-cooler v2.0 ==="
uv run --project /Users/leo/.gemini/antigravity/scratch/verify-lab pytest -q verify/test_cooler_v2.py

echo "=== [4/4] Quint + TLA+ TLC: Dual-Cooling Governor v2.0 (Exhaustive Model Check) ==="
quint typecheck verify/cooling_governor_v2.qnt
for inv in invDewSafeZeroTEC invEmergencyThermalProtection invNoMaxFanLatch; do
  quint run verify/cooling_governor_v2.qnt --invariant="$inv" --max-samples=500 --max-steps=20 --verbosity=1
done
tlc -cleanup -workers auto -config verify/CoolingGovernorV2.cfg verify/CoolingGovernorV2.tla | tail -n 10

echo "ALL HOMELAB OS FORMAL VERIFICATION CHECKS PASSED (UNSAT / 0 VIOLATIONS)!"
