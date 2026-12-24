type OpenString<T extends string> = T | (string & {});

export type AppVersion = {
  name: string;
  version: string;
  display: string;
};

export type ReleaseInfo = {
  version: string;
  display: string;
  url: string;
  name?: string;
  published_at?: string;
};

export type VersionCheck = AppVersion & {
  latest: ReleaseInfo | null;
};

export type DNSRecord = {
  id: number;
  hostname: string;
  type: "A" | "AAAA";
  value: string;
  description: string;
  created_at?: string;
  updated_at?: string;
};

export type Blocklist = {
  id: number;
  name: string;
  url: string;
  retired?: boolean;
  enabled: boolean;
  entry_count: number;
  protection_count?: number;
  last_refreshed_at?: string | null;
  created_at?: string;
  updated_at?: string;
};

export type DomainEntry = {
  id: number;
  domain: string;
  created_at?: string;
};

export type Protection = {
  id: number;
  name: string;
  icon: ProtectionIconKey;
  is_default: boolean;
  blocklist_ids: number[];
  allow_entries: DomainEntry[];
  block_entries: DomainEntry[];
  device_ips: string[];
  device_ids: number[];
  paused_until?: string | null;
  state: "active" | "paused" | "scheduled_off";
  is_active: boolean;
  schedule: ProtectionSchedule;
  created_at?: string;
  updated_at?: string;
};

export type ProtectionSchedule = {
  enabled: boolean;
  days: string;
  start: string;
  end: string;
  timezone: string;
};

export type ProtectionIconKey = "house" | "users" | "baby" | "guest" | "tv" | "gamepad" | "smartphone" | "laptop" | "briefcase" | "lightbulb" | "cpu" | "shield";

export type ProtectionInput = {
  name: string;
  icon: ProtectionIconKey;
  blocklist_ids: number[];
  allow_domains: string[];
  block_domains: string[];
  device_ips: string[];
  device_ids: number[];
  schedule: ProtectionSchedule;
};

export type ProtectionRules = Pick<ProtectionInput, "blocklist_ids" | "allow_domains" | "block_domains">;

export type PreviewGroup = {
  total: number;
  items: { label: string; address?: string; count: number }[];
};

export type RulePreview = {
  requests: number;
  truncated: boolean;
  newly_blocked: PreviewGroup;
  newly_allowed: PreviewGroup;
  still_blocked: PreviewGroup;
  devices: PreviewGroup;
};

export type DNSQuery = {
  device_name?: string;
  id?: number;
  timestamp: string;
  client_ip: string;
  domain: string;
  query_type: string;
  action: "allowed" | "blocked";
  source: string;
  upstream?: string | null;
  latency_ms?: number | null;
  rcode?: string;
  decision_reason?: string;
  decision?: DNSDecision;
};

export type DecisionRule = {
  kind: OpenString<"allowlist" | "manual_block" | "blocklist">;
  id: number;
  name: string;
};

export type DecisionLocalRecord = {
  id: number;
  type: string;
  value: string;
};

export type DNSDecision = {
  action?: "allowed" | "blocked";
  reason?: string;
  protection?: DecisionRule;
  allowlist?: DecisionRule;
  manual_block?: DecisionRule;
  blocklists?: DecisionRule[];
  local_record?: DecisionLocalRecord;
  confidence?: OpenString<"observed" | "inferred" | "configuration_snapshot">;
  captured_at?: string;
  upstream?: string;
  response_code?: string;
};

