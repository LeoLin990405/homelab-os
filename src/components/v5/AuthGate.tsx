import { tr } from "../../i18n/index.ts";
import React, { useEffect, useRef, useState } from "react";
import { HomeLabBrandH } from "./UniFiPrimitives";
import { expectObject, httpRaw } from "../../lib/http";

interface AuthGateProps {
  onUnlocked: () => void;
}

/**
 * Minimalist LAN access gate for non-whitelisted devices:
 * Brand logo + single large-radius pill password input (no button, press Enter/Go to unlock).
 */
export function AuthGate({ onUnlocked }: AuthGateProps) {
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [shakeSeq, setShakeSeq] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const id = window.setTimeout(() => {
      inputRef.current?.focus();
    }, 60);
    return () => window.clearTimeout(id);
  }, []);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submitting || !password) return;
    setSubmitting(true);
    setError("");
    try {
      const res = await httpRaw("/api/v1/auth/login", {
        method: "POST",
        credentials: "same-origin",
        body: { password },
        ignoreUnauthorized: true,
      });
      let data: { ok?: boolean; authenticated?: boolean; error?: string } = {};
      try {
        data = expectObject<{ ok?: boolean; authenticated?: boolean; error?: string }>(await res.json(), tr("登录响应"));
      } catch (err) {
        console.warn("[AuthGate]", err);
      }
      if (res.ok && data.ok && data.authenticated) {
        onUnlocked();
        return;
      }
      setError(data.error || tr("密码错误"));
      setShakeSeq((n) => n + 1);
      setPassword("");
      window.requestAnimationFrame(() => inputRef.current?.focus());
    } catch (err) {
      console.warn("[AuthGate]", err);
      setError(tr("无法连接路由器"));
      setShakeSeq((n) => n + 1);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="fixed inset-0 flex flex-col items-center justify-center bg-[var(--u5-canvas)] px-6 text-[var(--u5-ink)] select-none">
      <style>{`
        @keyframes hlAuthShake {
          0%, 100% { transform: translateX(0); }
          20% { transform: translateX(-6px); }
          40% { transform: translateX(6px); }
          60% { transform: translateX(-4px); }
          80% { transform: translateX(4px); }
        }
      `}</style>
      <div className="-mt-10 flex w-full max-w-[272px] flex-col items-center">
        <div className="mb-8 opacity-95">
          <HomeLabBrandH size={48} />
        </div>
        <form
          onSubmit={handleSubmit}
          key={shakeSeq}
          style={shakeSeq > 0 ? { animation: "hlAuthShake 320ms cubic-bezier(0.36, 0.07, 0.19, 0.97)" } : undefined}
          className="relative w-full"
        >
          <input
            ref={inputRef}
            type="password"
            value={password}
            disabled={submitting}
            onChange={(e) => {
              setPassword(e.target.value);
              if (error) setError("");
            }}
            placeholder={tr("输入访问密码")}
            aria-label={tr("访问密码")}
            autoComplete="current-password"
            enterKeyHint="go"
            className={`h-12 w-full rounded-full border bg-[var(--u5-surface)] px-5 text-center text-[length:var(--u5-fs-lg)] tracking-[0.14em] text-[var(--u5-ink)] shadow-[0_2px_10px_rgba(15,23,42,0.04)] !outline-none focus:!outline-none focus-visible:!outline-none transition-[border-color,box-shadow,background-color] duration-150 placeholder:text-[length:var(--u5-fs-md)] placeholder:tracking-normal placeholder:text-[var(--u5-ink-3)] ${
              error
                ? "border-[var(--u5-bad)]/80 focus:border-[var(--u5-bad)] focus:ring-4 focus:ring-[var(--u5-bad)]/12"
                : "border-[var(--u5-border)] focus:border-[var(--u5-blue)] focus:ring-4 focus:ring-[var(--u5-blue)]/12"
            } ${submitting ? "opacity-70" : ""}`}
          />
          {submitting && (
            <span
              aria-hidden="true"
              className="pointer-events-none absolute right-4 top-1/2 h-4 w-4 -translate-y-1/2 animate-spin rounded-full border-2 border-[var(--u5-ink-3)]/30 border-t-[var(--u5-blue)]"
            />
          )}
        </form>
        <div className="mt-3 h-5 text-center text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]" role="alert">
          {error}
        </div>
      </div>
    </div>
  );
}
