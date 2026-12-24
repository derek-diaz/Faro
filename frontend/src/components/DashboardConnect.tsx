import { useState } from "react";
import type { DNSQuery, Setting } from "../api/client";
import { ConnectionCheck, useConnectionCheck } from "./ConnectionCheck";
import { normalizeLANAddress } from "../utils/onboarding";
import { DnsServerAddress } from "./DnsServerAddress";
import "./dashboard-connect.css";

type DashboardConnectProps = {
  readonly settings: Setting[];
  readonly onConnected: (query: DNSQuery) => void;
  readonly onOpenSettings: () => void;
};

export function DashboardConnect({ settings, onConnected, onOpenSettings }: DashboardConnectProps) {
  const address = normalizeLANAddress(settings.find((setting) => setting.key === "faro_lan_ip")?.value ?? "");

  return <section className="dashboard-connect-guide" id="dashboard-connect-guide" aria-labelledby="dashboard-connect-heading">
    <h3 id="dashboard-connect-heading">Try one device on Wi-Fi</h3>
    {address ? <DeviceConnection key={address} address={address} onConnected={onConnected} /> : <>
      <p>First, save the fixed local IP of the computer running Faro in the <strong>Faro LAN address</strong> field. Then return here to connect a device.</p>
      <a href="/settings#general" onClick={(event) => {
        if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        onOpenSettings();
      }}>Open DNS settings</a>
    </>}
  </section>;
}

function DeviceConnection({ address, onConnected }: { readonly address: string; readonly onConnected: (query: DNSQuery) => void }) {
  const [openedAt] = useState(Date.now);
  const connection = useConnectionCheck(address, openedAt, onConnected);

  return <>
    <DnsServerAddress address={address} />
    <ol>
      <li>On your phone, join the same network as Faro. In Wi-Fi settings, open the details for your current network.</li>
      <li>Find its DNS settings, choose manual DNS and enter the address above as the only DNS server. Save and reconnect to Wi-Fi.</li>
      <li>Open a website you haven’t visited recently on that phone, then check here for its request.</li>
    </ol>
    <ConnectionCheck state={connection} />
  </>;
}
