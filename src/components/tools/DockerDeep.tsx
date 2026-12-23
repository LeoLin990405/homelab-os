import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  IconCopy as Copy,
  IconPause as Pause,
  IconPlay as Play,
} from "../v5/KubaiIcons";
import { whileVisible } from "../../engine/visiblePolling";
import { Button } from "../ui/Primitives";
import {
  errorText, fmtBytes, fmtTime, getJSON, openStream,
  type CaddyRoute, type DockerHistPoint, type DockerInspect,
} from "./toolsApi";

// ---- live logs ----

type LogMessage = { start?: string; maxLines?: number; line?: string; truncated?: boolean; end?: "limit" | "timeout" | "closed" };
const LOG_KEEP = 1000;
const LOG_END: Record<string, string> = {
  limit: tr("已到行数上限，实时日志已停止"),
  timeout: tr("已到时长上限，实时日志已停止"),
  closed: tr("容器已结束输出"),
  error: tr("连接中断，或已有 2 路实时日志在查看"),
};

// Returning to the tab reopens the stream, which replays the tail.
export function followDockerLogs(id: string, setLines: React.Dispatch<React.SetStateAction<string[]>>, onEnd: (message: string) => void) {
  return whileVisible(() => {
    let buffer: string[] = [];
    let ended = false;
    const drain = () => {
      if (buffer.length === 0) return;
      const add = buffer;
      buffer = [];
      setLines((cur) => [...cur, ...add].slice(-LOG_KEEP));
    };
    const flush = window.setInterval(drain, 250);
    const finish = (reason: string) => {
      if (ended) return;
      ended = true;
      drain();
      onEnd(LOG_END[reason] ?? "");
    };
    const close = openStream<LogMessage>(
      "/api/v1/tools/docker/logs/stream?id=" + encodeURIComponent(id) + "&tail=100",
      (msg) => {
        if (ended) return;
        if (msg.start) {
          buffer = [];
          setLines([]);
        }
        if (msg.line != null) {
          const ansiPattern = new RegExp(String.fromCharCode(27) + "\\[[0-9;?]*[ -/]*[@-~]", "g");
          const text = msg.line.replace(ansiPattern, "");
          buffer.push(msg.truncated ? text + " …" : text);
        }
        if (msg.end) finish(msg.end);
      },
      (reason) => { if (reason === "error") finish(reason); },
    );
    return () => {
      window.clearInterval(flush);
      close();
      drain();
    };
  });
}

/** Follows one container. The stream ends when this unmounts, is paused, or the tab goes to the background. */
export function DockerLiveLogs({ id }: { id: string }) {
  const [lines, setLines] = useState<string[]>([]);
  const [live, setLive] = useState(true);
  const [note, setNote] = useState("");
  const box = useRef<HTMLDivElement>(null);
  const stick = useRef(true);

  useEffect(() => {
    if (!live) return;
    setNote("");
    return followDockerLogs(id, setLines, (message) => {
      setNote(message);
      setLive(false);
    });
  }, [id, live]);

  useEffect(() => {
    const el = box.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [lines]);

  return (
    <div className="tool-stack">
      <div className="tool-bar">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink-2)]" role="status">{live ? tr("实时跟随") : tr("已暂停")}</span>
        <Button variant="secondary" className="ml-auto tool-touch" onClick={() => setLive(!live)}>
          {live ? <Pause size={12} /> : <Play size={12} />} {live ? tr("暂停##动作") : tr("继续")}
        </Button>
      </div>
      {note && <div className="tool-note" data-tone="warn" role="status">{note}</div>}
      <div ref={box} className="tool-log tool-mono" tabIndex={0} aria-label={tr("容器日志")}
        onScroll={(e) => {
          const el = e.currentTarget;
          stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
        }}>
        {lines.length === 0 ? <div className="text-[var(--u5-ink-3)]">{live ? tr("等待输出…") : tr("暂无日志")}</div> : lines.map((line, i) => <div key={i}>{line}</div>)}
      </div>
    </div>
  );
}

// ---- 24 hour trend ----

/** Bars for one series. A bucket without a sample stays empty: it is never drawn as zero. */
export function TrendBars({ values, series }: { values: ReadonlyArray<number | undefined>; series?: "tx" }) {
  const max = Math.max(0, ...values.map((v) => v ?? 0));
  const w = 2;
  return (
    <svg className="tool-chart" viewBox={`0 0 ${Math.max(1, values.length) * 3} 40`} preserveAspectRatio="none" aria-hidden="true">
      <line x1="0" x2="100%" y1="39.5" y2="39.5" />
      {values.map((v, i) =>
        v == null ? null : (
          <rect key={i} data-series={series} x={i * 3} width={w} y={40 - (max > 0 ? Math.max(1, (v / max) * 38) : 1)} height={max > 0 ? Math.max(1, (v / max) * 38) : 1} />
        ),
      )}
    </svg>
  );
}

