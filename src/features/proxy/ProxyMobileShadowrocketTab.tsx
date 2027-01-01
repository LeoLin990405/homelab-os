import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  IconChevronDown,
  IconChevronRight,
  IconCircleCheck,
  IconCircleX,
  IconPlus,
  IconRefresh,
  IconSearch,
  IconShieldCheck,
  IconTrash,
  IconTriangleAlert,
  IconUpload,
  IconWifi,
  IconX,
} from "../../components/v5/KubaiIcons";
import {
  InstrumentPanel,
  InstrumentSkeleton,
  MobileGlassHeader,
  OutlineSeg,
} from "../../components/v5/UniFiPrimitives";
import {
  fetchMobileShadowrocket,
  runMobileShadowrocketAction,
  type MobileShadowrocketResponse,
  type MobileShadowrocketVerifyItem,
} from "../../engine/api/controlPlaneApi";
import type { ProxySubTab } from "./ProxyHelpers";

interface ProxyMobileShadowrocketTabProps {
  compact: boolean;
  onSubTabChange: (tab: ProxySubTab) => void;
}

function fmtSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  if (bytes >= 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${bytes} B`;
}

function fmtClock(ms?: number): string {
  if (!ms || !Number.isFinite(ms)) return "—";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function statusMeta(status: MobileShadowrocketVerifyItem["status"]) {
  if (status === "pass") {
    return {
      label: tr("通过"),
      textCls: "text-[var(--u5-ok)]",
      badgeCls: "bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] text-[var(--u5-ok)]",
      Icon: IconCircleCheck,
    };
  }
  if (status === "warn") {
    return {
      label: tr("提示"),
      textCls: "text-[var(--u5-warn)]",
      badgeCls: "bg-[color-mix(in_srgb,var(--u5-warn)_14%,transparent)] text-[var(--u5-warn)]",
      Icon: IconTriangleAlert,
    };
  }
  return {
    label: tr("异常"),
    textCls: "text-[var(--u5-bad)]",
    badgeCls: "bg-[color-mix(in_srgb,var(--u5-bad)_12%,transparent)] text-[var(--u5-bad)]",
    Icon: IconCircleX,
  };
}

export function ProxyMobileShadowrocketTab({
  compact,
  onSubTabChange,
}: ProxyMobileShadowrocketTabProps) {
  const [data, setData] = useState<MobileShadowrocketResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [verifying, setVerifying] = useState(false);
  const [busyOp, setBusyOp] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [phoneHost, setPhoneHost] = useState("");
  const [domainInput, setDomainInput] = useState("");
  const [pushAfterAdd, setPushAfterAdd] = useState(false);
  const [domainFilter, setDomainFilter] = useState("");
  const [domainsExpanded, setDomainsExpanded] = useState(false);
  const [groupsExpanded, setGroupsExpanded] = useState(false);
  const [expandedChecks, setExpandedChecks] = useState<Record<string, boolean>>({});

  const loadData = useCallback(
    async (verify: boolean, overrideHost?: string) => {
      if (verify) setVerifying(true);
      else setLoading((prev) => (data ? prev : true));
      setError(null);
      try {
        const res = await fetchMobileShadowrocket({
          verify,
          phoneHost: overrideHost !== undefined ? overrideHost : phoneHost || undefined,
        });
        setData(res);
        if (!phoneHost && res.defaultPhoneHost) {
          setPhoneHost(res.defaultPhoneHost);
        }
        if (verify && res.verification) {
          const { passed, warned, failed } = res.verification;
          if (failed === 0) {
            toast.success(tr("功能验收完成：通过 {0} 项，提示 {1} 项", passed, warned));
          } else {
            toast.error(tr("验收发现 {0} 项异常（通过 {1} 项）", failed, passed));
          }
        }
      } catch (err) {
        const msg = err instanceof Error ? err.message : tr("无法读取手机分流状态");
        setError(msg);
        if (verify) toast.error(msg);
      } finally {
        setLoading(false);
        setVerifying(false);
      }
    },
    [data, phoneHost],
  );

  useEffect(() => {
    void loadData(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const handlePushWiFi = async () => {
    const target = phoneHost.trim() || data?.defaultPhoneHost || "";
    if (!target) {
      toast.error(tr("请先填写手机 Wi-Fi 上传地址"));
      return;
    }
    setBusyOp("push_wifi");
    try {
      const res = await runMobileShadowrocketAction({ op: "push_wifi", phoneHost: target });
      toast.success(
        tr(
          "已推送 {0}（{1}）{2}",
          res.uploadedFile ?? "homelab-ai-split-v2.conf",
          fmtSize(res.bytes ?? 0),
          res.cleanedOld ? tr("，并清理 {0} 个旧副本", res.cleanedOld) : "",
        ),
      );
      await loadData(false, target);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : tr("Wi-Fi 推送失败"));
    } finally {
      setBusyOp(null);
    }
  };

  const handleCleanDups = async () => {
    const target = phoneHost.trim() || data?.defaultPhoneHost || "";
    if (!target) return;
    setBusyOp("clean_wifi_dups");
    try {
      const res = await runMobileShadowrocketAction({ op: "clean_wifi_dups", phoneHost: target });
      toast.success(tr("已清理 {0} 个重复旧配置", res.cleaned ?? 0));
      await loadData(false, target);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : tr("清理重复配置失败"));
    } finally {
      setBusyOp(null);
    }
  };

  const handleAddDomain = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleaned = domainInput.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, "").replace(/^\./, "");
    if (!cleaned) return;
    setBusyOp("add_direct_domain");
    try {
      const target = phoneHost.trim() || data?.defaultPhoneHost || "";
      const res = await runMobileShadowrocketAction({
        op: "add_direct_domain",
        domain: cleaned,
        pushWifi: pushAfterAdd,
        phoneHost: pushAfterAdd ? target : undefined,
      });
      if (!res.changed) {
        toast.info(tr("{0} 已在国内直连名单中", cleaned));
      } else if (res.wifiPushError) {
        toast.warning(tr("已写入 iCloud 配置，但 Wi-Fi 推送未成功：{0}", res.wifiPushError));
      } else if (res.wifiPush?.ok) {
        toast.success(tr("已添加 {0} 并同步推送到手机", cleaned));
      } else {
        toast.success(tr("已添加 {0} 到国内直连（iCloud 自动同步）", cleaned));
      }
      setDomainInput("");
      await loadData(false, target);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : tr("添加直连域名失败"));
    } finally {
      setBusyOp(null);
    }
  };

  const handleRemoveDomain = async (domain: string) => {
    setBusyOp(`remove:${domain}`);
    try {
      const target = phoneHost.trim() || data?.defaultPhoneHost || "";
      await runMobileShadowrocketAction({
        op: "remove_direct_domain",
        domain,
        pushWifi: pushAfterAdd,
        phoneHost: pushAfterAdd ? target : undefined,
      });
      toast.success(tr("已从国内直连移除 {0}", domain));
      await loadData(false, target);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : tr("移除失败"));
    } finally {
      setBusyOp(null);
    }
  };

  const filteredDomains = useMemo(() => {
    const list = data?.config.cnDirectDomains ?? [];
    const q = domainFilter.trim().toLowerCase();
    if (!q) return list;
    return list.filter((d) => d.includes(q));
  }, [data?.config.cnDirectDomains, domainFilter]);

  const toggleCheck = (id: string) =>
    setExpandedChecks((prev) => ({ ...prev, [id]: !prev[id] }));

  const cfg = data?.config;
  const wifi = data?.wifi;
  const verifyReport = data?.verification;

  const railContent = (
    <aside
      className={
        compact
          ? "flex flex-col gap-3"
          : "u5-sticky-rail u5-pane-scroll flex min-h-0 flex-col justify-start gap-3.5 border-r border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-4 py-4"
      }
    >
      <section className={compact ? "u5-m-card flex flex-col gap-3 p-4" : "flex flex-col gap-3"}>
        <div className="flex items-center justify-between gap-2">
          <div className="flex flex-col">
            <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
              {tr("Shadowrocket 手机分流")}
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {cfg?.filename ?? "homelab-ai-split.conf"}
            </span>
          </div>
          {cfg && (
            <span className="u5-mono rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
              {cfg.version}
            </span>
          )}
        </div>

        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            disabled={verifying || busyOp !== null}
            onClick={() => void loadData(true)}
            className="u5-btn u5-btn-primary flex-1 justify-center"
          >
            <IconShieldCheck size={14} variant="fill" />
            <span>{verifying ? tr("验收探测中…") : tr("运行功能验收")}</span>
          </button>
          <button
            type="button"
            disabled={busyOp !== null || !wifi?.reachable}
            onClick={() => void handlePushWiFi()}
            className="u5-btn u5-btn-secondary flex-1 justify-center"
            title={wifi?.reachable ? tr("立即通过 Wi-Fi 推送到手机") : wifi?.hint}
          >
            <IconUpload size={14} />
            <span>{busyOp === "push_wifi" ? tr("推送中…") : tr("Wi-Fi 推手机")}</span>
          </button>
        </div>

        {cfg && (
          <div className="flex flex-col divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-sm)]">
            <div className="flex items-center justify-between py-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("国内原生 DNS")}</span>
              <span className={`u5-mono font-medium ${cfg.dnsDirectSystem && !cfg.dnsDirectFallbackProxy ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                {cfg.dnsDirectSystem && !cfg.dnsDirectFallbackProxy ? tr("系统直出") : tr("需检查")}
              </span>
            </div>
            <div className="flex items-center justify-between py-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("QUIC UDP 443 防假死")}</span>
              <span className="u5-mono font-medium text-[var(--u5-ink)]">
                {tr("{0} 条拦截", cfg.quicRejectCount)}
              </span>
            </div>
            <div className="flex items-center justify-between py-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("AGY / AI 专线规则")}</span>
              <span className="u5-mono font-medium text-[var(--u5-ink)]">
                {cfg.agyRuleCount} / {cfg.aiRuleCount}
              </span>
            </div>
            <div className="flex items-center justify-between py-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("国内直连规则")}</span>
              <span className="u5-mono font-medium text-[var(--u5-ink)]">
                {tr("{0} 域名 + {1} 规则集", cfg.cnDirectDomainCount, cfg.ruleSetUrls.length)}
              </span>
            </div>
            <div className="flex items-center justify-between py-1.5">
              <span className="text-[var(--u5-ink-2)]">{tr("文件体积 / 更新")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                {fmtSize(cfg.sizeBytes)} · {fmtClock(cfg.updatedAt)}
              </span>
            </div>
          </div>
        )}
      </section>

      {cfg && cfg.groups.length > 0 && (
        <section className={compact ? "u5-m-card p-3.5" : "border-t border-[var(--u5-hairline)] pt-3"}>
          <button
            type="button"
            onClick={() => setGroupsExpanded((v) => !v)}
            className="flex w-full items-center justify-between text-left"
          >
            <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
              {tr("策略组结构 ({0})", cfg.groups.length)}
            </span>
            {groupsExpanded ? (
              <IconChevronDown size={14} className="text-[var(--u5-ink-3)]" />
            ) : (
              <IconChevronRight size={14} className="text-[var(--u5-ink-3)]" />
            )}
          </button>
          {groupsExpanded && (
            <div className="mt-2.5 flex flex-col gap-2">
              {cfg.groups.map((g) => (
                <div
                  key={g.name}
                  className="rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-2 text-[length:var(--u5-fs-xs)]"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-medium text-[var(--u5-ink)]">{g.name}</span>
                    <span className="u5-mono text-[var(--u5-ink-3)]">
                      {g.type}
                      {g.intervalSec ? ` · ${g.intervalSec}s` : ""}
                      {g.toleranceMs ? ` ±${g.toleranceMs}ms` : ""}
                    </span>
                  </div>
                  {g.regex && (
                    <div className="u5-mono mt-1 truncate text-[11px] text-[var(--u5-ink-3)]" title={g.regex}>
                      {g.regex}
                    </div>
                  )}
                  {g.hasNegativeLookahead && (
                    <div className="mt-1 text-[11px] text-[var(--u5-bad)]">
                      {tr("包含 Shadowrocket 不支持的负向预查 (?!)")}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </section>
      )}
    </aside>
  );

  const mainContent = (
    <div className={compact ? "flex flex-col gap-3" : "u5-pane-scroll flex min-h-0 flex-1 flex-col gap-4 px-5 py-4"}>
      {error && (
        <div
          role="alert"
          className="flex items-center justify-between gap-3 rounded-xl border border-[color-mix(in_srgb,var(--u5-bad)_30%,transparent)] bg-[color-mix(in_srgb,var(--u5-bad)_6%,var(--u5-surface))] px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]"
        >
          <span>{error}</span>
          <button type="button" onClick={() => void loadData(false)} className="u5-btn u5-btn-secondary">
            {tr("重试")}
          </button>
        </div>
      )}

      {/* 1. 实时功能验收面板 */}
      <InstrumentPanel
        title={tr("分流配置功能验收")}
        subtitle={
          verifyReport
            ? tr("上次验收 {0} · 覆盖静态规则审计、4 条 jsDelivr 国内规则集、私有 DERP、AGY 入口与 Wi-Fi 端口", fmtClock(verifyReport.checkedAt))
            : tr("点击「运行功能验收」实测国内规则集 CDN、私有 CN2 GIA DERP、AGY 出口与配置兼容性")
        }
        actions={
          <div className="flex items-center gap-2">
            {verifyReport && (
              <span
                className={`u5-mono rounded-full px-2.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${
                  verifyReport.allPass
                    ? "bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] text-[var(--u5-ok)]"
                    : "bg-[color-mix(in_srgb,var(--u5-bad)_12%,transparent)] text-[var(--u5-bad)]"
                }`}
              >
                {tr("通过 {0} · 提示 {1} · 异常 {2}", verifyReport.passed, verifyReport.warned, verifyReport.failed)}
              </span>
            )}
            <button
              type="button"
              disabled={verifying}
              onClick={() => void loadData(true)}
              className="u5-btn u5-btn-secondary"
            >
              <IconRefresh size={13} className={verifying ? "animate-spin" : ""} />
              <span>{verifying ? tr("探测中…") : tr("立即验收")}</span>
            </button>
          </div>
        }
      >
        {!verifyReport ? (
          <div className="flex flex-col gap-2 py-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
              {[
                { title: tr("1. 静态配置审计"), desc: tr("原生 DNS / 策略组正则 / QUIC 拦截") },
                { title: tr("2. 国内规则集 CDN"), desc: tr("实测 4 条 jsDelivr 规则直连可达性") },
                { title: tr("3. 私有 DERP & AGY"), desc: tr("实测 CN2 GIA DERP 与 AGY 入口") },
                { title: tr("4. iPhone Wi-Fi 端口"), desc: tr("校验已装版本与重复副本治理") },
              ].map((step) => (
                <div
                  key={step.title}
                  className="rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2.5"
                >
                  <div className="font-medium text-[var(--u5-ink)]">{step.title}</div>
                  <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{step.desc}</div>
                </div>
              ))}
            </div>
          </div>
        ) : (
          <div className="flex flex-col divide-y divide-[var(--u5-hairline)]">
            {verifyReport.checks.map((item) => {
              const meta = statusMeta(item.status);
              const open = !!expandedChecks[item.id];
              return (
                <div key={item.id} className="py-2 first:pt-0 last:pb-0">
                  <button
                    type="button"
                    onClick={() => toggleCheck(item.id)}
                    className="flex w-full items-center justify-between gap-3 text-left"
                  >
                    <div className="flex min-w-0 items-center gap-2.5">
                      <meta.Icon size={15} className={`shrink-0 ${meta.textCls}`} />
                      <div className="min-w-0">
                        <div className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                          {item.label}
                        </div>
                        <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                          {item.detail}
                        </div>
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                      {typeof item.latencyMs === "number" && item.latencyMs > 0 && (
                        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {item.latencyMs}ms
                        </span>
                      )}
                      <span className={`rounded px-1.5 py-0.5 text-[11px] font-medium ${meta.badgeCls}`}>
                        {meta.label}
                      </span>
                      {item.target &&
                        (open ? (
                          <IconChevronDown size={13} className="text-[var(--u5-ink-3)]" />
                        ) : (
                          <IconChevronRight size={13} className="text-[var(--u5-ink-3)]" />
                        ))}
                    </div>
                  </button>
                  {open && item.target && (
                    <div className="u5-mono mt-1.5 ml-6 rounded bg-[var(--u5-canvas)] px-2.5 py-1.5 text-[11px] break-all text-[var(--u5-ink-3)]">
                      {item.target}
                      {item.httpCode ? `  ·  HTTP ${item.httpCode}` : ""}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </InstrumentPanel>

      {/* 2. iPhone Wi-Fi 上传控制台 */}
      <InstrumentPanel
        title={tr("iPhone Wi-Fi 一键推送")}
        subtitle={
          data?.phoneName
            ? tr("目标终端：{0} · 推送后自动清理同名旧副本", data.phoneName)
            : tr("局域网直传 Shadowrocket 配置并自动去重")
        }
        actions={
          <span
            className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${
              wifi?.reachable
                ? "bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-canvas)] text-[var(--u5-ink-3)]"
            }`}
          >
            <IconWifi size={12} />
            <span>{wifi?.reachable ? tr("Wi-Fi 上传在线") : tr("上传端口未开")}</span>
          </span>
        }
      >
        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <input
              type="text"
              value={phoneHost}
              onChange={(e) => setPhoneHost(e.target.value)}
              placeholder={data?.defaultPhoneHost || "192.168.x.x:8080"}
              aria-label={tr("iPhone Wi-Fi 上传地址")}
              className="u5-mono min-w-[200px] flex-1 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
            />
            <button
              type="button"
              disabled={loading || verifying}
              onClick={() => void loadData(false, phoneHost)}
              className="u5-btn u5-btn-secondary"
            >
              <IconRefresh size={13} />
              <span>{tr("探测端口")}</span>
            </button>
            <button
              type="button"
              disabled={busyOp !== null || !wifi?.reachable}
              onClick={() => void handlePushWiFi()}
              className="u5-btn u5-btn-primary"
            >
              <IconUpload size={13} variant="fill" />
              <span>{busyOp === "push_wifi" ? tr("推送中…") : tr("推送配置到手机")}</span>
            </button>
            {wifi && wifi.duplicateTargets > 0 && (
              <button
                type="button"
                disabled={busyOp !== null}
                onClick={() => void handleCleanDups()}
                className="u5-btn u5-btn-secondary"
              >
                <IconTrash size={13} />
                <span>{tr("清理 {0} 个重复副本", wifi.duplicateTargets)}</span>
              </button>
            )}
          </div>

          {!wifi?.reachable ? (
            <div className="rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              <div className="font-medium text-[var(--u5-ink)]">{wifi?.hint || tr("请在 iPhone Shadowrocket 打开「配置 → Wi-Fi 上传」并保持亮屏")}</div>
              <div className="mt-1 text-[var(--u5-ink-3)]">
                {tr("提示：平时无需常开 Wi-Fi 上传；编辑国内直连域名时也会自动写入 iCloud Drive（Shadowrocket 文件夹）。")}
              </div>
            </div>
          ) : (
            <div className="flex flex-col gap-1.5">
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("手机当前配置列表 ({0} 项，延迟 {1}ms)", wifi.files?.length ?? 0, wifi.latencyMs ?? 0)}
              </div>
              <div className="divide-y divide-[var(--u5-hairline)] rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)]">
                {(wifi.files ?? []).map((f) => {
                  const isTarget = f.name === "homelab-ai-split-v2.conf";
                  return (
                    <div key={f.path} className="flex items-center justify-between gap-2 px-3 py-2 text-[length:var(--u5-fs-xs)]">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className={`u5-mono truncate ${isTarget ? "font-semibold text-[var(--u5-ink)]" : "text-[var(--u5-ink-2)]"}`}>
                          {f.name}
                        </span>
                        {isTarget && (
                          <span className="rounded bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--u5-ok)]">
                            {tr("当前推荐")}
                          </span>
                        )}
                      </div>
                      <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                        {fmtSize(f.size)}{f.date ? ` · ${f.date}` : ""}
                      </span>
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      </InstrumentPanel>

      {/* 3. 国内 App 秒加直连域名 */}
      <InstrumentPanel
        title={tr("国内 App 直连规则管理")}
        subtitle={tr("某个国内 App 开 VPN 变慢时，把它的主域名加入此处即可秒走运营商直连")}
      >
        <form onSubmit={(e) => void handleAddDomain(e)} className="flex flex-col gap-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <input
              type="text"
              value={domainInput}
              onChange={(e) => setDomainInput(e.target.value)}
              placeholder={tr("输入域名后缀，如 douban.com、ctrip.com")}
              aria-label={tr("新增国内直连域名")}
              className="u5-mono min-w-[220px] flex-1 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
            />
            <button
              type="submit"
              disabled={busyOp !== null || !domainInput.trim()}
              className="u5-btn u5-btn-primary"
            >
              <IconPlus size={13} />
              <span>{busyOp === "add_direct_domain" ? tr("写入中…") : tr("添加直连")}</span>
            </button>
          </div>
          <label className="inline-flex cursor-pointer items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            <input
              type="checkbox"
              checked={pushAfterAdd}
              onChange={(e) => setPushAfterAdd(e.target.checked)}
              className="rounded border-[var(--u5-hairline)]"
            />
            <span>{tr("写入 iCloud 配置后立即通过 Wi-Fi 推送到手机（需手机保持 Wi-Fi 上传页面开启）")}</span>
          </label>
        </form>

        <div className="mt-3 border-t border-[var(--u5-hairline)] pt-3">
          <button
            type="button"
            onClick={() => setDomainsExpanded((v) => !v)}
            className="flex w-full items-center justify-between text-left text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]"
          >
            <span>{tr("已内置高频国内直连域名 ({0})", cfg?.cnDirectDomains.length ?? 0)}</span>
            {domainsExpanded ? (
              <IconChevronDown size={14} className="text-[var(--u5-ink-3)]" />
            ) : (
              <IconChevronRight size={14} className="text-[var(--u5-ink-3)]" />
            )}
          </button>

          {domainsExpanded && (
            <div className="mt-2.5 flex flex-col gap-2.5">
              <div className="u5-search u5-search-raised">
                <IconSearch size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
                <input
                  value={domainFilter}
                  onChange={(e) => setDomainFilter(e.target.value)}
                  placeholder={tr("筛选直连域名…")}
                  aria-label={tr("筛选直连域名")}
                />
              </div>
              <div className="flex max-h-56 flex-wrap gap-1.5 overflow-y-auto pr-1">
                {filteredDomains.map((d) => (
                  <span
                    key={d}
                    className="u5-mono inline-flex items-center gap-1 rounded-md border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-2 py-0.5 text-[11px] text-[var(--u5-ink-2)]"
                  >
                    <span>{d}</span>
                    <button
                      type="button"
                      disabled={busyOp !== null}
                      onClick={() => void handleRemoveDomain(d)}
                      aria-label={tr("移除 {0}", d)}
                      className="text-[var(--u5-ink-3)] transition hover:text-[var(--u5-bad)]"
                    >
                      <IconX size={11} />
                    </button>
                  </span>
                ))}
                {filteredDomains.length === 0 && (
                  <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("无匹配域名")}</span>
                )}
              </div>
            </div>
          )}
        </div>
      </InstrumentPanel>
    </div>
  );

  if (loading && !data) {
    return (
      <div className="flex flex-1 flex-col gap-4 p-5">
        <InstrumentSkeleton lines={4} />
        <InstrumentSkeleton lines={3} />
      </div>
    );
  }

  if (compact) {
    return (
      <div className="flex w-full flex-col gap-3.5 px-4 py-3">
        <MobileGlassHeader
          title={tr("代理与连接")}
          right={
            <button
              type="button"
              onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
              aria-label={tr("全局搜索")}
              className="u5-glass-btn"
            >
              <IconSearch size={17} strokeWidth={1.9} />
            </button>
          }
        />
        <OutlineSeg
          ariaLabel={tr("代理页面切换")}
          value="mobile"
          onChange={onSubTabChange}
          options={[
            { id: "overview", label: tr("流向") },
            { id: "policy", label: tr("策略") },
            { id: "flows", label: tr("连接") },
            { id: "mobile", label: tr("手机") },
          ]}
        />
        {railContent}
        {mainContent}
      </div>
    );
  }

  return (
    <div className="grid min-h-0 flex-1 grid-cols-1 lg:grid-cols-[310px_minmax(0,1fr)]">
      {railContent}
      {mainContent}
    </div>
  );
}
