import { tr, trServer } from "../../i18n/index.ts";
import { useCallback, useEffect, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import {
  createAPIToken,
  fetchTokensStatus,
  revokeAPIToken,
  setMCPEnabled,
  type CreateTokenPayload,
  type MaskedAPIToken,
  type TokensStatusResponse,
} from "../../engine/servicesApi";
import type { ClientDevice } from "../../types/network";
import { DeviceIcon } from "../DeviceIcon";
import { HardwareGlyph } from "../HardwareGlyph";
import { IconCheck as Check, IconCopy as Copy, IconPlus as Plus } from "../v5/KubaiIcons";
import { CapsuleSeg, OutlineSeg } from "../v5/UniFiPrimitives";
import { errorText } from "../tools/toolsApi";
import { AiTokenCreateForm } from "./AiTokenCreateForm";

interface AiAccessPanelProps {
  clients: ClientDevice[];
  compact: boolean;
}

function fmtDate(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function AiAccessPanel({ clients, compact }: AiAccessPanelProps) {
  const [status, setStatus] = useState<TokensStatusResponse | null>(null);
  const [loadErr, setLoadErr] = useState<string | null>(null);
  const [showCreate, setShowCreate] = useState(false);
  const [createdSecret, setCreatedSecret] = useState<{ name: string; secret: string } | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [confirmOp, setConfirmOp] = useState<
    | { kind: "mcp"; nextEnabled: boolean; password: string }
    | { kind: "revoke"; token: MaskedAPIToken; password: string }
    | null
  >(null);
  const [busy, setBusy] = useState<{ saving: boolean; error: string | null }>({ saving: false, error: null });

  useDeferPageUpdate(showCreate || confirmOp !== null || createdSecret !== null || busy.saving);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoadErr(null);
    try {
      const res = await fetchTokensStatus(signal);
      if (!signal?.aborted) setStatus(res);
    } catch (err) {
      if (!signal?.aborted) setLoadErr(trServer(errorText(err)));
    }
  }, []);

  useEffect(() => {
    const ctrl = new AbortController();
    void load(ctrl.signal);
    return () => ctrl.abort();
  }, [load]);

  const copyText = async (key: string, value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setCopiedKey(key);
      window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 2000);
    } catch (err) {
      setBusy((b) => ({ ...b, error: trServer(errorText(err)) }));
    }
  };

  const handleCreate = async (payload: CreateTokenPayload) => {
    setBusy({ saving: true, error: null });
    try {
      const res = await createAPIToken(payload);
      setShowCreate(false);
      setCreatedSecret({ name: res.token.name, secret: res.secret });
      await load();
    } catch (err) {
      setBusy({ saving: false, error: trServer(errorText(err)) });
      return;
    }
    setBusy({ saving: false, error: null });
  };

  const handleConfirmSubmit = async () => {
    if (!confirmOp) return;
    if (!confirmOp.password) {
      setBusy((b) => ({ ...b, error: tr("请输入当前管理密码以确认操作") }));
      return;
    }
    setBusy({ saving: true, error: null });
    try {
      if (confirmOp.kind === "mcp") {
        await setMCPEnabled(confirmOp.nextEnabled, confirmOp.password);
      } else {
        await revokeAPIToken(confirmOp.token.id, confirmOp.password);
      }
      setConfirmOp(null);
      await load();
    } catch (err) {
      setBusy({ saving: false, error: trServer(errorText(err)) });
      return;
    }
    setBusy({ saving: false, error: null });
  };

  const origin = typeof window !== "undefined" ? window.location.origin : "https://homelab.example";
  const mcpUrl = `${origin}/mcp`;

  const canManage = Boolean(status?.authEnabled && !status?.corrupt);
  const tokens = status?.tokens ?? [];

  const hostBadge = (hosts?: string[]) => {
    if (!hosts || hosts.length === 0) return <span>{tr("全部宿主机")}</span>;
    if (hosts.length === 1 && hosts[0] === "gateway") {
      return (
        <span className="inline-flex items-center gap-1">
          <HardwareGlyph kind="gateway" size="xs" />
          <span>{tr("仅网关")}</span>
        </span>
      );
    }
    if (hosts.length === 1) {
      const dev = clients.find((c) => c.mac.toUpperCase() === hosts[0].toUpperCase());
      return (
        <span className="inline-flex items-center gap-1">
          <DeviceIcon kind={dev?.kind} mac={hosts[0]} size={14} dim={!dev?.online} />
          <span>{dev ? dev.alias || dev.name : hosts[0]}</span>
        </span>
      );
    }
    return <span>{tr("限定 {0} 台", hosts.length)}</span>;
  };

  return (
    <div className="flex w-full max-w-[960px] flex-col gap-4 lg:gap-6">
      {loadErr && (
        <div role="alert" className="u5-m-card flex items-center justify-between gap-3 p-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
          <span>{loadErr}</span>
          <button type="button" onClick={() => void load()} className="u5-btn u5-btn-secondary">
            {tr("重试")}
          </button>
        </div>
      )}

      {status && !status.authEnabled && (
        <div role="status" className="u5-m-card p-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-warn)]">
          {status.authLocked
            ? tr("鉴权配置异常，接口令牌与 MCP 已锁定")
            : tr("需先通过 --init-auth 启用管理密码，才可签发接口令牌或开启 MCP")}
        </div>
      )}

      {status?.corrupt && (
        <div role="alert" className="u5-m-card p-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
          {tr("接口令牌配置文件损坏，已锁定写入与机器认证")}
        </div>
      )}

      <section className="u5-m-card flex flex-col gap-3.5 p-4 lg:!rounded-none lg:!border-0 lg:!bg-transparent lg:p-0 lg:!shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span className="u5-sec-title">{tr("MCP 服务")}</span>
            <span
              className={`u5-badge ${
                status?.mcpEnabled
                  ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                  : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
              }`}
            >
              {status?.mcpEnabled ? tr("已启用") : tr("已停用")}
            </span>
          </div>
          <button
            type="button"
            disabled={!canManage || busy.saving}
            onClick={() => {
              setBusy({ saving: false, error: null });
              setShowCreate(false);
              setConfirmOp({ kind: "mcp", nextEnabled: !status?.mcpEnabled, password: "" });
            }}
            className="u5-btn u5-btn-secondary"
          >
            {status?.mcpEnabled ? tr("停用") : tr("启用")}
          </button>
        </div>

        {confirmOp?.kind === "mcp" && (
          <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3.5 sm:flex-row sm:items-center">
            <input
              type="password"
              autoComplete="current-password"
              className="u5-input w-full sm:max-w-[260px]"
              placeholder={tr("输入管理密码确认")}
              value={confirmOp.password}
              onChange={(e) => setConfirmOp({ ...confirmOp, password: e.target.value })}
              disabled={busy.saving}
            />
            <div className="flex items-center justify-end gap-2 sm:ml-auto">
              <button type="button" onClick={() => setConfirmOp(null)} disabled={busy.saving} className="u5-btn u5-btn-secondary">
                {tr("取消")}
              </button>
              <button type="button" onClick={() => void handleConfirmSubmit()} disabled={busy.saving} className="u5-btn u5-btn-primary">
                {confirmOp.nextEnabled ? tr("确认启用") : tr("确认停用")}
              </button>
            </div>
          </div>
        )}

        {status?.mcpEnabled && (
          <McpConnectionDetails
            mcpUrl={mcpUrl}
            compact={compact}
            copiedKey={copiedKey}
            onCopy={copyText}
          />
        )}
      </section>

      <section className="u5-m-card flex flex-col gap-3.5 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <span className="u5-sec-title">{tr("访问令牌")}</span>
            {tokens.length > 0 && (
              <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tokens.length}</span>
            )}
          </div>
          {!showCreate && (
            <button
              type="button"
              disabled={!canManage || busy.saving}
              onClick={() => {
                setConfirmOp(null);
                setBusy({ saving: false, error: null });
                setShowCreate(true);
              }}
              className="u5-btn u5-btn-secondary"
            >
              <Plus size={13} />
              <span>{tr("创建令牌")}</span>
            </button>
          )}
        </div>

        {createdSecret && (
          <div
            role="status"
            className="flex flex-col gap-2.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-blue)] bg-[var(--u5-selected)] p-3.5"
          >
            <div className="flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
              <span className="font-semibold text-[var(--u5-ink)]">
                {tr("已创建令牌 {0}（仅展示一次）", createdSecret.name)}
              </span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => void copyText("secret", createdSecret.secret)}
                  className="u5-btn u5-btn-primary"
                >
                  {copiedKey === "secret" ? <Check size={13} /> : <Copy size={13} />}
                  <span>{copiedKey === "secret" ? tr("已复制") : tr("复制令牌")}</span>
                </button>
                <button type="button" onClick={() => setCreatedSecret(null)} className="u5-btn u5-btn-secondary">
                  {tr("关闭")}
                </button>
              </div>
            </div>
            <div className="u5-mono break-all rounded-[var(--u5-r-ctrl)] bg-[var(--u5-surface)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
              {createdSecret.secret}
            </div>
          </div>
        )}

        {showCreate && (
          <AiTokenCreateForm
            clients={clients}
            compact={compact}
            saving={busy.saving}
            error={busy.error}
            onSubmit={handleCreate}
            onCancel={() => {
              setShowCreate(false);
              setBusy({ saving: false, error: null });
            }}
          />
        )}

        {busy.error && !showCreate && (
          <div role="alert" className="text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">
            {busy.error}
          </div>
        )}

        {tokens.length === 0 ? (
          <div className="py-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("暂无访问令牌")}</div>
        ) : (
          <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
            {tokens.map((tok) => (
              <div key={tok.id} className="flex flex-col gap-2 py-3 text-[length:var(--u5-fs-sm)]">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="truncate font-medium text-[var(--u5-ink)]">{tok.name}</span>
                      {tok.scopes.includes("ops") ? (
                        <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">{tr("受控运维")}</span>
                      ) : tok.scopes.includes("registry:write") ? (
                        <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">{tr("服务登记")}</span>
                      ) : (
                        <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{tr("只读")}</span>
                      )}
                      {tok.expired && (
                        <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">{tr("已过期")}</span>
                      )}
                    </div>
                    <div className="u5-mono mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <span>{tok.prefix}</span>
                      {hostBadge(tok.allowedHosts)}
                      <span>{tok.expiresAt ? tr("到期 {0}", fmtDate(tok.expiresAt)) : tr("永不过期")}</span>
                      {tok.lastUsedAt ? <span>{tr("最近使用 {0}", fmtDate(tok.lastUsedAt))}</span> : null}
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={!canManage || busy.saving}
                    onClick={() => {
                      setShowCreate(false);
                      setBusy({ saving: false, error: null });
                      setConfirmOp({ kind: "revoke", token: tok, password: "" });
                    }}
                    className="u5-btn u5-btn-danger shrink-0"
                  >
                    {tr("撤销")}
                  </button>
                </div>

                {confirmOp?.kind === "revoke" && confirmOp.token.id === tok.id && (
                  <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3 sm:flex-row sm:items-center">
                    <input
                      type="password"
                      autoComplete="current-password"
                      className="u5-input w-full sm:max-w-[260px]"
                      placeholder={tr("输入管理密码确认撤销")}
                      value={confirmOp.password}
                      onChange={(e) => setConfirmOp({ ...confirmOp, password: e.target.value })}
                      disabled={busy.saving}
                    />
                    <div className="flex items-center justify-end gap-2 sm:ml-auto">
                      <button type="button" onClick={() => setConfirmOp(null)} disabled={busy.saving} className="u5-btn u5-btn-secondary">
                        {tr("取消")}
                      </button>
                      <button type="button" onClick={() => void handleConfirmSubmit()} disabled={busy.saving} className="u5-btn u5-btn-danger-solid">
                        {tr("确认撤销")}
                      </button>
                    </div>
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}

interface McpConnectionDetailsProps {
  mcpUrl: string;
  compact: boolean;
  copiedKey: string | null;
  onCopy: (key: string, value: string) => Promise<void>;
}

function McpConnectionDetails({ mcpUrl, compact, copiedKey, onCopy }: McpConnectionDetailsProps) {
  const [configFormat, setConfigFormat] = useState<"closed" | "agy" | "json" | "toml">("closed");
  const agySnippet = JSON.stringify(
    {
      mcpServers: {
        "homelab-os": {
          serverUrl: mcpUrl,
          headers: { Authorization: "Bearer ${HOMELAB_API_TOKEN}" },
        },
      },
    },
    null,
    2,
  );
  const jsonSnippet = JSON.stringify(
    {
      mcpServers: {
        "homelab-os": {
          type: "http",
          url: mcpUrl,
          headers: { Authorization: "Bearer ${HOMELAB_API_TOKEN}" },
        },
      },
    },
    null,
    2,
  );
  const tomlSnippet = `[mcp_servers.homelab-os]\nurl = "${mcpUrl}"\nbearer_token_env_var = "HOMELAB_API_TOKEN"`;
  const activeSnippet = configFormat === "toml" ? tomlSnippet : configFormat === "agy" ? agySnippet : jsonSnippet;

  return (
    <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
      <div className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-[length:var(--u5-fs-sm)]">
        <span className="text-[var(--u5-ink-2)]">{tr("接入地址")}</span>
        <div className="flex min-w-0 items-center gap-2">
          <span className="u5-mono truncate text-[var(--u5-ink)]">{mcpUrl}</span>
          <button type="button" onClick={() => void onCopy("url", mcpUrl)} className="u5-btn u5-btn-ghost">
            {copiedKey === "url" ? <Check size={13} /> : <Copy size={13} />}
            <span>{copiedKey === "url" ? tr("已复制") : tr("复制")}</span>
          </button>
        </div>
      </div>
      <div className="flex flex-col gap-2 py-2.5 text-[length:var(--u5-fs-sm)]">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[var(--u5-ink-2)]">{tr("客户端配置")}</span>
          <div className="flex items-center gap-2">
            <button type="button" onClick={() => void onCopy("snippet", activeSnippet)} className="u5-btn u5-btn-ghost">
              {copiedKey === "snippet" ? <Check size={13} /> : <Copy size={13} />}
              <span>{copiedKey === "snippet" ? tr("已复制") : tr("复制")}</span>
            </button>
            <button
              type="button"
              onClick={() => setConfigFormat((v) => (v === "closed" ? "agy" : "closed"))}
              className="u5-btn u5-btn-secondary"
            >
              {configFormat !== "closed" ? tr("收起") : tr("查看")}
            </button>
          </div>
        </div>
        {configFormat !== "closed" && (
          <div className="flex flex-col gap-2">
            {compact ? (
              <OutlineSeg<"agy" | "json" | "toml">
                ariaLabel="MCP config format"
                value={configFormat}
                onChange={setConfigFormat}
                options={[
                  { id: "agy", label: "Antigravity" },
                  { id: "json", label: "Claude Code" },
                  { id: "toml", label: "Codex" },
                ]}
              />
            ) : (
              <div className="w-fit">
                <CapsuleSeg<"agy" | "json" | "toml">
                  value={configFormat}
                  onChange={setConfigFormat}
                  options={[
                    { id: "agy", label: "Antigravity (JSON)" },
                    { id: "json", label: "Claude Code (JSON)" },
                    { id: "toml", label: "Codex (TOML)" },
                  ]}
                />
              </div>
            )}
            <pre className="u5-mono whitespace-pre-wrap break-all rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
              {activeSnippet}
            </pre>
          </div>
        )}
      </div>
    </div>
  );
}