/** Lay points onto a fixed 24 hour grid so gaps keep their place. */
export function trendGrid(points: ReadonlyArray<DockerHistPoint>, bucketSec: number, now: number): Array<DockerHistPoint | undefined> {
  const step = bucketSec * 1000;
  const slots = Math.round(86400 / bucketSec);
  const last = Math.floor(now / step) * step;
  const grid: Array<DockerHistPoint | undefined> = new Array(slots).fill(undefined);
  for (const p of points) {
    const idx = slots - 1 - Math.round((last - p.t) / step);
    if (idx >= 0 && idx < slots) grid[idx] = p;
  }
  return grid;
}

export function DockerTrend({ name }: { name: string }) {
  const [data, setData] = useState<{ points: DockerHistPoint[]; bucketSec: number } | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const ctrl = new AbortController();
    setData(null);
    setError("");
    getJSON<{ points: DockerHistPoint[]; bucketSec: number }>(`/api/v1/tools/docker/history?name=${encodeURIComponent(name)}`, ctrl.signal)
      .then(setData)
      .catch((e) => !ctrl.signal.aborted && setError(errorText(e)));
    return () => ctrl.abort();
  }, [name]);
  const grid = useMemo(() => (data ? trendGrid(data.points, data.bucketSec, Date.now()) : []), [data]);
  if (error) return <div className="tool-note" data-tone="err" role="alert">{error}</div>;
  if (!data) return <div className="tool-empty">{tr("读取中…")}</div>;
  if (data.points.length === 0) return <div className="tool-empty">{tr("还没有记录")}</div>;
  const peak = (pick: (p: DockerHistPoint) => number | undefined) => Math.max(0, ...data.points.map((p) => pick(p) ?? 0));
  const hasNet = data.points.some((p) => p.rx != null);
  const rows: Array<{ label: string; peak: string; values: Array<number | undefined>; series?: "tx" }> = [
    { label: "CPU", peak: tr("峰值 {0}%", peak((p) => p.cpu).toFixed(1)), values: grid.map((p) => p?.cpu) },
    { label: tr("内存"), peak: tr("峰值 {0} MB", peak((p) => p.mem).toFixed(0)), values: grid.map((p) => p?.mem) },
    { label: tr("接收"), peak: hasNet ? tr("每 5 分钟最高 {0}", fmtBytes(peak((p) => p.rx))) : "—", values: grid.map((p) => p?.rx) },
    { label: tr("发送"), peak: hasNet ? tr("每 5 分钟最高 {0}", fmtBytes(peak((p) => p.tx))) : "—", values: grid.map((p) => p?.tx), series: "tx" },
  ];
  return (
    <div className="tool-stack">
      {rows.map((row) => (
        <figure key={row.label}>
          <figcaption className="flex items-baseline justify-between gap-2 text-[length:var(--u5-fs-sm)]">
            <span className="font-semibold text-[var(--u5-ink-2)]">{row.label}</span>
            <span className="u5-mono text-[var(--u5-ink-3)]">{row.peak}</span>
          </figcaption>
          <TrendBars values={row.values} series={row.series} />
        </figure>
      ))}
      <div className="flex justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        <span>{tr("24 小时前")}</span>
        <span>{fmtTime(Date.now(), false).slice(0, 5)}</span>
      </div>
    </div>
  );
}

// ---- inspect: environment names and protection ----

const PROTECTION: Record<string, string> = {
  locked: tr("管理入口，不能在这里停止或重启"),
  guarded: tr("家庭核心服务，停止和重启需要再次确认"),
};