export type DeviceSummary = {
  device_id: number;
  client_ip: string;
  last_query_ip?: string;
  addresses?: string[];
  address_history?: Array<{
    address: string;
    family: OpenString<"ipv4" | "ipv6">;
    source: string;
    confidence: string;
    first_seen: string;
    last_seen: string;
    current?: boolean;
  }>;
  identity_source?: string;
  name: string;
  display_name?: string;
  name_source?: OpenString<"manual" | "unifi" | "local_dns" | "reverse_dns" | "address" | "unknown">;
  location?: string | null;
  notes?: string | null;
  device_type: string;
  device_icon?: string;
  type_category?: string;
  type_confidence?: OpenString<"high" | "medium" | "unknown">;
  type_source?: OpenString<"manual" | "automatic">;
  classification?: {
    source: OpenString<"manual" | "automatic">;
    definition_id: string;
    predicted_type: string;
    category: string;
    icon: string;
    confidence: OpenString<"high" | "medium" | "unknown">;
    score: number;
    catalog_version: string;
    evidence: Array<{
      kind: OpenString<"hostname" | "domain" | "address" | "conflict">;
      value: string;
      description: string;
      weight: number;
    }>;
    evaluated_at: string;
  };
  total_queries_today: number;
  blocked_queries_today: number;
  block_percentage: number;
  top_domains: CountItem[];
  last_seen?: string | null;
  first_seen?: string | null;
  profile: string;
  protection?: string;
  protection_id: number;
  protection_icon: ProtectionIconKey;
  recent_activity?: DNSQuery[];
  dns_paused?: boolean;
  dns_paused_until?: string | null;
};

export function deviceReference(device: Pick<DeviceSummary, "device_id" | "client_ip">): string {
  return device.device_id ? `id:${device.device_id}` : device.client_ip;
}

export type DeviceInventoryPage = {
  items: DeviceSummary[];
  page: number;
  page_size: number;
  total: number;
  total_pages: number;
  revision: string;
  summary: {
    observed: number;
    active_today: number;
    requests_today: number;
    blocked_today: number;
    most_active_name: string;
    most_active_requests: number;
  };
};

export type DeviceInventoryResult = {
  page: DeviceInventoryPage | null;
  etag: string;
  notModified: boolean;
};

export type ReplayBucket = {
  timestamp: string;
  total: number;
  blocked: number;
};

export type DeviceReplay = {
  client_ip: string;
  range: string;
  from: string;
  to: string;
  bucket_seconds: number;
  total_queries: number;
  blocked_queries: number;
  unique_domains: number;
  queries_per_minute: number;
  first_seen?: string | null;
  last_seen?: string | null;
  buckets: ReplayBucket[];
  top_domains: CountItem[];
  sources: CountItem[];
  events: DNSQuery[];
  truncated: boolean;
};

export type DomainSummary = {
  domain: string;
  total_queries_today: number;
  blocked_queries_today: number;
  first_seen?: string | null;
  last_seen?: string | null;
  clients: CountItem[];
  query_types: CountItem[];
  status: "Allowed" | "Blocked" | "Mixed" | "Not seen";
  current_home_decision: DNSDecision;
  home_allow_exception: boolean;
  recent_queries: DNSQuery[];
  recent_events: FaroEvent[];
};

export type NetworkSummary = {
  headline: string;
  messages: string[];
};

export type FaroEvent = {
  device_id?: number;
  device_name?: string;
  id: string;
  timestamp: string;
  type: OpenString<
    | "dns.query"
    | "dns.blocked"
    | "device.first_seen"
    | "device.alias_updated"
    | "blocklist.installed"
    | "blocklist.updated"
    | "dns.reload"
    | "dns.reload_failed"
    | "upstream.changed"
  >;
  severity: OpenString<"info" | "success" | "warning" | "critical">;
  title: string;
  description: string;
  client_ip?: string | null;
  domain?: string | null;
  metadata: Record<string, unknown>;
  source: string;
  is_read?: boolean;
};

export type ActivityCounts = {
  all: number;
  dns: number;
  cache: number;
  upstream: number;
  blocked: number;
  system: number;
};

export type ActivityTimelineBucket = {
  timestamp: string;
  total: number;
  blocked: number;
};

export type ActivityTimeline = {
  from: string;
  to: string;
  bucket_seconds: number;
  buckets: ActivityTimelineBucket[];
};

