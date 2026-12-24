import { tr } from "../../i18n/index.ts";
import React, { useState } from "react";
import type { RegisteredService, ServiceProto, UpsertServicePayload } from "../../engine/servicesApi";
import { CapsuleSeg, OutlineSeg } from "../v5/UniFiPrimitives";

const PROTO_OPTIONS: Array<{ id: ServiceProto; label: string }> = [
  { id: "http", label: "HTTP" },
  { id: "https", label: "HTTPS" },
  { id: "tcp", label: "TCP" },
  { id: "ssh", label: "SSH" },
  { id: "smb", label: "SMB" },
  { id: "udp", label: "UDP" },
];

interface HostServiceFormProps {
  hostKind: "device" | "gateway";
  mac?: string;
  defaultIp?: string;
  compact: boolean;
  initial?: RegisteredService | null;
  saving: boolean;
  error: string | null;
  onSubmit: (payload: UpsertServicePayload) => Promise<void>;
  onCancel: () => void;
}

export function HostServiceForm({
  hostKind,
  mac,
  defaultIp,
  compact,
  initial,
  saving,
  error,
  onSubmit,
  onCancel,
}: HostServiceFormProps) {
  const [name, setName] = useState(initial?.name ?? "");
  const [proto, setProto] = useState<ServiceProto>(initial?.proto ?? "http");
  const [port, setPort] = useState(initial ? String(initial.port) : "");
  const [path, setPath] = useState(initial?.path ?? "");
  const [note, setNote] = useState(initial?.note ?? "");
  const [localErr, setLocalErr] = useState<string | null>(null);

  const isWeb = proto === "http" || proto === "https";

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLocalErr(null);
    const cleanName = name.trim();
    const portNum = Number.parseInt(port.trim(), 10);
    if (!cleanName) {
      setLocalErr(tr("请输入服务名称"));
      return;
    }
    if (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535) {
      setLocalErr(tr("端口需为 1 到 65535 的整数"));
      return;
    }
    const cleanPath = isWeb ? path.trim() : "";
    if (cleanPath && !cleanPath.startsWith("/")) {
      setLocalErr(tr("路径需以 / 开头"));
      return;
    }
    await onSubmit({
      id: initial?.id,
      expectedRevision: initial?.revision,
      hostKind,
      mac: hostKind === "device" ? mac : undefined,
      ip: initial?.ip || defaultIp || undefined,
      port: portNum,
      proto,
      name: cleanName,
      path: cleanPath || undefined,
      note: note.trim() || undefined,
    });
  };

  return (
    <form
      onSubmit={(e) => void handleSubmit(e)}
      className="flex flex-col gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3.5"
    >
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-12">
        <label className="flex flex-col gap-1 sm:col-span-7">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("服务名称")}</span>
          <input
            type="text"
            className="u5-input w-full"
            value={name}
            maxLength={64}
            placeholder={tr("例如 Home Assistant")}
            onChange={(e) => setName(e.target.value)}
            disabled={saving}
          />
        </label>
        <label className="flex flex-col gap-1 sm:col-span-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("端口")}</span>
          <input
            type="number"
            min={1}
            max={65535}
            inputMode="numeric"
            className="u5-input u5-mono w-full"
            value={port}
            placeholder="8080"
            onChange={(e) => setPort(e.target.value)}
            disabled={saving}
          />
        </label>
      </div>

      <div className="flex flex-col gap-1">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("协议")}</span>
        {compact ? (
          <OutlineSeg<ServiceProto>
            ariaLabel={tr("服务协议")}
            value={proto}
            onChange={setProto}
            options={PROTO_OPTIONS}
          />
        ) : (
          <CapsuleSeg<ServiceProto>
            value={proto}
            onChange={setProto}
            options={PROTO_OPTIONS}
          />
        )}
      </div>

      <div className={`grid grid-cols-1 gap-2.5 ${isWeb ? "sm:grid-cols-2" : ""}`}>
        {isWeb && (
          <label className="flex flex-col gap-1">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("路径（可选）")}</span>
            <input
              type="text"
              className="u5-input u5-mono w-full"
              value={path}
              maxLength={128}
              placeholder="/admin"
              onChange={(e) => setPath(e.target.value)}
              disabled={saving}
            />
          </label>
        )}
        <label className="flex flex-col gap-1">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("备注（可选）")}</span>
          <input
            type="text"
            className="u5-input w-full"
            value={note}
            maxLength={160}
            placeholder={tr("用途说明")}
            onChange={(e) => setNote(e.target.value)}
            disabled={saving}
          />
        </label>
      </div>

      {(localErr || error) && (
        <div role="alert" className="text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
          {localErr || error}
        </div>
      )}

      <div className="flex items-center justify-end gap-2">
        <button type="button" onClick={onCancel} disabled={saving} className="u5-btn u5-btn-secondary">
          {tr("取消")}
        </button>
        <button type="submit" disabled={saving} className="u5-btn u5-btn-primary">
          {saving ? tr("保存中…") : tr("保存")}
        </button>
      </div>
    </form>
  );
}
