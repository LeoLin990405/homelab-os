/**
 * Safe Web Storage wrappers so private-mode or quota errors never crash callers
 * and never scatter empty catch blocks across the codebase.
 */

function warnStorage(op: string, key: string, err: unknown): void {
  if (typeof console !== "undefined" && typeof console.warn === "function") {
    console.warn(`[storage] ${op}(${key}) failed:`, err);
  }
}

export function safeLocalGet(key: string): string | null {
  if (typeof window === "undefined") return null;
  try {
    return window.localStorage.getItem(key);
  } catch (err) {
    warnStorage("localStorage.getItem", key, err);
    return null;
  }
}

export function safeLocalSet(key: string, value: string): boolean {
  if (typeof window === "undefined") return false;
  try {
    window.localStorage.setItem(key, value);
    return true;
  } catch (err) {
    warnStorage("localStorage.setItem", key, err);
    return false;
  }
}

export function safeLocalRemove(key: string): boolean {
  if (typeof window === "undefined") return false;
  try {
    window.localStorage.removeItem(key);
    return true;
  } catch (err) {
    warnStorage("localStorage.removeItem", key, err);
    return false;
  }
}

export function safeSessionGet(key: string): string | null {
  if (typeof window === "undefined") return null;
  try {
    return window.sessionStorage.getItem(key);
  } catch (err) {
    warnStorage("sessionStorage.getItem", key, err);
    return null;
  }
}

export function safeSessionSet(key: string, value: string): boolean {
  if (typeof window === "undefined") return false;
  try {
    window.sessionStorage.setItem(key, value);
    return true;
  } catch (err) {
    warnStorage("sessionStorage.setItem", key, err);
    return false;
  }
}
