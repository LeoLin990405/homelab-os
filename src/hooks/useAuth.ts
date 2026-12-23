import { tr } from "../i18n/index.ts";
import { useCallback, useEffect, useState } from "react";
import { expectObject, httpRaw, subscribeUnauthorized } from "../lib/http";

export type AuthStatus = "checking" | "locked" | "authenticated" | "offline";

export function useAuth(enabled = true) {
  const [authState, setAuthState] = useState<AuthStatus>(enabled ? "checking" : "authenticated");
  const [retrySeq, setRetrySeq] = useState(0);

  useEffect(() => {
    if (!enabled) return;
    let alive = true;
    const check = async () => {
      try {
        const res = await httpRaw("/api/v1/auth/status", {
          cache: "no-store",
          credentials: "same-origin",
          ignoreUnauthorized: true,
        });
        if (!alive) return;
        if (res.ok) {
          const raw: unknown = await res.json();
          const data = expectObject(raw, tr("认证状态"));
          if (typeof data.authenticated !== "boolean") {
            setAuthState("offline");
            return;
          }
          setAuthState(data.authenticated ? "authenticated" : "locked");
          return;
        }
        setAuthState(res.status === 401 ? "locked" : "offline");
      } catch (err) {
        if (alive) {
          console.warn("[useAuth] check failed:", err);
          setAuthState("offline");
        }
      }
    };
    void check();
    const unsub = subscribeUnauthorized(() => {
      if (alive) setAuthState("locked");
    });
    return () => {
      alive = false;
      unsub();
    };
  }, [enabled, retrySeq]);

  const unlock = useCallback(() => setAuthState("authenticated"), []);
  const retry = useCallback(() => {
    setAuthState("checking");
    setRetrySeq((n) => n + 1);
  }, []);

  return { authState, unlock, retry };
}
