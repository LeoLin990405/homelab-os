import { useState } from "react";
import {
  currentLang,
  readLangPreference,
  resolveLang,
  saveLangPreference,
  tr,
  type LangPreference,
} from "../../i18n/index.ts";
import { CapsuleSeg, OutlineSeg } from "../../components/v5/UniFiPrimitives";

// Each language is written in itself, so it can be found from the other one.
const OPTIONS: Array<{ id: LangPreference; label: string }> = [
  { id: "zh", label: "中文" },
  { id: "en", label: "English" },
  { id: "auto", label: tr("自动") },
];

export function LanguageSetting({ compact }: { compact: boolean }) {
  const [pref, setPref] = useState(readLangPreference);
  const change = (next: LangPreference) => {
    if (!saveLangPreference(next)) return;
    setPref(next);
    if (resolveLang(next, navigator.languages) !== currentLang()) window.location.reload();
  };
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <span className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{tr("语言")}</span>
      {compact ? (
        <div className="w-full">
          <OutlineSeg ariaLabel={tr("语言")} value={pref} onChange={change} options={OPTIONS} />
        </div>
      ) : (
        <CapsuleSeg value={pref} onChange={change} options={OPTIONS} />
      )}
    </div>
  );
}
