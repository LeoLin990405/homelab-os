"""Hypothesis property fuzzing (FUZZED_ZERO_VIOLATIONS) for:
  1. MCP scope / dispatch / header-decoding guards (all 84 catalog + spoke tools parsed directly from Go source)
  2. AI-Assets hybrid recall scoring floats, NaN/Inf vectors, tie symmetry, and monotonicity
  3. Traffic counter wraparound, IEEE-754 float64-to-int64 overflow, and float64-to-uint64 underflow
"""

from __future__ import annotations

import base64
import math
import pathlib
import re
import urllib.parse
from hypothesis import given, settings, strategies as st

REPO_ROOT = pathlib.Path(__file__).resolve().parent.parent
MCP_DIR = REPO_ROOT / "agent" / "internal" / "mcp"

MAX_INT64 = (1 << 63) - 1
MAX_UINT64 = (1 << 64) - 1
MAX_SAFE_FLOAT_FOR_INT64 = float(1 << 63)  # exact 2^63; any float >= this overflows int64


# ---------------------------------------------------------------------------
# Helpers mirroring v2 Go guards (plus direct source parsing of MCP catalog)
# ---------------------------------------------------------------------------

def _load_live_mcp_catalog() -> tuple[list[tuple[str, str, bool]], list[tuple[str, str, str, bool]]]:
    """Parse allTools and spokeTools directly from live Go production files."""
    cat_src = (MCP_DIR / "tools_catalog.go").read_text(encoding="utf-8")
    all_tools = []
    for scope, name, annot in re.findall(r'defTool\(([^,]+),\s*"([^"]+)".*?(roAnnot|writeAnnot)', cat_src, re.S):
        all_tools.append((scope.strip(), name, annot == "roAnnot"))

    sp_src = (MCP_DIR / "spoke_tools.go").read_text(encoding="utf-8")
    spoke_tools = []
    for scope, action, tier, name, ro in re.findall(
        r'scope:\s*([^,]+),\s*action:\s*"([^"]+)",\s*tier:\s*"([^"]+)".*?Name:\s*"([^"]+)".*?"readOnlyHint":\s*(true|false)',
        sp_src,
        re.S,
    ):
        spoke_tools.append((scope.strip(), name, tier, ro == "true"))
    return all_tools, spoke_tools


ALL_TOOLS_LIVE, SPOKE_TOOLS_LIVE = _load_live_mcp_catalog()


def mcp_token_can_use_scope(token_scopes: set[str], required_scope: str) -> bool:
    if not token_scopes:
        return False
    if required_scope == '"any"' or required_scope == "any":
        return ("read" in token_scopes) or ("registry:write" in token_scopes)
    mapping = {
        "auth.ScopeRead": "read",
        "auth.ScopeRegistryWrite": "registry:write",
        "auth.ScopeOps": "ops",
        "auth.ScopeSpoke": "spoke",
    }
    norm = mapping.get(required_scope, required_scope)
    return norm in token_scopes


def mcp_call_allowed_v2(token_scopes: set[str], tool_name: str, required_scope: str, reindex: bool = False) -> bool:
    if not mcp_token_can_use_scope(token_scopes, required_scope):
        return False
    if tool_name == "homelab_ai_assets_recall" and reindex and "ops" not in token_scopes:
        return False
    return True


def decode_mcp_name_header_v2(raw: str) -> tuple[str | None, bool]:
    prefix, suffix = "=?base64?", "?="
    if raw.startswith(prefix):
        if not raw.endswith(suffix) or len(raw) < len(prefix) + len(suffix):
            return None, False
        payload = raw[len(prefix) : len(raw) - len(suffix)]
        try:
            decoded_bytes = base64.b64decode(payload.encode("ascii"), validate=True)
            decoded = decoded_bytes.decode("utf-8")
        except Exception:
            return None, False
        return decoded, True
    try:
        # Strict percent-decoding matching Go url.PathUnescape + utf8.ValidString
        if re.search(r"%(?![0-9A-Fa-f]{2})", raw):
            return None, False
        decoded_bytes = urllib.parse.unquote_to_bytes(raw)
        decoded = decoded_bytes.decode("utf-8")
    except Exception:
        return None, False
    return decoded, True


def cosine_sim_v2(a: list[float], b: list[float]) -> float:
    if len(a) == 0 or len(a) != len(b):
        return 0.0
    dot = na = nb = 0.0
    for fa, fb in zip(a, b):
        if math.isnan(fa) or math.isinf(fa) or math.isnan(fb) or math.isinf(fb):
            return 0.0
        dot += fa * fb
        na += fa * fa
        nb += fb * fb
    if not (na > 0.0 and nb > 0.0) or math.isinf(na) or math.isinf(nb):
        return 0.0
    res = dot / (math.sqrt(na) * math.sqrt(nb))
    if math.isnan(res) or math.isinf(res):
        return 0.0
    return max(-1.0, min(1.0, res))