export type ActivityRows = Pick<ActivityPage, "items" | "page" | "page_size" | "has_more">;
export type ActivitySummary = Pick<ActivityPage, "total" | "total_pages" | "counts" | "timeline">;

export type ActivityPage = {
  has_more?: boolean;
  items: FaroEvent[];
  page: number;
  page_size: number;
  total: number;
  total_pages: number;
  counts: ActivityCounts;
  timeline: ActivityTimeline | null;
};

export type HealthCard = {
  label: string;
  value: string;
  detail: string;
  status: OpenString<"healthy" | "info" | "warning" | "critical">;
};

export type DashboardStory = {
  section?: "redundancy";
  title: string;
  body: string;
  tone: OpenString<"success" | "info" | "warning" | "critical">;
};

export type WhatsNewItem = {
  label: string;
  subtitle?: string | null;
  device_id?: number;
  client_ip?: string | null;
  id?: number;
};

export type WhatsNew = {
  devices: WhatsNewItem[];
  domains: WhatsNewItem[];
  blocklists: WhatsNewItem[];
  local_records: WhatsNewItem[];
};

export type TrafficHour = {
  start: string;
  end: string;
  total: number;
  blocked: number;
};

export type DashboardSummary = {
  storage_level?: string;
  activity_storage?: MaintenanceStorage["activity_storage"];
  active_trials?: TroubleshootingTrial[];
  active_devices_today: number;
  observed_devices: number;
  total_queries_today: number;
  blocked_queries_today: number;
  block_percentage: number;
  enabled_blocklists: number;
  blocklist_entries: number;
  cache: CacheSummary;
  network_summary: NetworkSummary;
  health_cards: HealthCard[];
  stories: DashboardStory[];
  whats_new: WhatsNew;
  sparklines: Record<string, number[]>;
  traffic_hours?: TrafficHour[];
  top_queried_domains: CountItem[];
  top_blocked_domains: CountItem[];
  top_clients: CountItem[];
  recent_activity: DNSQuery[];
  upstream_health: string;
  upstream_health_status: string;
  upstream_checked_at?: string;
  upstream_probes?: UpstreamProbe[];
  favicon_fetching_enabled: string;
};

export type CacheSummary = {
  enabled: boolean;
  metrics_available: boolean;
  metrics_pending?: boolean;
  entries: number;
  hits_since_restart: number;
  requests_since_restart: number;
  hit_rate_since_restart: number;
  hits_today: number;
  upstream_queries_today: number;
  hit_rate_today: number;
  average_cache_latency_ms: number;
  average_upstream_latency_ms: number;
};

export type CountItem = {
  client_ip?: string;
  device_id?: number;
  label: string;
  count: number;
};

export type Setting = {
  key: string;
  value: string;
  updated_at?: string;
};

export type SearchItem = {
  id?: number;
  kind?: "allow" | "block";
  label: string;
  subtitle?: string | null;
  count?: number;
};

export type SearchResults = {
  domains: SearchItem[];
  devices: SearchItem[];
  events: SearchItem[];
  local_records: SearchItem[];
  rules: SearchItem[];
  blocklists: SearchItem[];
};

export type NotificationsResponse = {
  attention_count: number;
  unread_count: number;
  items: FaroEvent[];
};

export type UpstreamProbe = {
  address: string;
  status: "online" | "unavailable";
  latency_ms: number | null;
  checked_at: string;
  error?: string;
};

export type UpstreamProbeResponse = {
  items: UpstreamProbe[];
};

export type EncryptedUpstreamEndpoint = {
  name: string;
  url: string;
  bootstrap_ips: string[];
};

export type UpstreamCatalogResponse = {
  encrypted_endpoints: EncryptedUpstreamEndpoint[];
};