export function DockerEnvKeys({ id }: { id: string }) {
  const [info, setInfo] = useState<DockerInspect | null>(null);
  useEffect(() => {
    const ctrl = new AbortController();
    setInfo(null);
    getJSON<DockerInspect>(`/api/v1/tools/docker/inspect?id=${encodeURIComponent(id)}`, ctrl.signal)
      .then(setInfo)
      .catch((err: unknown) => {
        if (!ctrl.signal.aborted && !(err instanceof DOMException && err.name === "AbortError")) {
          console.warn("[DockerDeep] inspect failed:", err);
        }
      });
    return () => ctrl.abort();
  }, [id]);
  if (!info) return null;
  return (
    <div className="tool-stack">
      {info.protection && <div className="tool-note" data-tone="warn">{PROTECTION[info.protection]}</div>}
      <dl className="tool-kv">
        <dt>{tr("重启策略")}</dt>
        <dd>{info.restartPolicy || "—"}{info.restartCount > 0 ? tr(" / 已重启 {0} 次", info.restartCount) : ""}</dd>
        {info.health && (<><dt>{tr("健康检查")}</dt><dd>{info.health}</dd></>)}
        {info.privileged && (<><dt>{tr("权限")}</dt><dd>{tr("特权模式")}</dd></>)}
      </dl>
      <div>
        <div className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink-2)]">{tr("环境变量 ({0})", info.envKeys.length)}</div>
        <div className="tool-mono mt-1.5 flex flex-wrap gap-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)]">
          {info.envKeys.length === 0 ? "—" : info.envKeys.map((k) => (
            <span key={k} className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-1.5 py-0.5 [overflow-wrap:anywhere]">{k}</span>
          ))}
        </div>
      </div>
    </div>
  );
}

// ---- Caddy routes ----

export function CaddyRoutesPanel() {
  const [routes, setRoutes] = useState<CaddyRoute[] | null>(null);
  const [error, setError] = useState("");
  const [host, setHost] = useState("");
  const [upstream, setUpstream] = useState("");
  const [snippet, setSnippet] = useState<{ text: string; file: string } | null>(null);
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    const ctrl = new AbortController();
    getJSON<{ routes: CaddyRoute[] }>("/api/v1/tools/caddy/routes", ctrl.signal)
      .then((res) => setRoutes(res.routes))
      .catch((e) => !ctrl.signal.aborted && setError(errorText(e)));
    return () => ctrl.abort();
  }, []);
  const generate = () => {
    setError("");
    setSnippet(null);
    setCopied(false);
    const p = new URLSearchParams({ host: host.trim(), upstream: upstream.trim() });
    getJSON<{ snippet: string; file: string }>(`/api/v1/tools/caddy/routes?${p}`)
      .then((res) => setSnippet({ text: res.snippet, file: res.file }))
      .catch((e) => setError(errorText(e)));
  };
  return (
    <div className="tool-stack">
      {routes && routes.length > 0 && (
        <div className="tool-list">
          {routes.map((r) => (
            <div key={r.hosts.join(",")} className="tool-row">
              <div className="main">
                <div className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)] [overflow-wrap:anywhere]">{r.hosts.join(" / ")}</div>
                <div className="meta tool-mono [overflow-wrap:anywhere]">
                  {r.kind === "proxy" ? r.upstreams.join(" / ") || "—" : r.kind === "static" ? tr("静态文件") : r.kind === "redirect" ? tr("跳转") : "—"}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
      {routes && routes.length === 0 && <div className="tool-empty">{tr("没有读到路由")}</div>}
      <form className="tool-stack" onSubmit={(e) => { e.preventDefault(); generate(); }}>
        <div className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink-2)]">{tr("生成路由片段")}</div>
        <input className="u5-input" value={host} onChange={(e) => setHost(e.target.value)} placeholder={tr("域名，如 nas.example.com")} aria-label={tr("域名")}
          autoCapitalize="off" autoCorrect="off" spellCheck={false} maxLength={253} />
        <input className="u5-input" value={upstream} onChange={(e) => setUpstream(e.target.value)} placeholder={tr("上游，如 127.0.0.1:5244")} aria-label={tr("上游地址")}
          autoCapitalize="off" autoCorrect="off" spellCheck={false} maxLength={80} />
        <Button variant="secondary" className="tool-touch" disabled={!host.trim() || !upstream.trim()} onClick={generate}>{tr("生成")}</Button>
      </form>
      {error && <div className="tool-note" data-tone="err" role="alert">{error}</div>}
      {snippet && (
        <>
          <pre className="tool-log tool-mono">{snippet.text}</pre>
          <div className="tool-bar">
            <Button variant="secondary" className="tool-touch"
              onClick={() =>
                void navigator.clipboard
                  ?.writeText(snippet.text)
                  .then(() => setCopied(true))
                  .catch((err: unknown) => {
                    if (!(err instanceof DOMException && err.name === "AbortError")) {
                      console.warn("[DockerDeep] clipboard copy failed:", err);
                    }
                  })
              }>
              <Copy size={13} /> {copied ? tr("已复制") : tr("复制")}
            </Button>
            <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{tr("需手动加入 {0} 并重载 Caddy", snippet.file)}</span>
          </div>
        </>
      )}
    </div>
  );
}
