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
  onOpenTerminal,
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
  const [notice, setNotice] = useState<{ hostId: string; ok: boolean; text: string } | null>(null);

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
    const key = `shot:${host.id}`;
    setBusyKey(key);
    setNotice(null);
    try {
      const rec = await runControlPlaneAction("desktop.screenshot", { host: host.id });
      const res = rec.result as
        | { ok?: boolean; dataUrl?: string; image?: string; reason?: string; error?: string }
        | undefined;
      const dataUrl = res?.dataUrl || res?.image;
      if (dataUrl) {
        setPreviews((prev) => ({
          ...prev,
          [host.id]: { dataUrl, capturedAt: Date.now() },
        }));
      } else {
        setPreviews((prev) => ({
          ...prev,
          [host.id]: {
            reason: res?.reason || res?.error || tr("未返回有效桌面画面"),
            capturedAt: Date.now(),
          },
        }));
      }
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

  const launchCrossDesk = async (host: DesktopHostItem) => {
    const key = `launch:${host.id}`;
    setBusyKey(key);
    setNotice(null);
    try {
      const args: Record<string, unknown> = { host: host.id };
      if (host.crossdeskId) args.crossdeskId = host.crossdeskId;
      await runControlPlaneAction("desktop.launch", args);
      if (host.crossdeskId && typeof navigator !== "undefined") {
        void navigator.clipboard?.writeText(host.crossdeskId);
      }
      setNotice({
        hostId: host.id,
        ok: true,
        text: host.crossdeskId
          ? tr("已唤起 CrossDesk 并复制 ID {0}", host.crossdeskId)
          : tr("已唤起 CrossDesk 客户端"),
      });
    } catch (e) {
      setNotice({
        hostId: host.id,
        ok: false,
        text: e instanceof Error ? e.message : tr("唤起 CrossDesk 失败"),
      });
    } finally {
      setBusyKey(null);
    }
  };

  const copyId = (host: DesktopHostItem) => {
    if (!host.crossdeskId || typeof navigator === "undefined") return;
    void navigator.clipboard?.writeText(host.crossdeskId);
    setNotice({
      hostId: host.id,
      ok: true,
      text: tr("已复制 CrossDesk ID"),
    });
  };

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-3 border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("远程桌面与 CrossDesk 中心")}
            </h1>
            <p className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("统一查看已授权桌面节点、按需刷新实时画面、一键唤起本地 CrossDesk 或进入免密终端")}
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
              {loading ? tr("加载中…") : tr("刷新状态")}
            </button>
          </div>
        </header>

        {err && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {err}
          </div>
        )}

        {hosts.length === 0 ? (
          <div className="border-y border-[var(--u5-hairline)] py-8 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {loading ? tr("正在加载远程桌面节点…") : tr("暂无已配置 CrossDesk 或图形桌面的主机")}
          </div>
        ) : (
          <div className={`grid grid-cols-1 gap-4 ${focusHostId ? "" : "lg:grid-cols-2"}`}>
            {(focusHostId
              ? hosts.filter((h) => h.id.toLowerCase() === focusHostId.toLowerCase())
              : hosts
            ).map((host) => {
              const preview = previews[host.id];
              const hostNotice = notice?.hostId === host.id ? notice : null;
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
                            : host.powerMode === "on-demand"
                              ? "bg-[var(--u5-ink-3)]"
                              : "bg-[var(--u5-bad)]"
                        }`}
                      />
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                            {host.name}
                          </span>
                          <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                            {host.id}
                          </span>
                          {host.os && (
                            <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                              {host.os}
                            </span>
                          )}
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
                        <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)]">
                          ID {host.crossdeskId}
                        </span>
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
                    <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {preview.reason}
                    </div>
                  ) : null}

                  {hostNotice && (
                    <div
                      className={`rounded-[var(--u5-r-xs)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] ${
                        hostNotice.ok
                          ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                          : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                      }`}
                    >
                      {hostNotice.text}
                    </div>
                  )}

                  <div className="flex flex-wrap items-center gap-2 border-t border-[var(--u5-hairline)] pt-2.5">
                    <button
                      type="button"
                      disabled={busyKey !== null || !host.online}
                      onClick={() => void captureScreen(host)}
                      className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
                    >
                      {busyKey === `shot:${host.id}` ? tr("截屏中…") : tr("刷新实时画面")}
                    </button>
                    {host.crossdeskId && (
                      <>
                        <button
                          type="button"
                          disabled={busyKey !== null}
                          onClick={() => void launchCrossDesk(host)}
                          className="u5-btn u5-btn-primary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
                        >
                          {busyKey === `launch:${host.id}` ? tr("启动中…") : tr("打开 CrossDesk")}
                        </button>
                        <button
                          type="button"
                          onClick={() => copyId(host)}
                          className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
                        >
                          {tr("复制 ID")}
                        </button>
                      </>
                    )}
                    {onOpenTerminal && (
                      <button
                        type="button"
                        onClick={() => onOpenTerminal(host.id)}
                        className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
                      >
                        {tr("打开终端")}
                      </button>
                    )}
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
