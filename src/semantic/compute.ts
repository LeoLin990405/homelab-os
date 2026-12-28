import { tr } from "../i18n/index.ts";

export interface SemanticStatus {
  label: string;
  badgeCls: string;
  toneCls: string;
  dotCls: string;
  isError: boolean;
}

export function resolveJobStatus(status: string): SemanticStatus {
  const s = (status || "").trim().toLowerCase();
  if (s === "ok" || s === "succeeded" || s === "completed") {
    return {
      label: tr("已完成"),
      badgeCls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]",
      toneCls: "text-[var(--u5-ok)]",
      dotCls: "bg-[var(--u5-ok)]",
      isError: false,
    };
  }
  if (s === "running" || s === "in_progress") {
    return {
      label: tr("运行中"),
      badgeCls: "bg-[var(--u5-selected)] text-[var(--u5-blue)]",
      toneCls: "text-[var(--u5-blue)]",
      dotCls: "bg-[var(--u5-blue)]",
      isError: false,
    };
  }
  if (s === "cancelled" || s === "canceled") {
    return {
      label: tr("已取消"),
      badgeCls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]",
      toneCls: "text-[var(--u5-warn)]",
      dotCls: "bg-[var(--u5-warn)]",
      isError: false,
    };
  }
  if (s === "timeout" || s === "timed_out") {
    return {
      label: tr("已超时"),
      badgeCls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]",
      toneCls: "text-[var(--u5-warn)]",
      dotCls: "bg-[var(--u5-warn)]",
      isError: true,
    };
  }
  if (s === "pending" || s === "queued") {
    return {
      label: tr("排队中"),
      badgeCls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]",
      toneCls: "text-[var(--u5-ink-2)]",
      dotCls: "bg-[var(--u5-ink-3)]",
      isError: false,
    };
  }
  return {
    label: tr("执行失败"),
    badgeCls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]",
    toneCls: "text-[var(--u5-bad)]",
    dotCls: "bg-[var(--u5-bad)]",
    isError: true,
  };
}

export function resolveWorkloadCategory(cat?: string): string {
  const c = (cat || "").trim().toLowerCase();
  if (c === "compile") return tr("代码编译");
  if (c === "agent") return tr("AI 代理");
  if (c === "inference" || c === "llm") return tr("模型推理");
  if (c === "backup") return tr("数据备份");
  if (c === "sync") return tr("文件同步");
  return tr("高负载任务");
}

export function resolveComputeNodeStatus(status: string, memTotalGb?: number): SemanticStatus {
  const s = (status || "").trim().toLowerCase();
  if (s === "idle") {
    const isLight = typeof memTotalGb === "number" && memTotalGb > 0 && memTotalGb < 4;
    return {
      label: isLight ? tr("轻量空闲") : tr("空闲可用"),
      badgeCls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]",
      toneCls: "text-[var(--u5-ok)]",
      dotCls: "bg-[var(--u5-ok)]",
      isError: false,
    };
  }
  if (s === "busy") {
    return {
      label: tr("运行中"),
      badgeCls: "bg-[var(--u5-selected)] text-[var(--u5-blue)]",
      toneCls: "text-[var(--u5-blue)]",
      dotCls: "bg-[var(--u5-blue)]",
      isError: false,
    };
  }
  if (s === "hot") {
    return {
      label: tr("高温避让"),
      badgeCls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]",
      toneCls: "text-[var(--u5-bad)]",
      dotCls: "bg-[var(--u5-bad)]",
      isError: true,
    };
  }
  if (s === "unmonitored") {
    return {
      label: tr("待接入监控"),
      badgeCls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]",
      toneCls: "text-[var(--u5-ink-3)]",
      dotCls: "bg-[var(--u5-ink-3)]",
      isError: false,
    };
  }
  if (s === "standby") {
    return {
      label: tr("按需休眠"),
      badgeCls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]",
      toneCls: "text-[var(--u5-ink-3)]",
      dotCls: "bg-[var(--u5-offline)]",
      isError: false,
    };
  }
  return {
    label: tr("离线"),
    badgeCls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]",
    toneCls: "text-[var(--u5-bad)]",
    dotCls: "bg-[var(--u5-bad)]",
    isError: true,
  };
}

export function resolveOsDisplayName(os?: string): string {
  const s = (os || "").trim().toLowerCase();
  if (!s) return "";
  if (s === "macos" || s === "darwin") return "macOS";
  if (s === "linux") return "Linux";
  if (s === "windows") return "Windows";
  if (s === "openwrt") return "OpenWrt";
  return os!.trim();
}

export function resolveComputeRoleSummary(role?: string, os?: string): string {
  const r = (role || "").trim();
  const osLabel = resolveOsDisplayName(os);
  if (!r) return osLabel;
  if (!osLabel) return r;
  if (r.toLowerCase().includes(osLabel.toLowerCase())) return r;
  return `${r} · ${osLabel}`;
}
