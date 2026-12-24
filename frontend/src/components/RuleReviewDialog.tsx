import { useEffect, useState } from "react";
import { ShieldCheck } from "lucide-react";
import { api, type RuleReview } from "../api/client";
import { DialogSurface } from "./DialogSurface";
import { Button } from "./ui/button";
import { NativeSelect } from "./ui/native-select";
import "./rule-review.css";

type Props = {
  domain: string;
  action: "allow" | "block";
  deviceID?: number;
  deviceName?: string;
  home?: boolean;
  onClose: () => void;
  onSaved: (message: string) => void;
  onNavigate: (path: string) => void;
};

export function RuleReviewDialog({ domain, action, deviceID = 0, deviceName, home = false, onClose, onSaved, onNavigate }: Props) {
  const [review, setReview] = useState<RuleReview>();
  const [profile, setProfile] = useState(0);
  const [revision, retry] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const allow = action === "allow";
  const verb = allow ? "Allow" : "Block";

  useEffect(() => {
    const controller = new AbortController();
    setReview(undefined);
    setError("");
    api.reviewRule(domain, deviceID, home, profile, controller.signal).then((data) => {
      if (!controller.signal.aborted) setReview(data);
    }).catch((failure: Error) => {
      if (!controller.signal.aborted) setError(failure.message);
    });
    return () => controller.abort();
  }, [domain, deviceID, home, profile, revision]);

  const target = review?.targets.find(item => item.id === review.protection_id);
  const devices = review?.affected_devices ?? [];
  const decision = review?.decision;
  const opposite = allow ? decision?.manual_block : decision?.allowlist;
  const alreadySaved = allow ? decision?.allowlist && !review?.temporary : decision?.manual_block;
  const pendingTest = !allow && review?.temporary;
  const canTest = allow && review?.temporary_tests_available && decision?.action === "blocked" && !review.device_warning;
  const replace = opposite && !pendingTest;
  const showSave = !pendingTest && (!alreadySaved || replace);
  const linkKind = opposite ? (allow ? "block" : "allow") : action;

  async function save(test: boolean) {
    if (!review || !target || busy) return;
    setBusy(true);
    try {
      if (test) {
        await api.changeTroubleshooting({ action: "test", device_id: deviceID, client_ip: review.client_ip, protection_id: target.id, domains: [domain] });
        onSaved(`Testing ${domain} for 10 minutes in ${target.name}. Retry the site. You can undo this on Overview.`);
      } else {
        const result = await api.saveRule({ domain, action, device_id: review.assigned ? deviceID : 0, protection_id: target.id, replace_id: opposite?.id ?? 0 });
        const outcome = !result.protection ? "Rule saved. Check current policy" : result.action === "blocked" ? "Blocked now" : "Allowed now";
        onSaved(`${domain} · ${target.name} · ${outcome}. ${result.reason || ""} ${review.device_warning || ""}`.trim());
      }
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Couldn’t save the rule.");
      setBusy(false);
    }
  }

  return <DialogSurface className="rule-review-layer" aria-label="Review rule" onClose={onClose} busy={busy}>
    <section className="rule-review">
      <header><ShieldCheck size={20} aria-hidden="true" /><h2>{verb} this domain?</h2></header>
      <strong className="review-domain">{domain}</strong>
      {deviceName && <p>Request from <strong>{deviceName}</strong></p>}
      {!review && !error && <p role="status">Checking current protection…</p>}
      {review && !review.assigned && !home && <label>Choose a protection
        <NativeSelect disabled={busy} value={profile} onChange={event => { setReview(undefined); setProfile(Number(event.target.value)); }}>
          <option value={0}>Select a protection</option>
          {review.targets.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
        </NativeSelect>
        <small>Faro couldn’t verify the device’s current protection.</small>
      </label>}
      {target && decision && review && <>
        <div className="review-scope">
          <strong>{target.name} · {devices.length} known {devices.length === 1 ? "device" : "devices"}</strong>
          {!!devices.length && <details>
            <summary>View affected devices</summary>
            <ul>{devices.map((label, index) => <li key={index}>{label}</li>)}</ul>
          </details>}
          <p>This affects every device using {target.name}{target.is_default ? ", including new devices without another assignment" : ""}. Only this exact domain changes.</p>
        </div>
        <p>Currently <strong>{decision.action}</strong> in {target.name}. {decision.reason}</p>
        {review.device_warning && <p>{review.device_warning} Changing this rule won’t restore device access.</p>}
        {pendingTest ? <p>A temporary exception takes priority. End the test on Overview or wait for it to expire before blocking.</p>
          : replace ? <p className="review-warning">Saving permanently will remove the existing {allow ? "block" : "allow exception"} in {target.name}. {canTest && "A temporary test leaves that rule intact."}</p>
          : alreadySaved ? <p>This rule is already saved.</p> : null}
        {review.read_only && <p>Make changes on the primary Faro server.</p>}
        <Button variant="link" disabled={busy} onClick={() => onNavigate(pendingTest ? "/" : "/protection?" + new URLSearchParams({ profile: String(target.id), ...(opposite || alreadySaved ? { [linkKind]: domain } : {}) }))}>
          {pendingTest ? "View active tests" : "Review protection rules"}
        </Button>
      </>}
      {error && <div role="alert">{error} <Button variant="outline" onClick={() => retry(value => value + 1)}>Refresh review</Button></div>}
      <footer>
        <Button variant="outline" disabled={busy} onClick={onClose}>Cancel</Button>
        {target && decision && !review?.read_only && !error && <>
          {canTest && <Button variant="outline" disabled={busy} onClick={() => void save(true)}>Test for 10 minutes</Button>}
          {showSave && <Button disabled={busy} onClick={() => void save(false)}>{replace ? `Replace and ${action}` : `${verb} permanently`}</Button>}
        </>}
      </footer>
    </section>
  </DialogSurface>;
}
