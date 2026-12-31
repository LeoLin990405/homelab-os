# HomeLab OS Design System (`DESIGN.md`)

> Grounded in real-world production developer-infrastructure design systems:
> **Vercel Geist**, **Linear**, **v0**, and **Retool** (`VoltAgent/awesome-design-md`).

## 1. Visual Thesis — Monochrome Precision Instrument

HomeLab OS is an engineering control plane for personal hardware, storage tiers, network topology, and local AI compute. It must read like a **precision Swiss/Vercel/Linear instrument sheet**, never like an AI-generated SaaS card template.

### Hard Anti-AI-Slop Rules
1. **95% Achromatic / ≤5% Semantic Color**:
   - Neutral surfaces, typography, primary actions, navigation chrome, nominal KPIs, progress bars, tier labels (`T10`/`T20`), and normal telemetry charts are strictly **monochrome** (pure white/black + stepped neutral grays, zero yellow/cream cast, zero blue-slate cast).
   - Chromatic color appears **only** as: (a) a tiny `6px` live status dot (`online` muted sage-green, `error/offline` muted crimson), or (b) genuine warnings/errors (`warn` muted ochre, `bad` muted crimson).
2. **Zero Floating Card-in-Card Soup**:
   - The main workspace is **one continuous flat canvas** (`#ffffff` light / `#0a0a0a` dark), separated from the subtle sidebar column (`#fafafa` light / `#0f0f0f` dark) by a single `1px` hairline.
   - Major page sections flow directly on the canvas divided by crisp `1px` horizontal hairlines (`--u5-hairline`) with **zero drop shadows** (`box-shadow: none`).
   - Side-by-side node grids use flat `1px`-bordered architectural cells (`6px–8px` radius), never puffy `16px` cards with nested grey boxes inside.
3. **Zero AI Header Formula (`● 标题 [彩色药丸]`)**:
   - Never prefix every section heading with a green dot `●` or follow it with pastel-tinted rounded pills.
   - Section headers are clean typography (`14px`, `font-semibold`, `tracking-[-0.015em]`) with quiet metadata (`--u5-ink-3`) and right-aligned actions.
4. **Tables Over Mini-Card Grids for Structured Registries**:
   - Multi-row registries (storage tiers, jobs, endpoints, disks) render as hairline-ruled tables with aligned tabular-nums columns (`font-variant-numeric: tabular-nums`), never repeated miniature rounded cards.
5. **Progressive Disclosure & Cross-Linked Master-Detail (嵌套展开 + 双向联动，禁止平铺堆砌)**:
   - Never dump Level-1 overview, Level-2 node arrays, Level-3 physical disks, and Level-4 directory trees flat down one endless scroll.
   - Keep Level-1 scannable within one viewport (KPI strip + compact control strip + master table).
   - Clicking any master row (e.g., a NAS node or storage tier) expands its **nested detail drawer inline** AND **cross-filters** related peer sections (NAS ↔ Storage Tiers ↔ Disk Bays) with an explicit 1-click filter reset. Secondary deep matrices (all-fleet disk bay wall, directory analyzer) live inside collapsible hairline drawers until requested.

## 2. Color Tokens (Pure Achromatic Neutral Ladder)

| Role | Light (`:root`) | Dark (`.dark`) | Usage |
| --- | --- | --- | --- |
| `--u5-canvas` | `#ffffff` | `#0a0a0a` | Primary continuous workspace canvas |
| `--u5-subtle` | `#fafafa` | `#0f0f0f` | Sidebar column, subtle table header / recessed strip |
| `--u5-hover` | `#f5f5f5` | `#181818` | Interactive hover surface |
| `--u5-selected` | `#f0f0f0` | `#1f1f1f` | Active sidebar item / selected control |
| `--u5-hairline` | `#eaeaea` | `#1f1f1f` | Section & table row 1px dividers |
| `--u5-border` | `#e5e5e5` | `#262626` | Cell borders, inputs, outline buttons |
| `--u5-border-strong` | `#d4d4d4` | `#3a3a3a` | Hover borders, active outlines |
| `--u5-ink` | `#171717` | `#ededed` | Primary headings, KPI digits, active tabs, primary CTA fill |
| `--u5-ink-2` | `#525252` | `#a1a1a1` | Secondary text, labels, inactive nav |
| `--u5-ink-3` | `#8a8a8a` | `#6e6e6e` | Quiet metadata, timestamps, mount paths |
| `--u5-bar-1` | `#171717` | `#ededed` | Primary telemetry bar / gauge nominal stroke |
| `--u5-bar-2` | `#666666` | `#999999` | Secondary tier segment |
| `--u5-bar-3` | `#a3a3a3` | `#525252` | Tertiary / archive tier segment |
| `--u5-bar-track` | `#efefef` | `#1f1f1f` | Unfilled track / free capacity |
| `--u5-ok` | `#2e7d52` | `#4ea874` | Tiny 6px online status dot only |
| `--u5-warn` | `#9a6700` | `#d29922` | Genuine threshold warning (≥80% / high temp / boost) |
| `--u5-bad` | `#c93b3b` | `#e05858` | Genuine error, offline fault, destructive action |
| `--u5-blue` | `#3b6ea5` | `#7aa7d9` | Interactive link / focus punctuation only |

## 3. Typography & Geometry

- **Numbers**: `font-variant-numeric: tabular-nums` (`u5-mono`) on all telemetry, percentages, sizes, and counts.
- **Scale**: `11px` micro metadata · `12px` compact table/controls · `13px` body/nav · `14px` section headings · `22–24px` KPI numerals (`tracking-[-0.025em]`).
- **Radius**: `4px` tags/tracks · `6px` buttons/inputs/cells · `8px` panels/modals.
- **Elevation**: Flat `1px` hairlines on canvas; shadows reserved strictly for floating overlays (⌘K dialog, popovers, toasts).