export type StoragePolicy = {
  queries: number; events: number; backup_count: number; backup_days: number;
  backup_mib: number; database_mib: number; warning: number; critical: number;
  emergency: number; reserve_mib: number;
};
export type Archive = { name: string; created: string; bytes: number; protected?: string; eligible: boolean };
export type MaintenanceAction = "policy" | "cleanup" | "indexes" | "compact" | "delete" | "prune";
export type MaintenanceStorage = {
  policy: StoragePolicy;
  monitor: { level: string; last_run?: string; next_run?: string; error?: string; last_pause?: string;
    stalled: boolean; pending: number; daily_bytes: number | null; days_left: number | null };
  space: { total: number; free: number };
  incomplete: boolean;
  backups: Archive[] | null;
  backup_bytes: number;
  destination_error?: string;
  file_bytes: number;
  wal_bytes: number;
  log_bytes: number;
  cache_bytes: number;
  total_bytes: number;
  redundant_indexes: number;
  database_bytes: number;
  database_used_bytes: number;
  database_reclaimable_bytes: number;
  query_count: number;
  event_count: number;
  oldest_query?: string;
  oldest_event?: string;
  retention_days: number;
  retention_cutoff: string;
  last_pruned_at?: string;
  last_queries_deleted: number;
  last_events_deleted: number;
  activity_storage: {
    status: OpenString<"healthy" | "paused" | "degraded">;
    reason?: string;
    last_error?: string;
    last_failure_at?: string;
  };
};

export type MaintenanceStatus = {
  status: OpenString<"healthy" | "degraded">;
  process_memory_bytes: number;
  uptime_seconds: number;
  storage: MaintenanceStorage;
};

export type CoreDNSDiagnosticFile = {
  name: string;
  kind: OpenString<"corefile" | "hosts">;
  active: string;
  generated: string;
  active_hash?: string;
  generated_hash?: string;
  active_bytes: number;
  generated_bytes: number;
  active_truncated?: boolean;
  generated_truncated?: boolean;
  referenced: boolean;
  matches: boolean;
};

export type CoreDNSDiagnostics = {
  status: OpenString<"healthy" | "drifted" | "not_initialized" | "generator_error" | "unavailable">;
  generated_at: string;
  bootstrapped: boolean;
  active_corefile_hash?: string;
  generated_corefile_hash?: string;
  reloads_total: number;
  reload_failures_total: number;
  files: CoreDNSDiagnosticFile[];
  error?: string;
};

export type PruneResult = {
  reusable: number;
  backups_removed: number;
  queries_deleted: number;
  events_deleted: number;
  before_bytes: number;
  after_bytes: number;
  reclaimed_bytes: number;
  retention_days: number;
  cutoff: string;
  compacted: boolean;
  completed_at: string;
};

export type BackupRestoreResult = {
  ok: boolean;
  restored_at: string;
  backup_created: string;
  dns_reloaded: boolean;
  warning?: string;
  requires_login: boolean;
};

export type UnifiSite = {
  id: string;
  internalReference?: string;
  name: string;
};

export type UnifiCertificate = {
  fingerprint_sha256: string;
  subject: string;
  issuer: string;
  expires_at: string;
};

export type UnifiConnectionTest = {
  ok: boolean;
  sites: UnifiSite[];
  requires_certificate_trust: boolean;
  certificate?: UnifiCertificate;
};

export type UnifiStatus = {
  configured: boolean;
  enabled: boolean;
  base_url: string;
  site_id: string;
  site_name: string;
  api_key_configured: boolean;
  tls_mode: OpenString<"verified" | "pinned">;
  tls_fingerprint?: string;
  last_sync_at?: string;
  last_error?: string;
  synced_devices: number;
};

export type UnifiSyncResult = {
  synced_devices: number;
  skipped: number;
  completed_at: string;
};

export type AuthStatus = {
  configured: boolean;
  authenticated: boolean;
  onboarding_complete: boolean;
  username?: string;
};

