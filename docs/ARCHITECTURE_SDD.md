# HomeLab OS — SDD / VF / TDD / EDD / AIDD Architecture Charter

## 1. Library-First Composition Mandate (Non-Negotiable)

**Do NOT hand-roll solved infrastructure primitives.** Compose battle-tested, zero-CGO / lightweight open-source libraries via thin, formally verified domain adapters:

| Capability | Composed Third-Party Library | Role in HomeLab OS |
| --- | --- | --- |
| Embedded SQLite WAL Store & Event Store | `modernc.org/sqlite@v1.64.0` | Dual-DB config/metrics + dedicated `homelab-workqueue.db` |
| Backend Circuit Breakers | `github.com/sony/gobreaker/v2@v2.4.0` | 8-backend `Closed → Open → HalfOpen` failover |
| Jittered Exponential Backoff | `github.com/cenkalti/backoff/v4@v4.3.0` | Thundering-herd-free task retry scheduling |
| Per-Lane Token Bucket QoS | `golang.org/x/time/rate@v0.16.0` | 5-lane rate/burst shaping & Video Boost throttling |
| Bounded Expirable LRU Cache | `github.com/hashicorp/golang-lru/v2@v2.0.7` | 4,096-entry 15m TTL fast-path idempotency dedup |
| Collision-Free IDs | `github.com/google/uuid@v1.6.0` | Job & correlation IDs |
| GeoIP / Speedtest | `github.com/oschwald/maxminddb-golang/v2`, `github.com/showwin/speedtest-go` | Routing purity & WAN throughput |
| Frontend Accessible Primitives | `radix-ui`, `cmdk`, `sonner`, `vaul`, `tailwindcss` | Zero hand-rolled modals/toasts/command palettes |
| AI / OCR / Rerank Engines | `oMLX`, `llama.cpp`, `Ollama`, `RapidOCR`, `Apple Vision ANE` | Hardware-native inference & media acceleration |
| Formal Verification Stack | `Z3`, `Hypothesis`, `Quint`, `TLA+ TLC` (`verify-first`) | Machine-checkable invariants across Waves 1–18 |

## 2. Five-Layer Engineering Flywheel

1. **SDD (Specification-Driven Development)** — `verify/spec.md` + this charter define hard invariants, bounded invariants, explicit assumptions, unverified boundaries, and non-goals before code changes.
2. **Verification-First (Waves 1–18)** — Every critical ~10% control algorithm (scheduler slots, GPU arbiter, cooling governor, firewall rollback, elastic auto-sleep, Kleppmann fencing, transactional task+event commit, library composition bounds) is proved via Z3 (`PROVED_UNSAT` with strict 3-state `SOLVER_UNKNOWN` rejection & timeouts), Hypothesis (`FUZZED_ZERO_VIOLATIONS`), Quint v1/v2 (`[WITN]` + `[PASS]`), and TLA+ TLC (`MODEL_CHECKED_EXHAUSTIVE`).
3. **TDD (Test-Driven Development)** — Cross-language counterexamples are welded into native Go (`go test -race`, `go test -fuzz`, `TestArch*`) and Node/TS tests.
4. **EDD (Evaluation-Driven Development)** — Frozen ground-truth benchmark suite (`verify/edd_dataset.json` + `verify/edd_benchmark.py` → `verify/edd_report.json`) empirically scores what math cannot prove:
   - RAG Reranker `NDCG@3 >= 0.95`, `Top-1 == 1.00`, `P95 <= 1200 ms` on `flash:18120` (strict unique-index full-ground-truth IDCG)
   - Micro-LLM strict full-JSON schema validity `== 1.00` & exact severity accuracy `== 1.00` on `nucbox:18125`
   - 5-Canonical-Lane WorkQueue & Video Boost soft-pause preemption SLA (`100%` pass) on `n100`
   - Post-burst ECO thermal & mechanical HDD standby compliance
5. **AIDD (AI-Driven Development)** — Every iteration logs counterexamples, assumptions, boundaries, and lessons to `~/.local/share/verification-first/ledger.jsonl` via `verify-first log` and feeds improvements back into future waves.

## 3. Non-Goals & Unverified Boundaries

- No heavy JVM/Kafka/PostgreSQL daemons on OpenWrt `n100` router.
- Physical PSU/BIOS WoL packet delivery, external ISP/CDN 4K/8K bandwidth fluctuations, and abrupt power-loss fsync under `synchronous=NORMAL` remain outside formal solver scope and are guarded operationally via telemetry + monitoring.