def sanitize_unit_score(v: float) -> float:
    if math.isnan(v) or math.isinf(v) or v <= 0.0:
        return 0.0
    if v >= 1.0:
        return 1.0
    return v


def competition_ranks_v2(scores: list[float]) -> list[int]:
    n = len(scores)
    order = sorted(range(n), key=lambda i: (-scores[i], i))
    ranks = [0] * n
    for pos, idx in enumerate(order):
        if pos > 0 and scores[idx] == scores[order[pos - 1]]:
            ranks[idx] = ranks[order[pos - 1]]
        else:
            ranks[idx] = pos
    return ranks


def hybrid_base_scores_v2(sem_scores: list[float], lex_scores: list[float]) -> list[float]:
    sems = [sanitize_unit_score(x) for x in sem_scores]
    lexs = [sanitize_unit_score(x) for x in lex_scores]
    sem_r = competition_ranks_v2(sems)
    lex_r = competition_ranks_v2(lexs)
    out = []
    for i in range(len(sems)):
        rrf = 0.0
        if sems[i] > 0.0:
            rrf += 1.0 / (20.0 + sem_r[i] + 1.0)
        if lexs[i] > 0.0:
            rrf += 1.0 / (20.0 + lex_r[i] + 1.0)
        out.append(0.58 * sems[i] + 0.27 * lexs[i] + 0.15 * min(1.0, rrf * 12.0))
    return out


def safe_rate_int64_v2(delta: int, dt: float) -> int:
    if not (dt > 0.0) or math.isinf(dt):
        return 0
    v = round(float(delta) / dt)
    if v <= 0:
        return 0
    if float(v) >= MAX_SAFE_FLOAT_FOR_INT64:
        return MAX_INT64
    return int(v)


def append_rate_v2(dt: float, tx: int, rx: int, prev_tx: int, prev_rx: int) -> tuple[int, int] | None:
    if not (0.2 <= dt <= 6.0) or tx < prev_tx or rx < prev_rx:
        return None
    return safe_rate_int64_v2(tx - prev_tx, dt), safe_rate_int64_v2(rx - prev_rx, dt)


def proportional_share_v2(total: int, num: int, den: int) -> int:
    if total == 0 or den == 0 or num == 0:
        return 0
    if num >= den:
        return total
    share = int(float(total) * (float(num) / float(den)))
    if share > total:
        return total
    return share


# ---------------------------------------------------------------------------
# 1. MCP Scope & Protocol Header Fuzzing
# ---------------------------------------------------------------------------

def test_live_mcp_catalog_read_only_never_grants_mutating_tools():
    assert len(ALL_TOOLS_LIVE) + len(SPOKE_TOOLS_LIVE) == 84
    read_only = {"read"}
    for scope, name, is_ro in ALL_TOOLS_LIVE:
        if not is_ro:
            assert not mcp_call_allowed_v2(read_only, name, scope), f"read token allowed mutating tool {name}"
    for scope, name, tier, is_ro in SPOKE_TOOLS_LIVE:
        if not is_ro or tier in ("L1", "L2"):
            assert not mcp_call_allowed_v2(read_only, name, scope), f"read token allowed spoke mutating tool {name}"
    # Reindex on homelab_ai_assets_recall must be denied for read-only token, allowed for read+ops
    assert not mcp_call_allowed_v2({"read"}, "homelab_ai_assets_recall", "auth.ScopeRead", reindex=True)
    assert mcp_call_allowed_v2({"read", "ops"}, "homelab_ai_assets_recall", "auth.ScopeRead", reindex=True)


@settings(max_examples=300)
@given(
    scopes=st.sets(st.sampled_from(["read", "registry:write", "ops", "spoke", "admin", ""]), max_size=4),
    reindex=st.booleans(),
)
def test_mcp_scope_matrix_fuzz(scopes, reindex):
    for scope, name, is_ro in ALL_TOOLS_LIVE:
        allowed = mcp_call_allowed_v2(scopes, name, scope, reindex=reindex)
        if allowed:
            if not is_ro:
                assert ("ops" in scopes) or ("registry:write" in scopes)
            if name == "homelab_ai_assets_recall" and reindex:
                assert "ops" in scopes
    for scope, name, tier, is_ro in SPOKE_TOOLS_LIVE:
        allowed = mcp_call_allowed_v2(scopes, name, scope)
        if allowed and (not is_ro or tier in ("L1", "L2")):
            assert "ops" in scopes


@settings(max_examples=300)
@given(raw=st.text(min_size=0, max_size=120))
def test_mcp_name_header_decoder_always_returns_valid_utf8(raw):
    decoded, ok = decode_mcp_name_header_v2(raw)
    if ok:
        assert decoded is not None
        decoded.encode("utf-8")


@settings(max_examples=200)
@given(bad_bytes=st.binary(min_size=1, max_size=16).filter(lambda b: _is_invalid_utf8(b)))
def test_mcp_name_header_rejects_invalid_utf8_in_both_encodings(bad_bytes):
    pct = "".join(f"%{b:02X}" for b in bad_bytes)
    b64 = "=?base64?" + base64.b64encode(bad_bytes).decode("ascii") + "?="
    assert decode_mcp_name_header_v2(pct) == (None, False)
    assert decode_mcp_name_header_v2(b64) == (None, False)