export type RedundancyRole = "standalone" | "controller" | "replica";

export type RedundancyPublicStatus = {
  role: RedundancyRole;
  home_id?: string;
  node_id: string;
  node_name: string;
  controller_url?: string;
  config_revision: number;
  last_sync_at?: string;
  last_error?: string;
};

export type RedundancyNode = {
  node_id: string;
  name: string;
  lan_address?: string;
  role: "controller" | "replica";
  online: boolean;
  config_revision: number;
  last_seen_at?: string;
  last_sync_at?: string;
  last_error?: string;
  revisions_behind: number;
  behind_seconds: number;
  dns_status: "available" | "unavailable" | "stale" | "unreported";
  dns?: {
    checked_at: string;
    totals?: { requests: number; server_failures: number; mean_response_ms?: number; requests_per_second?: number };
  };
};

export type RedundancyStatus = RedundancyPublicStatus & {
  healthy: boolean;
  controller_name?: string;
  lan_address?: string;
  nodes: RedundancyNode[];
};

export type PairingCode = {
  code: string;
  expires_at: string;
};

const API_BASE = import.meta.env.VITE_API_BASE_URL ?? "";
const BROWSER_TIMEZONE = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

function notifyUnauthorized(response: Response) {
  if (response.status === 401) window.dispatchEvent(new Event("faro:unauthorized"));
}

export class FaroStartingError extends Error {}

