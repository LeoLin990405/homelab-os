import { tr } from "../../i18n/index.ts";
import { useState } from "react";
import { Button } from "../ui/Primitives";
import { diagnose, type DiagReport } from "./controlModel";

/**
 * Read-only walk of one path: DNS, proxy rule and live connection, device
 * limits, exit. One sentence first, the evidence underneath.
 */
export function ConnectivityDiagnoser({ mac, embedded = false }: { mac?: string; embedded?: boolean }) {
  const [domain, setDomain] = useState("");
  const [busy, setBusy] = useState(false);
  const [report, setReport] = useState<DiagReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const ready = Boolean(mac || domain.trim());

  const run = async () => {
    if (!ready || busy) return;
    setBusy(true);
    setError(null);
    try {
      setReport(await diagnose({ mac, domain: domain.trim().toLowerCase() }));
    } catch (e) {
      setReport(null);
      setError(e instanceof Error ? e.message : tr("诊断失败"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className={embedded ? "control-diag control-diag--embedded" : "ui-panel control-diag"} aria-label={tr("连不通诊断")}>
      {!embedded && <h2>{tr("连不通诊断")}</h2>}
      <div className="control-diag-form">
        <input
          className="u5-input flex-1"
          aria-label={tr("诊断域名")} value={domain} inputMode="url" autoCapitalize="none" autoCorrect="off" spellCheck={false}
          placeholder={mac ? tr("域名，可留空") : tr("域名")}
          onChange={e => setDomain(e.target.value)}
          onKeyDown={e => e.key === "Enter" && void run()}
        />
        <Button className="control-action" variant="primary" disabled={!ready || busy} aria-busy={busy} onClick={() => void run()}>
          {busy ? tr("诊断中") : tr("诊断")}
        </Button>
      </div>
      {error && <p role="alert" className="control-error">{error}</p>}
      {report && (
        <div className="control-diag-result" aria-live="polite">
          <p className="control-diag-verdict" data-tone={report.level}>{report.conclusion}</p>
          <ol>
            {report.steps.map(step => (
              <li key={step.id}>
                <div className="control-diag-step">
                  <span className="control-label">{step.title}</span>
                  <span className="control-chip" data-tone={step.status}>{step.summary}</span>
                </div>
                {step.evidence?.map((line, i) => <p key={i} className="control-diag-evidence">{line}</p>)}
              </li>
            ))}
          </ol>
        </div>
      )}
    </section>
  );
}
