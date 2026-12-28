import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchDesktopHosts,
  runControlPlaneAction,
  type DesktopHostItem,
} from "../../engine/api/controlPlaneApi";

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

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-3">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("远程桌面态势看板")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("集中观测图形桌面节点在线态、锁屏状态与远程接入码，实机图形操控交由 AI 通过 CrossDesk MCP 完成")}
            </p>
          </div>
          <div className="flex items-center gap-2">
            {focusHostId && onShowAll && (
              <button
                type="button"
                onClick={onShowAll}
                className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
              >
                {tr("查看全部桌面 ({0})", hosts.length)}
              </button>
            )}
            <button
              type="button"
              disabled={loading}
              onClick={loadHosts}
              className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
            >
              {loading ? tr("加载中…") : tr("刷新")}
            </button>
          </div>
        </header>

        {!focusHostId && (
          <section className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4 lg:divide-x">
            <div className="flex flex-col gap-1 py-3.5 lg:pr-5">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("桌面节点在线")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {onlineCount}/{hosts.length}
              </span>
            </div>
            <div className="flex flex-col gap-1 py-3.5 lg:px-5">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("已绑远程桌面")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-blue)]">
                {boundCount}
              </span>
            </div>
            <div className="flex flex-col gap-1 py-3.5 lg:px-5">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("当前锁屏节点")}</span>
              <span className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${lockedCount > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
                {lockedCount}
              </span>
            </div>
            <div className="flex flex-col gap-1 py-3.5 lg:pl-5">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("图形操作通道")}</span>
              <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("CrossDesk MCP 托管")}
              </span>
            </div>
          </section>
        )}

        {err && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {err}
          </div>
        )}

        {visibleHosts.length === 0 ? (
          <div className="border-y border-[var(--u5-hairline)] py-8 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {loading ? tr("正在加载远程桌面节点…") : tr("暂无已配置图形桌面的主机")}
          </div>
        ) : (
          <div className={`grid grid-cols-1 gap-4 ${focusHostId ? "" : "lg:grid-cols-2"}`}>
            {visibleHosts.map((host) => {
              const preview = previews[host.id];
              const isStandby = !host.online && host.powerMode === "on-demand";
              const aiHint = `hl action run desktop.screenshot '{"host":"${host.id}"}'`;
              return (
                <section
                  key={host.id}
                  className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4"
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <span
                        className={`h-2.5 w-2.5 shrink-0 rounded-full ${
                          host.online
                            ? "bg-[var(--u5-ok)]"
                            : isStandby
                              ? "bg-[var(--u5-offline)]"
                              : "bg-[var(--u5-bad)]"
                        }`}
                      />
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                            {host.name}
                          </span>
                          <span className={`text-[length:var(--u5-fs-xs)] ${host.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                            {host.online ? tr("在线") : isStandby ? tr("按需休眠") : tr("离线")}
                          </span>
                        </div>
                        <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {[host.role, host.group].filter(Boolean).join(" · ")}
                        </div>
                      </div>
                    </div>

                    <div className="flex shrink-0 flex-wrap items-center justify-end gap-1.5">
                      {host.locked && (
                        <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                          {tr("已锁屏")}
                        </span>
                      )}
                      {host.crossdeskId && (
                        <button
                          type="button"
                          onClick={() => void copyText(`id:${host.id}`, host.crossdeskId!)}
                          className="u5-tactile u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                          title={tr("点击复制远程码")}
                        >
                          {copiedKey === `id:${host.id}` ? tr("已复制远程码") : tr("远程码 {0}", host.crossdeskId)}
                        </button>
                      )}
                    </div>
                  </div>

                  {preview?.dataUrl ? (
                    <img
                      src={preview.dataUrl}
                      alt={host.name}
                      className="max-h-[240px] w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] object-contain"
                    />
                  ) : preview?.reason ? (
                    <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {preview.reason}
                    </div>
                  ) : null}

                  <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-2 text-[length:var(--u5-fs-xs)]">
                    <span className="truncate u5-mono text-[var(--u5-ink-3)]">{host.os ? `${host.id} (${host.os})` : host.id}</span>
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
                </section>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