async function ensureResponseOK(response: Response) {
  if (response.ok) return;
  const body = await response.json().catch(() => ({ error: response.statusText }));
  if (response.status === 503 && body.code === "faro_starting") throw new FaroStartingError(body.error);
  throw new Error(body.error ?? response.statusText);
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${API_BASE}${path}`, {
    headers: { "Content-Type": "application/json", "X-Faro-Timezone": BROWSER_TIMEZONE, ...init?.headers },
    ...init
  });
  notifyUnauthorized(response);
  await ensureResponseOK(response);
  return await response.json() as T;
}

async function deviceInventoryRequest(
  options: { page: number; pageSize: number; search: string; sort: string; direction: string; activeToday: boolean; withHistory: boolean },
  etag = "",
  signal?: AbortSignal
): Promise<DeviceInventoryResult> {
  const query = new URLSearchParams({
    format: "page",
    page: String(options.page),
    page_size: String(options.pageSize),
    search: options.search,
    sort: options.sort,
    direction: options.direction,
    active_today: String(options.activeToday),
    with_history: String(options.withHistory)
  });
  const response = await fetch(`${API_BASE}/api/devices?${query}`, {
    signal,
    headers: {
      "Content-Type": "application/json",
      "X-Faro-Timezone": BROWSER_TIMEZONE,
      ...(etag ? { "If-None-Match": etag } : {})
    }
  });
  notifyUnauthorized(response);
  if (response.status === 304) {
    return { page: null, etag: response.headers.get("ETag") ?? etag, notModified: true };
  }
  await ensureResponseOK(response);
  return {
    page: await response.json() as DeviceInventoryPage,
    etag: response.headers.get("ETag") ?? "",
    notModified: false
  };
}

async function backupRequest(path: string, init: RequestInit): Promise<Response> {
  const response = await fetch(`${API_BASE}${path}`, {
    ...init,
    headers: { "X-Faro-Timezone": BROWSER_TIMEZONE, ...init.headers }
  });
  notifyUnauthorized(response);
  await ensureResponseOK(response);
  return response;
}

export type TroubleshootingTrial = {
  id: number; token: string; device_id: number; client_ip: string; protection_id: number; protection_name: string; domain: string; expires_at: string;
};
export type TroubleshootingReport = {
  client_ip: string; device_id: number; protection_id: number; protection_name: string; since: string;
  items: { domain: string; requests: number; blocked: number; failed: number; last_seen: string; decision: DNSDecision & { action: string; reason: string } }[];
  trials: TroubleshootingTrial[]; truncated: boolean; temporary_tests_available: boolean;
};

export type RuleReview = {
  affected_devices?: string[];
  targets: { id: number; name: string; is_default: boolean }[];
  protection_id: number;
  client_ip: string;
  assigned: boolean;
  temporary_tests_available: boolean;
  read_only: boolean;
  temporary?: boolean;
  device_warning?: string;
  decision?: DNSDecision;
};

export const api = {
  reviewRule: (domain: string, deviceID: number, home: boolean, profile: number, signal: AbortSignal) => {
    const params = new URLSearchParams({ domain, device_id: String(deviceID), home: String(home) });
    if (profile) params.set("protection_id", String(profile));
    return request<RuleReview>("/api/rule-review?" + params, { signal });
  },
  saveRule: (input: { domain: string; action: "allow" | "block"; device_id: number; protection_id: number; replace_id: number }) =>
    request<DNSDecision>("/api/rule-review", { method: "POST", body: JSON.stringify(input) }),
  troubleshooting: (clientIP: string, since: string) => request<TroubleshootingReport>(`/api/troubleshooting?client_ip=${encodeURIComponent(clientIP)}&since=${encodeURIComponent(since)}`),
  changeTroubleshooting: (input: { action: "test" | "keep" | "undo"; client_ip: string; device_id: number; protection_id: number; domains: string[]; token?: string }) => request<{ token?: string; expires_at?: string; ok?: boolean }>("/api/troubleshooting", { method: "POST", body: JSON.stringify(input) }),
	version: () => request<AppVersion>("/api/version"),
	versionCheck: () => request<VersionCheck>("/api/version/check"),
	authStatus: () => request<AuthStatus>("/api/auth/status"),
  setupAuth: (username: string, password: string) => request<{ ok: boolean; username: string }>("/api/auth/setup", { method: "POST", body: JSON.stringify({ username, password }) }),
  login: (username: string, password: string) => request<{ ok: boolean; username: string }>("/api/auth/login", { method: "POST", body: JSON.stringify({ username, password }) }),
  logout: () => request<{ ok: boolean }>("/api/auth/logout", { method: "POST" }),
  changePassword: (currentPassword: string, newPassword: string) =>
    request<{ ok: boolean }>("/api/auth/password", { method: "POST", body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }) }),
  redundancyPublic: () => request<RedundancyPublicStatus>("/api/redundancy/public"),
  redundancyStatus: () => request<RedundancyStatus>("/api/redundancy"),
  leaveRedundancy: () =>
    request<{ status: RedundancyPublicStatus }>("/api/redundancy", { method: "DELETE" }),
  startRedundancyPairing: (nodeName: string) =>
    request<PairingCode>("/api/redundancy/pairing", { method: "POST", body: JSON.stringify({ node_name: nodeName }) }),
  joinRedundancy: (input: { controller_url: string; pairing_code: string; node_name: string; lan_address: string }) =>
    request<{ status: RedundancyPublicStatus }>("/api/redundancy/join", { method: "POST", body: JSON.stringify(input) }),
  removeRedundancyNode: (nodeID: string) =>
    request<{ ok: boolean }>(`/api/redundancy/nodes/${encodeURIComponent(nodeID)}`, { method: "DELETE" }),
  dashboard: () => request<DashboardSummary>("/api/dashboard"),
  queries: (search = "", signal?: AbortSignal) => request<DNSQuery[]>(`/api/queries?search=${encodeURIComponent(search)}`, { signal }),
  event: (id: number, signal?: AbortSignal) => request<FaroEvent>(`/api/events/${id}`, { signal }),
  events: <T = ActivityPage>(search = "", scope = "all", page = 1, pageSize = 50, range = "all", from = "", to = "", signal?: AbortSignal, detail?: "rows" | "summary") => {
    const params = new URLSearchParams({ search, scope, page: String(page), page_size: String(pageSize) });
    if (detail) params.set("detail", detail);
    if (range && range !== "all") params.set("range", range);
    if (from) params.set("from", from);
    if (to) params.set("to", to);
    return request<T>(`/api/events?${params.toString()}`, { signal });
  },
  notifications: () => request<NotificationsResponse>("/api/notifications"),
  markNotificationRead: (id: string) => request<{ ok: boolean }>(`/api/notifications/${encodeURIComponent(id)}/read`, { method: "PUT" }),
  dismissNotification: (id: string) => request<{ ok: boolean }>(`/api/notifications/${encodeURIComponent(id)}`, { method: "DELETE" }),
  markAllNotificationsRead: () => request<{ ok: boolean }>("/api/notifications/read-all", { method: "POST" }),
  upstreamCatalog: () => request<UpstreamCatalogResponse>("/api/upstreams/catalog"),
  probeUpstreams: (addresses: string[], transport: "encrypted" | "standard" = "standard") =>
    request<UpstreamProbeResponse>("/api/upstreams/probe", { method: "POST", body: JSON.stringify({ addresses, transport }) }),
  devices: () => request<DeviceSummary[]>("/api/devices"),
  deviceInventory: deviceInventoryRequest,
  device: (clientIP: string, signal?: AbortSignal) => request<DeviceSummary>(`/api/devices/${encodeURIComponent(clientIP)}`, { signal }),
  deviceReplay: (clientIP: string, range = "7d") => request<DeviceReplay>(`/api/devices/${encodeURIComponent(clientIP)}/replay?range=${encodeURIComponent(range)}`),
  updateDeviceAlias: (clientIP: string, alias: { name: string; location?: string; notes?: string; device_type?: string }) =>
    request<{ ok: boolean }>(`/api/devices/${encodeURIComponent(clientIP)}/alias`, { method: "PUT", body: JSON.stringify(alias) }),
  domainSummary: (domain: string, signal?: AbortSignal) => request<DomainSummary>(`/api/domains/${encodeURIComponent(domain)}/summary?include_events=false`, { signal }),
  search: (q: string, signal?: AbortSignal) => request<SearchResults>(`/api/search?q=${encodeURIComponent(q)}`, { signal }),
  records: () => request<DNSRecord[]>("/api/dns-records"),
  createRecord: (record: Omit<DNSRecord, "id">) =>
    request<{ id: number }>("/api/dns-records", { method: "POST", body: JSON.stringify(record) }),
  updateRecord: (record: DNSRecord) =>
    request<{ ok: boolean }>(`/api/dns-records/${record.id}`, { method: "PUT", body: JSON.stringify(record) }),
  deleteRecord: (id: number) => request<{ ok: boolean }>(`/api/dns-records/${id}`, { method: "DELETE" }),
  blocklists: () => request<Blocklist[]>("/api/blocklists"),
  createBlocklist: (blocklist: { name: string; url: string; enabled: boolean; assign_to_default?: boolean }) =>
    request<{ id: number; entry_count: number }>("/api/blocklists", { method: "POST", body: JSON.stringify(blocklist) }),
  updateBlocklist: (blocklist: Blocklist) =>
    request<{ ok: boolean }>(`/api/blocklists/${blocklist.id}`, { method: "PUT", body: JSON.stringify(blocklist) }),
  refreshBlocklist: (id: number) => request<{ entry_count: number }>(`/api/blocklists/${id}/refresh`, { method: "POST" }),
  refreshBlocklists: () => request<{ updated: number; entry_count: number; skipped?: string[] }>("/api/blocklists/refresh", { method: "POST" }),
  deleteBlocklist: (id: number) => request<{ ok: boolean }>(`/api/blocklists/${id}`, { method: "DELETE" }),
  protections: () => request<Protection[]>("/api/protections"),
  previewProtection: (id: number, rules: ProtectionRules, signal: AbortSignal) =>
    request<RulePreview>(`/api/protections/${id}/preview`, { method: "POST", body: JSON.stringify(rules), signal }),
  createProtection: (protection: ProtectionInput) =>
    request<{ id: number }>("/api/protections", { method: "POST", body: JSON.stringify(protection) }),
  updateProtection: (id: number, protection: ProtectionInput) =>
    request<{ ok: boolean }>(`/api/protections/${id}`, { method: "PUT", body: JSON.stringify(protection) }),
  pauseProtection: (id: number, until: string) =>
    request<{ ok: boolean; paused_until?: string | null }>(`/api/protections/${id}/pause`, { method: "PUT", body: JSON.stringify({ until }) }),
  deleteProtection: (id: number) => request<{ ok: boolean }>(`/api/protections/${id}`, { method: "DELETE" }),
  assignDeviceProtection: (clientIP: string, protectionID: number) =>
    request<{ ok: boolean }>(`/api/devices/${encodeURIComponent(clientIP)}/protection`, { method: "PUT", body: JSON.stringify({ protection_id: protectionID }) }),
  pauseDeviceDNS: (clientIP: string, until: string) =>
    request<{ ok: boolean; paused_until?: string | null }>(`/api/devices/${encodeURIComponent(clientIP)}/pause`, { method: "PUT", body: JSON.stringify({ until }) }),
  allowlist: () => request<DomainEntry[]>("/api/allowlist"),
  settings: () => request<Setting[]>("/api/settings"),
  updateSettings: (settings: Record<string, string>) =>
    request<{ ok: boolean }>("/api/settings", { method: "PUT", body: JSON.stringify(settings) }),
  unifiStatus: () => request<UnifiStatus>("/api/integrations/unifi"),
  testUnifi: (input: { base_url: string; api_key: string; tls_fingerprint?: string }) =>
    request<UnifiConnectionTest>("/api/integrations/unifi/test", { method: "POST", body: JSON.stringify(input) }),
  configureUnifi: (input: { base_url: string; api_key: string; site_id: string; tls_fingerprint?: string }) =>
    request<UnifiStatus>("/api/integrations/unifi", { method: "PUT", body: JSON.stringify(input) }),
  syncUnifi: () => request<UnifiSyncResult>("/api/integrations/unifi/sync", { method: "POST" }),
  disconnectUnifi: () => request<{ ok: boolean }>("/api/integrations/unifi", { method: "DELETE" }),
  maintenance: () => request<MaintenanceStatus>("/api/maintenance"),
  corednsDiagnostics: () => request<CoreDNSDiagnostics>("/api/diagnostics/coredns"),
  previewStorage: (policy: StoragePolicy) =>
    request<{ counts: Record<string, number>; eligible: number; archive_unavailable: boolean }>("/api/maintenance", { method: "POST", body: JSON.stringify({ action: "preview", policy }) }),
  maintain: (action: MaintenanceAction, policy: StoragePolicy, backup?: string) =>
    request<PruneResult>("/api/maintenance", { method: "POST", body: JSON.stringify({ action, policy, backup, retention_days: policy.queries, confirm: true }) }),
  exportBackup: async (passphrase: string) => {
    const response = await backupRequest("/api/backups", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ passphrase })
    });
    const disposition = response.headers.get("Content-Disposition") ?? "";
    const filenameMatch = /filename="([^"]+)"/.exec(disposition);
    const filename = filenameMatch?.[1] ?? "faro-backup.faro-backup";
    return { blob: await response.blob(), filename };
  },
  restoreBackup: async (file: File, passphrase: string) => {
    const body = new FormData();
    body.append("passphrase", passphrase);
    body.append("backup", file);
    const response = await backupRequest("/api/backups/restore", { method: "POST", body });
    return await response.json() as BackupRestoreResult;
  },
  reload: () => request<{ ok: boolean }>("/api/reload", { method: "POST" })
};
