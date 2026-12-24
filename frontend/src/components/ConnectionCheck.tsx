import { useEffect, useId, useRef, useState } from "react";
import { api, type DNSQuery } from "../api/client";
import { errorMessage } from "../utils/formatting";
import { normalizeLANAddress, recentClientQueries, requestsForDevice } from "../utils/onboarding";
import { Input } from "./ui/input";
import { Button } from "./ui/button";

export function useConnectionCheck(address: string, since: number, onConnected?: (query: DNSQuery) => void) {
  const [target, setTarget] = useState("");
  const [checking, setChecking] = useState(false);
  const [message, setMessage] = useState("");
  const [observed, setObserved] = useState<DNSQuery[] | null>(null);
  const [addresses, setAddresses] = useState<string[]>([]);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);

  function changeTarget(value: string) {
    setTarget(value);
    setObserved(null);
    setMessage("");
  }

  async function check() {
    if (request.current) {
      request.current.abort();
      request.current = null;
      setChecking(false);
      setMessage("Check canceled.");
      return;
    }
    const ip = normalizeLANAddress(target);
    setObserved(null);
    if (target.trim() && (!ip || ip === normalizeLANAddress(address))) {
      setMessage("Enter the device’s Wi-Fi IP address, different from Faro’s address.");
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setMessage("");
    setChecking(true);
    try {
      const recent = recentClientQueries(await api.queries("", controller.signal), address, since);
      if (controller.signal.aborted) return;
      setAddresses(Array.from(new Set(recent.map(query => query.client_ip))));
      let matches = requestsForDevice(recent, target);
      // Busy networks can push a particular phone out of the latest 100 requests.
      if (ip && !matches.length && recent.length) {
        const specific = await api.queries(ip, controller.signal);
        if (controller.signal.aborted) return;
        matches = requestsForDevice(recentClientQueries(specific, address, since), target);
      }
      if (ip && recent.length && !matches.length) {
        setMessage(`Faro saw other devices, but no recent request from ${ip}. Open a new site on that device and check again.`);
        return;
      }
      setObserved(matches);
      if (matches.length) onConnected?.(matches[0]);
    } catch (error) {
      if (!controller.signal.aborted) setMessage(errorMessage(error, "Couldn’t check DNS activity. Try again."));
    } finally {
      if (!controller.signal.aborted) {
        request.current = null;
        setChecking(false);
      }
    }
  }
  return { target, changeTarget, checking, check, observed, addresses, message, hasActivity: Boolean(observed?.length) };
}

export function ConnectionCheck({ state, busy, setup = false }: {
  state: ReturnType<typeof useConnectionCheck>;
  busy?: boolean;
  setup?: boolean;
}) {
  const id = useId();
  const { target, changeTarget, checking, check, observed, addresses, message, hasActivity } = state;
  const latest = observed?.[0];
  return <>
    <label className="grid gap-1 text-sm max-w-sm">Device Wi-Fi IP (optional)
      <Input value={target} onChange={event => changeTarget(event.target.value)} list={id} disabled={busy || checking}
        autoComplete="off" spellCheck={false} placeholder="Any recent device" />
      <datalist id={id}>{addresses.map(ip => <option key={ip} value={ip} />)}</datalist>
    </label>
    <Button type="button" variant={checking || hasActivity ? "outline" : "default"} onClick={() => void check()} disabled={busy}>
      {checking ? "Cancel check" : "Check for DNS activity"}
    </Button>
    <div className={setup ? "onboarding-check-result" : "dashboard-connect-feedback"} role="status" aria-atomic="true">
      {checking ? <p>Checking recent DNS requests…</p> : message ? <p>{message}</p> : latest ? <>
        <p className="onboarding-observed"><strong>{target.trim() ? "Device verified." : "DNS request received."}</strong></p>
        <p>Faro saw <strong>{latest.domain}</strong> from <bdi>{latest.client_ip}</bdi>. {!target.trim() && "Compare this address with your device’s Wi-Fi IP."}</p>
      </> : observed && <>
        <p><strong>{setup ? "No recent client requests found yet." : "No new device request seen yet."}</strong></p>
        <p>Check the DNS address, open another website and try again in a few seconds. A VPN or private DNS may send requests elsewhere.</p>
      </>}
    </div>
  </>;
}
