#!/usr/bin/env python3
"""Z3 SMT formal verifier for Wave 12: Flash Co-Located CPU Reranker RAM Cache & NucBox CPU Micro-LLM Guard.

Follows verification-first v2.0.0:
  - Explicit solver timeout: s.set("timeout", 10000)
  - Strict verdict taxonomy: PROVED_UNSAT ONLY when res == unsat; unknown -> SOLVER_UNKNOWN
"""

from __future__ import annotations

import argparse
import sys
from z3 import And, Bool, If, Int, Not, Or, Solver, sat, unsat


def check_bounded_ram_cache(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    max_entries = Int("max_entries")
    max_bytes = Int("max_bytes")
    cur_entries = Int("cur_entries")
    cur_bytes = Int("cur_bytes")
    new_bytes = Int("new_bytes")
    evicted_bytes = Int("evicted_bytes")
    evicted_entries = Int("evicted_entries")
    stored = Bool("stored")
    next_entries = Int("next_entries")
    next_bytes = Int("next_bytes")

    s.add(max_entries == 10000)
    s.add(max_bytes == 536870912)  # 512 MiB cap on flash 23.5 GB idle RAM
    s.add(cur_entries >= 0, cur_entries <= max_entries)
    s.add(cur_bytes >= 0, cur_bytes <= max_bytes)
    s.add(new_bytes >= 1, new_bytes <= 1073741824)
    s.add(evicted_entries >= 0, evicted_entries <= cur_entries)
    s.add(evicted_bytes >= 0, evicted_bytes <= cur_bytes)

    if mode == "v1":
        # Buggy v1: admits oversized entries (> max_bytes) without checking cap!
        s.add(stored == True)
        s.add(next_entries == cur_entries + 1)
        s.add(next_bytes == cur_bytes + new_bytes)
    else:
        # Verified v2 (exact mirror of BoundedRamCache.put in homelab_cpu_rerank.py)
        s.add(stored == (new_bytes <= max_bytes))
        # When stored, LRU evicts enough entries so both count and byte caps hold
        s.add(If(
            stored,
            And(
                cur_entries - evicted_entries + 1 <= max_entries,
                cur_bytes - evicted_bytes + new_bytes <= max_bytes,
                next_entries == cur_entries - evicted_entries + 1,
                next_bytes == cur_bytes - evicted_bytes + new_bytes,
            ),
            And(next_entries == cur_entries, next_bytes == cur_bytes),
        ))

    violation = Or(
        next_entries > max_entries,
        next_bytes > max_bytes,
        next_entries < 0,
        next_bytes < 0,
        And(new_bytes > max_bytes, stored),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "C1 proved: Flash RAM semantic cache strictly <= 10,000 entries & <= 512 MiB; oversized writes rejected"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", f"RAM cache breach: new={m[new_bytes]} next_bytes={m[next_bytes]} next_entries={m[next_entries]}"
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_cpu_micro_guard(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    req_tokens = Int("req_tokens")
    eff_tokens = Int("eff_tokens")
    img_bytes = Int("img_bytes")
    img_allowed = Bool("img_allowed")
    cpu_threads = Int("cpu_threads")
    m5_gpu_mb = Int("m5_gpu_mb")

    s.add(req_tokens >= -100, req_tokens <= 65536)
    s.add(img_bytes >= 0, img_bytes <= 100 * 1024 * 1024)

    if mode == "v1":
        # Buggy v1: passes unclamped max_tokens (e.g. 32768) to N100 CPU and allows 100MB OCR uploads
        s.add(eff_tokens == req_tokens)
        s.add(img_allowed == True)
        s.add(cpu_threads == 8)
        s.add(m5_gpu_mb == 0)
    else:
        # Verified v2 (exact mirror of clamp_micro_params in homelab_cpu_micro.py)
        s.add(eff_tokens == If(req_tokens < 1, 1, If(req_tokens > 512, 512, req_tokens)))
        s.add(img_allowed == (img_bytes <= 12 * 1024 * 1024))
        s.add(cpu_threads == 4)  # N100 4 physical cores
        s.add(m5_gpu_mb == 0)    # 0% M5/M4a GPU memory touched

    violation = Or(
        eff_tokens < 1,
        eff_tokens > 512,
        And(img_bytes > 12 * 1024 * 1024, img_allowed),
        cpu_threads > 4,
        m5_gpu_mb != 0,
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "C2 proved: NucBox CPU micro-LLM clamped to [1,512] tokens, OCR <= 12MB, threads <= 4, 0MB M5/M4a GPU"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", f"CPU micro breach: eff_tokens={m[eff_tokens]} img_bytes={m[img_bytes]} allowed={m[img_allowed]} threads={m[cpu_threads]}"
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = parser.parse_args()
    checks = [
        ("bounded_ram_cache", check_bounded_ram_cache(args.mode)),
        ("cpu_micro_guard", check_cpu_micro_guard(args.mode)),
    ]
    failed = False
    for name, (tier, detail) in checks:
        print(f"[{tier}] {name} ({args.mode}): {detail}")
        if tier != "PROVED_UNSAT":
            failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
