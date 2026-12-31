import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchDesktopHosts,
  runControlPlaneAction,
  type DesktopHostItem,
} from "../../engine/api/controlPlaneApi";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
  KpiMetricTile,
  PrecisionGauge,
} from "../../components/v5/UniFiPrimitives";

interface ScreenshotState {
  dataUrl?: string;
  reason?: string;
  capturedAt: number;
}

export function RemoteDesktopView({
  focusHostId,
  onShowAll,
}: {
  onOpenTerminal?: (hostId: string) => void;
  compact?: boolean;
  focusHostId?: string | null;
  onShowAll?: () => void;
}) {
  const [hosts, setHosts] = useState<DesktopHostItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState("");
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [previews, setPreviews] = useState<Record<string, ScreenshotState>>({});
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const loadHosts = useCallback(() => {
    setLoading(true);
    setErr("");
    fetchDesktopHosts()
      .then((res) => setHosts(res.hosts ?? []))
      .catch((e) => setErr(e instanceof Error ? e.message : tr("加载远程桌面主机失败")))
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    loadHosts();
  }, [loadHosts]);

  const captureScreen = async (host: DesktopHostItem) => {
    setBusyKey(host.id);
    try {
      const rec = await runControlPlaneAction("desktop.screenshot", { host: host.id });
      const res = rec.result as
        | { ok?: boolean; dataUrl?: string; image?: string; reason?: string; error?: string }
        | undefined;
      const dataUrl = res?.dataUrl || res?.image;
      setPreviews((prev) => ({
        ...prev,
        [host.id]: dataUrl
          ? { dataUrl, capturedAt: Date.now() }
          : { reason: res?.reason || res?.error || tr("未返回有效桌面画面"), capturedAt: Date.now() },
      }));
    } catch (e) {
      setPreviews((prev) => ({
        ...prev,
        [host.id]: {
          reason: e instanceof Error ? e.message : tr("截屏失败"),
          capturedAt: Date.now(),
        },
      }));
    } finally {
      setBusyKey(null);
    }
  };

  const copyText = async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedKey(key);
      window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1800);
    } catch (e) {
      console.warn("Clipboard write failed", e);
    }
  };

  const visibleHosts = focusHostId
    ? hosts.filter((h) => h.id.toLowerCase() === focusHostId.toLowerCase())
    : hosts;
  const onlineCount = hosts.filter((h) => h.online).length;
  const boundCount = hosts.filter((h) => Boolean(h.crossdeskId)).length;
  const lockedCount = hosts.filter((h) => h.online && h.locked).length;
  const onlinePct = hosts.length > 0 ? Math.round((onlineCount / hosts.length) * 100) : 0;

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <InstrumentPanel
          title={tr("远程桌面态势看板")}
          subtitle={tr("集中观测图形桌面节点在线态、锁屏状态与远程接入码，实机图形操控交由 AI 通过 CrossDesk MCP 完成")}
          tone={err ? "bad" : onlineCount > 0 ? "ok" : "offline"}
          badge={tr("CrossDesk MCP 托管")}
          badgeTone="blue"
          actions={
            <>
              {focusHostId && onShowAll && (
                <button
                  type="button"
                  onClick={onShowAll}
                  className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
                >
                  {tr("查看全部桌面 ({0})", hosts.length)}
                </button>
              )}
              <button
                type="button"
                disabled={loading}
                onClick={loadHosts}
                className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {loading ? tr("加载中…") : tr("刷新")}
              </button>
            </>
          }
        >
          {!focusHostId && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <KpiMetricTile
                label={tr("桌面节点在线")}
                value={onlineCount}
                unit={`/ ${hosts.length}`}
                tone={onlineCount === hosts.length && hosts.length > 0 ? "ok" : "blue"}
                detail={tr("图形桌面实时可达")}
              />
              <KpiMetricTile
                label={tr("已绑远程桌面")}
                value={boundCount}
                unit={tr("台")}
                tone="blue"
                detail={tr("已配置 CrossDesk 接入码")}
              />
              <KpiMetricTile
                label={tr("当前锁屏节点")}
                value={lockedCount}
                unit={tr("台")}
                tone={lockedCount > 0 ? "warn" : "ok"}
                detail={lockedCount > 0 ? tr("锁屏态需先解锁再交互") : tr("在线节点均已解锁")}
              />
              <PrecisionGauge
                label={tr("桌面在线率")}
                value={onlinePct}
                max={100}
                unit="%"
                sublabel={tr("{0}/{1} 台在线", onlineCount, hosts.length)}
                tone={hosts.length === 0 ? "offline" : onlinePct >= 80 ? "ok" : "warn"}
              />
            </div>
          )}

          {err && (
            <ActionEmptyState
              title={tr("远程桌面节点列表加载失败")}
              detail={err}
              actionLabel={tr("重新加载")}
              onAction={loadHosts}
            />
          )}
        </InstrumentPanel>

        {loading && visibleHosts.length === 0 ? (
          <InstrumentSkeleton lines={4} minHeightClass="min-h-[160px]" />
        ) : visibleHosts.length === 0 ? (
          <ActionEmptyState
            title={tr("暂无已配置图形桌面的主机")}
            detail={
              focusHostId
                ? tr("未找到目标桌面主机，可切换查看全部已纳管桌面节点")
                : tr("请检查 CrossDesk 节点注册配置或点击刷新重新探测")
            }
            actionLabel={focusHostId && onShowAll ? tr("查看全部桌面") : tr("刷新")}
            onAction={focusHostId && onShowAll ? onShowAll : loadHosts}
          />
        ) : (
          <div className={`grid grid-cols-1 gap-4 ${focusHostId ? "" : "lg:grid-cols-2"}`}>
            {visibleHosts.map((host) => {
              const preview = previews[host.id];
              const isStandby = !host.online && host.powerMode === "on-demand";
              const aiHint = `hl action run desktop.screenshot '{"host":"${host.id}"}'`;
              const stateBadge = host.locked
                ? tr("已锁屏")
                : host.online
                  ? tr("在线")
                  : isStandby
                    ? tr("按需休眠")
                    : tr("离线");
              return (
                <InstrumentPanel
                  key={host.id}
                  title={host.name}
                  subtitle={[host.role, host.group].filter(Boolean).join(" · ") || undefined}
                  tone={host.online ? "ok" : isStandby ? "offline" : "bad"}
                  badge={stateBadge}
                  badgeTone={host.locked ? "warn" : host.online ? "ok" : isStandby ? "offline" : "bad"}
                  actions={
                    host.crossdeskId ? (
                      <button
                        type="button"
                        onClick={() => void copyText(`id:${host.id}`, host.crossdeskId!)}
                        className="u5-tactile u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                        title={tr("点击复制远程码")}
                      >
                        {copiedKey === `id:${host.id}` ? tr("已复制远程码") : tr("远程码 {0}", host.crossdeskId)}
                      </button>
                    ) : undefined
                  }
                >
                  {preview?.dataUrl ? (
                    <img
                      src={preview.dataUrl}
                      alt={host.name}
                      className="max-h-[240px] w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] object-contain"
                    />
                  ) : preview?.reason ? (
                    <ActionEmptyState
                      title={tr("画面预览未返回")}
                      detail={preview.reason}
                      actionLabel={host.online ? tr("重试截屏") : undefined}
                      onAction={host.online ? () => void captureScreen(host) : undefined}
                    />
                  ) : null}

                  <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-2 text-[length:var(--u5-fs-xs)]">
                    <span className="u5-mono truncate text-[var(--u5-ink-3)]">
                      {host.os ? `${host.id} (${host.os})` : host.id}
                    </span>
                    <div className="flex items-center gap-3">
                      {host.online && (
                        <button
                          type="button"
                          disabled={busyKey !== null}
                          onClick={() => void captureScreen(host)}
                          className="u5-tactile text-[var(--u5-ink-2)] hover:text-[var(--u5-blue)] disabled:opacity-50"
                        >
                          {busyKey === host.id ? tr("抓取中…") : tr("画面预览")}
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => void copyText(`cmd:${host.id}`, aiHint)}
                        className="u5-tactile text-[var(--u5-blue)] hover:underline"
                      >
                        {copiedKey === `cmd:${host.id}` ? tr("已复制命令") : tr("复制给 AI 接管")}
                      </button>
                    </div>
                  </div>
                </InstrumentPanel>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
