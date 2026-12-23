import { activateLang, readLangPreference, resolveLang } from "./index.ts";

/** Picks the language and loads its texts. Must finish before the app modules are imported. */
export async function bootLang(): Promise<void> {
  const next = resolveLang(readLangPreference(), navigator.languages ?? [navigator.language]);
  if (next === "zh") return;
  try {
    const [{ EN }, { SERVER_EN }, { createServerTranslator }] = await Promise.all([
      import("./en.ts"),
      import("./server-en.ts"),
      import("./server.ts"),
    ]);
    activateLang(next, EN, createServerTranslator(SERVER_EN));
    document.documentElement.lang = "en";
    document.querySelector('link[rel="manifest"]')?.setAttribute("href", "/manifest-en.json");
  } catch (err) {
    // The console must stay usable without its dictionary.
    console.warn("[i18n] English texts failed to load:", err);
  }
}
