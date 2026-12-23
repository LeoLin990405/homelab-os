import { useSyncExternalStore } from "react";

function subscribeToLayout(notify: () => void) {
  const query = window.matchMedia("(min-width: 48rem)");
  query.addEventListener("change", notify);
  return () => query.removeEventListener("change", notify);
}

export function useCompactLayout() {
  return useSyncExternalStore(subscribeToLayout, () => !window.matchMedia("(min-width: 48rem)").matches, () => false);
}