def _is_invalid_utf8(b: bytes) -> bool:
    try:
        b.decode("utf-8")
        return False
    except UnicodeDecodeError:
        return True


# ---------------------------------------------------------------------------
# 2. AI-Assets Recall Float, Monotonicity & Symmetry Fuzzing
# ---------------------------------------------------------------------------

@settings(max_examples=300)
@given(
    n=st.integers(min_value=1, max_value=16),
    vals_a=st.lists(
        st.one_of(
            st.just(float("nan")),
            st.just(float("inf")),
            st.just(float("-inf")),
            st.floats(min_value=-1e18, max_value=1e18),
        ),
        min_size=1,
        max_size=16,
    ),
    vals_b=st.lists(
        st.one_of(
            st.just(float("nan")),
            st.just(float("inf")),
            st.just(float("-inf")),
            st.floats(min_value=-1e18, max_value=1e18),
        ),
        min_size=1,
        max_size=16,
    ),
)
def test_aiassets_cosine_sim_always_finite_and_bounded(n, vals_a, vals_b):
    m = min(n, len(vals_a), len(vals_b))
    c = cosine_sim_v2(vals_a[:m], vals_b[:m])
    assert not math.isnan(c) and not math.isinf(c)
    assert -1.0 <= c <= 1.0


@settings(max_examples=300)
@given(
    pairs=st.lists(
        st.tuples(
            st.one_of(
                st.just(0.0),
                st.just(float("nan")),
                st.just(float("inf")),
                st.floats(min_value=-0.5, max_value=1.5),
            ),
            st.one_of(
                st.just(0.0),
                st.just(float("nan")),
                st.floats(min_value=-0.5, max_value=1.5),
            ),
        ),
        min_size=2,
        max_size=25,
    )
)
def test_aiassets_hybrid_monotonicity_symmetry_and_bounds(pairs):
    sems = [p[0] for p in pairs]
    lexs = [p[1] for p in pairs]
    scores = hybrid_base_scores_v2(sems, lexs)
    clean_sems = [sanitize_unit_score(x) for x in sems]
    clean_lexs = [sanitize_unit_score(x) for x in lexs]
    for i, sc in enumerate(scores):
        assert not math.isnan(sc) and not math.isinf(sc)
        assert 0.0 <= sc <= 1.0 + 1e-12
        if clean_sems[i] == 0.0 and clean_lexs[i] == 0.0:
            assert sc == 0.0
    for i in range(len(scores)):
        for j in range(len(scores)):
            if clean_sems[i] >= clean_sems[j] and clean_lexs[i] >= clean_lexs[j]:
                assert scores[i] >= scores[j] - 1e-12
            if clean_sems[i] == clean_sems[j] and clean_lexs[i] == clean_lexs[j]:
                assert scores[i] == scores[j]


# ---------------------------------------------------------------------------
# 3. Traffic Counter Wraparound, Rate Bounds & Reconciliation Fuzzing
# ---------------------------------------------------------------------------

@settings(max_examples=400)
@given(
    dt=st.one_of(
        st.just(float("nan")),
        st.just(float("inf")),
        st.just(float("-inf")),
        st.floats(min_value=-100.0, max_value=100.0),
    ),
    tx=st.integers(min_value=0, max_value=MAX_UINT64),
    rx=st.integers(min_value=0, max_value=MAX_UINT64),
    prev_tx=st.integers(min_value=0, max_value=MAX_UINT64),
    prev_rx=st.integers(min_value=0, max_value=MAX_UINT64),
)
def test_traffic_append_rate_never_negative_or_nan(dt, tx, rx, prev_tx, prev_rx):
    res = append_rate_v2(dt, tx, rx, prev_tx, prev_rx)
    if math.isnan(dt) or math.isinf(dt) or dt < 0.2 or dt > 6.0 or tx < prev_tx or rx < prev_rx:
        assert res is None
    else:
        assert res is not None
        up, down = res
        assert 0 <= up <= MAX_INT64
        assert 0 <= down <= MAX_INT64


@settings(max_examples=400)
@given(
    excess=st.one_of(
        st.integers(min_value=(1 << 53), max_value=(1 << 53) + 64),
        st.integers(min_value=0, max_value=MAX_UINT64),
    ),
    proxy_down=st.integers(min_value=0, max_value=MAX_UINT64 // 2),
    direct_down=st.integers(min_value=0, max_value=MAX_UINT64 // 2),
)
def test_traffic_reconcile_share_never_underflows_uint64(excess, proxy_down, direct_down):
    sum_conn = proxy_down + direct_down
    p_share = proportional_share_v2(excess, proxy_down, sum_conn)
    assert 0 <= p_share <= excess
    direct_add = excess - p_share
    assert 0 <= direct_add <= excess
    assert p_share + direct_add == excess
