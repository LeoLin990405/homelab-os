import { tr } from "../../i18n/index.ts";
import React, { useState } from "react";
import type { ClientDevice } from "../../types/network";
import type { CreateTokenPayload } from "../../engine/servicesApi";
import { DeviceIcon } from "../DeviceIcon";
import { HardwareGlyph } from "../HardwareGlyph";
import { CapsuleSeg, OutlineSeg, UniFiSelect } from "../v5/UniFiPrimitives";

type ScopeMode = "read" | "registry" | "ops";
type TtlChoice = "30" | "90" | "0";

interface AiTokenCreateFormProps {
  clients: ClientDevice[];
  compact: boolean;
  saving: boolean;
  error: string | null;
  onSubmit: (payload: CreateTokenPayload) => Promise<void>;
  onCancel: () => void;
}

export function AiTokenCreateForm({
  clients,
  compact,
  saving,
  error,
  onSubmit,
  onCancel,
}: AiTokenCreateFormProps) {
  const [name, setName] = useState("");
  const [scopeMode, setScopeMode] = useState<ScopeMode>("read");
  const [hostChoice, setHostChoice] = useState("");
  const [ttlChoice, setTtlChoice] = useState<TtlChoice>("90");
  const [password, setPassword] = useState("");
  const [localErr, setLocalErr] = useState<string | null>(null);

  const hostOptions = [
    { value: "", label: tr("全部宿主机") },
    { value: "gateway", label: tr("仅主路由网关"), icon: <HardwareGlyph kind="gateway" size="xs" /> },
    ...clients
      .filter((c) => Boolean(c.mac))
      .map((c) => ({
        value: c.mac.toUpperCase(),
        label: `${c.alias || c.name} (${c.ip})`,
        icon: <DeviceIcon kind={c.kind} size={20} dim={!c.online} />,
      })),
  ];

  const scopeOptions: Array<{ id: ScopeMode; label: string }> = [
    { id: "read", label: tr("只读") },
    { id: "registry", label: tr("只读与服务登记") },
    { id: "ops", label: tr("只读与受控运维") },
  ];

  const ttlOptions: Array<{ id: TtlChoice; label: string }> = [
    { id: "30", label: tr("30 天") },
    { id: "90", label: tr("90 天") },
    { id: "0", label: tr("永不过期") },
  ];

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setLocalErr(null);
    const cleanName = name.trim();
    if (!cleanName) {
      setLocalErr(tr("请输入令牌名称"));
      return;
    }
    if (!password) {
      setLocalErr(tr("请输入当前管理密码以确认操作"));
      return;
    }
    const scopes =
      scopeMode === "ops"
        ? ["read", "registry:write", "ops"]
        : scopeMode === "registry"
          ? ["read", "registry:write"]
          : ["read"];
    const allowedHosts = hostChoice ? [hostChoice] : undefined;
    await onSubmit({
      currentPassword: password,
      name: cleanName,
      scopes,
      allowedHosts,
      ttlDays: Number.parseInt(ttlChoice, 10),
    });
  };

  return (
    <form
      onSubmit={(e) => void handleSubmit(e)}
      className="flex flex-col gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-4"
    >
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label className="flex flex-col gap-1">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("令牌名称")}</span>
          <input
            type="text"
            className="u5-input w-full"
            value={name}
            maxLength={48}
            placeholder={tr("例如 Codex")}
            onChange={(e) => setName(e.target.value)}
            disabled={saving}
          />
        </label>

        <div className="flex flex-col gap-1">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("宿主机范围")}</span>
          <UniFiSelect
            ariaLabel={tr("宿主机范围")}
            value={hostChoice}
            onChange={setHostChoice}
            options={hostOptions}
          />
        </div>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div className="flex flex-col gap-1">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("权限范围")}</span>
          {compact ? (
            <OutlineSeg<ScopeMode>
              ariaLabel={tr("权限范围")}
              value={scopeMode}
              onChange={setScopeMode}
              options={scopeOptions}
            />
          ) : (
            <CapsuleSeg<ScopeMode> value={scopeMode} onChange={setScopeMode} options={scopeOptions} />
          )}
        </div>

        <div className="flex flex-col gap-1">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("有效期")}</span>
          {compact ? (
            <OutlineSeg<TtlChoice>
              ariaLabel={tr("有效期")}
              value={ttlChoice}
              onChange={setTtlChoice}
              options={ttlOptions}
            />
          ) : (
            <CapsuleSeg<TtlChoice> value={ttlChoice} onChange={setTtlChoice} options={ttlOptions} />
          )}
        </div>
      </div>

      <label className="flex flex-col gap-1">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("当前管理密码")}</span>
        <input
          type="password"
          autoComplete="current-password"
          className="u5-input w-full sm:max-w-[320px]"
          value={password}
          placeholder={tr("输入管理密码确认创建")}
          onChange={(e) => setPassword(e.target.value)}
          disabled={saving}
        />
      </label>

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
          {saving ? tr("创建中…") : tr("确认创建")}
        </button>
      </div>
    </form>
  );
}
