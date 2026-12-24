import { PageHeader } from "./PageHeader";
import { Button } from "./ui/button";
import { DropdownMenu, DropdownMenuTrigger, DropdownMenuContent, DropdownMenuGroup, DropdownMenuLabel, DropdownMenuItem, DropdownMenuSeparator } from "./ui/dropdown-menu";
import {
	Activity,
	ArrowUpRight,
	BarChart3,
	Bell,
	CheckCircle2,
	ChevronDown,
	ChevronLeft,
	Database,
	ExternalLink,
	MonitorSmartphone,
	LogOut,
	Menu,
	Network,
	Router,
	Search,
	Settings,
	ShieldCheck,
	X
} from "lucide-react";
import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { useState } from "react";
import type { AppVersion, NotificationsResponse, ReleaseInfo } from "../api/client";
import { AboutDialog } from "./AboutDialog";
import type { Page } from "../App";
import { BrandLogo } from "./BrandLogo";
import { AppearanceMenu } from "./AppearanceMenu";
import type { ThemeMode } from "../theme";

const navItems: { id: Page; label: string; description: string; href: string; icon: LucideIcon }[] = [
  { id: "dashboard", label: "Overview", description: "", href: "/", icon: BarChart3 },
  { id: "devices", label: "Devices", description: "See which devices are active on your network.", href: "/devices", icon: MonitorSmartphone },
  { id: "protection", label: "Protection", description: "Home covers every device by default. Add a setup only when some devices need different blocking or exceptions.", href: "/protection", icon: ShieldCheck },
  { id: "queries", label: "Activity", description: "Explore DNS requests, blocks, and system changes.", href: "/activity", icon: Activity },
  { id: "settings", label: "Settings", description: "Configure DNS behavior and Faro preferences.", href: "/settings", icon: Settings },
  { id: "blocklists", label: "Blocklists", description: "Install, update, pause, and remove filtering sources.", href: "/blocklists", icon: Database },
  { id: "upstreams", label: "DNS providers", description: "Choose the providers Faro asks for public domain addresses.", href: "/upstreams", icon: Network },
  { id: "records", label: "Local names", description: "Give services on your network easy-to-remember names with local DNS records.", href: "/local-dns", icon: Router }
];

const primaryPages: Page[] = ["dashboard", "devices", "protection", "queries", "settings"];
const protectionPages: Page[] = ["protection", "blocklists"];
const settingsPages: Page[] = ["settings", "upstreams", "records"];

type LayoutProps = {
  readonly page: Page;
  readonly overviewStatus: { headline: string; tone: string };
  readonly setPage: (page: Page) => void;
  readonly themeMode: ThemeMode;
  readonly onThemeModeChange: (mode: ThemeMode) => void;
  readonly children: ReactNode;
  readonly apiState: "checking" | "online" | "offline";
  readonly onOpenSearch: () => void;
  readonly notifications: NotificationsResponse;
  readonly onOpenNotifications: () => void;
  readonly username: string;
  readonly onSignOut: () => Promise<void>;
  readonly appVersion: AppVersion | null;
  readonly releaseUpdate: ReleaseInfo | null;
  readonly showReleaseUpdate: boolean;
  readonly onDismissReleaseUpdate: () => void;
};

export function Layout({ page, overviewStatus, setPage, themeMode, onThemeModeChange, children, apiState, onOpenSearch, notifications, onOpenNotifications, username, onSignOut, appVersion, releaseUpdate, showReleaseUpdate, onDismissReleaseUpdate }: LayoutProps) {
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [aboutOpen, setAboutOpen] = useState(false);
  const currentPage = navItems.find((item) => item.id === page) ?? navItems[0];
  const sectionPages = protectionPages.includes(page) ? protectionPages : settingsPages.includes(page) ? settingsPages : [];
  const primaryPage = sectionPages[0] ?? page;
  const apiStatusTitle = getApiStatusTitle(apiState);
  const apiStatusLabel = getApiStatusLabel(apiState);
  return (
    <div className="app-shell">
      <aside className={mobileNavOpen ? "sidebar mobile-nav-open" : "sidebar"}>
        <div className="brand">
          <BrandLogo />
          <strong className="brand-wordmark">Faro</strong>
          <button className="mobile-nav-toggle" type="button" aria-expanded={mobileNavOpen} aria-controls="primary-navigation" onClick={() => setMobileNavOpen((open) => !open)}>
            {mobileNavOpen ? <X size={18} /> : <Menu size={18} />}
            <span>{mobileNavOpen ? "Close" : "Menu"}</span>
          </button>
        </div>

        <nav id="primary-navigation" aria-label="Primary navigation">
          {navItems.filter((item) => primaryPages.includes(item.id)).map((item) => {
            const Icon = item.icon;
            return (
              <a
                key={item.id}
                className={primaryPage === item.id ? "nav-item active" : "nav-item"}
                href={item.href}
                aria-current={page === item.id ? "page" : undefined}
                onClick={(event) => {
                  if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
                  event.preventDefault();
                  setPage(item.id);
                  setMobileNavOpen(false);
                }}
              >
                <Icon size={18} />
                <span>{item.label}</span>
              </a>
            );
          })}
        </nav>
        <div className={releaseUpdate ? "sidebar-footer has-release-update" : "sidebar-footer"}>
          <span>{releaseUpdate ? "Next version" : "Version"}</span>
          <button
            className={releaseUpdate ? "sidebar-version-button has-release-update" : "sidebar-version-button"}
            type="button"
            title={releaseUpdate ? `About Faro · ${releaseUpdate.display} available` : "About Faro"}
            aria-label={releaseUpdate ? `About Faro. Now ${appVersion?.display ?? "checking"}; next ${releaseUpdate.display} is available.` : `About Faro ${appVersion?.display ?? "application version"}`}
            onClick={() => {
              setMobileNavOpen(false);
              setAboutOpen(true);
            }}
          >
            {releaseUpdate ? (
              <>
                <span className="sidebar-version-current">Now {appVersion?.display ?? "checking"}</span>
                <span className="sidebar-version-next">Next {releaseUpdate.display}</span>
              </>
            ) : appVersion?.display ?? "Checking"}
          </button>
        </div>
      </aside>

      <main className="main">
        <PageHeader title={currentPage.label} description={page === "dashboard"
          ? <span className={`overview-headline ${overviewStatus.tone}`} role="status">{overviewStatus.headline}</span>
          : currentPage.description} actions={<>
            <Button variant="outline" className="gap-2 bg-card" onClick={onOpenSearch}>
              <Search size={17} />
              <span className="max-[350px]:sr-only">Search Faro</span>
              <kbd className="rounded bg-muted px-1 text-[10px] text-muted-foreground pointer-coarse:hidden">Ctrl K</kbd>
            </Button>
            {page !== "dashboard" && <div className={`system-status ${apiState}`} title={apiStatusTitle}>
              <CheckCircle2 size={17} />
              <span>{apiStatusLabel}</span>
            </div>}
            <Button variant="ghost" size="icon" className="notification-button relative" onClick={onOpenNotifications} aria-label="Network updates">
              <Bell size={18} />
              {notifications.unread_count > 0 && <span>{Math.min(notifications.unread_count, 9)}</span>}
            </Button>
            <AppearanceMenu themeMode={themeMode} onThemeModeChange={onThemeModeChange} />
            <DropdownMenu>
              <DropdownMenuTrigger render={<Button variant="ghost" className="gap-2" aria-label={`Account menu for ${username}`} />}><UserBadge username={username} /><ChevronDown size={14} /></DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="min-w-48">
                <DropdownMenuGroup><DropdownMenuLabel>Signed in as {username}</DropdownMenuLabel>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem onClick={() => setPage("settings")}><Settings size={16} />Settings</DropdownMenuItem>
                  <DropdownMenuItem onClick={() => void onSignOut()}><LogOut size={16} />Sign out</DropdownMenuItem>
                </DropdownMenuGroup>
              </DropdownMenuContent>
            </DropdownMenu>
        </>} />
        {showReleaseUpdate && releaseUpdate && (
          <aside className="update-banner" role="status" aria-label={`Faro ${releaseUpdate.display} update available`}>
            <span className="update-banner-icon" aria-hidden="true"><ArrowUpRight size={18} /></span>
            <div className="update-banner-copy">
              <span className="update-banner-eyebrow">New release available</span>
              <strong>Faro {releaseUpdate.display} is available.</strong>
              <span className="update-banner-current">You’re running {appVersion?.display ?? "an earlier version"}.</span>
            </div>
            <div className="update-banner-actions">
              <a href={releaseUpdate.url} target="_blank" rel="noreferrer">
                View release <ExternalLink size={15} />
              </a>
              <button className="update-banner-dismiss" type="button" onClick={onDismissReleaseUpdate} aria-label={`Dismiss Faro ${releaseUpdate.display} update`} title="Dismiss update">
                <X size={16} />
              </button>
            </div>
          </aside>
        )}
        <div className="main-content">
          {sectionPages.length > 0 && <nav className={`section-navigation ${primaryPage === "settings" ? "settings-page-navigation" : ""}`} aria-label={primaryPage === "protection" ? "Protection pages" : "Settings pages"}>
            {sectionPages.map((id) => {
              const item = navItems.find((entry) => entry.id === id)!;
              const Icon = item.icon;
              const label = id === "protection" ? "Protection setups" : id === "settings" ? "Preferences" : item.label;
              return <a key={id} href={item.href} aria-current={page === id ? "page" : undefined} onClick={(event) => {
                if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
                event.preventDefault();
                setPage(id);
              }}><Icon size={16} /><span>{label}</span></a>;
            })}
          </nav>}
          {(page === "records" || page === "upstreams") && <a className="settings-directory-back" href="/settings" onClick={(event) => {
            if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
            event.preventDefault();
            setPage("settings");
          }}><ChevronLeft size={16} />All settings</a>}
          {children}
        </div>
      </main>
      <AboutDialog open={aboutOpen} onClose={() => setAboutOpen(false)} appVersion={appVersion} releaseUpdate={releaseUpdate} />
    </div>
  );
}

function UserBadge({ username }: { readonly username: string }) {
  return <span className="user-badge" aria-hidden="true">{username.slice(0, 1).toUpperCase()}</span>;
}

function getApiStatusTitle(apiState: LayoutProps["apiState"]) {
  switch (apiState) {
    case "online":
      return "Faro's control plane is responding; DNS and upstream health are shown on the dashboard";
    case "offline":
      return "Faro API is not responding";
    default:
      return "Checking Faro services";
  }
}

function getApiStatusLabel(apiState: LayoutProps["apiState"]) {
  switch (apiState) {
    case "online":
      return "Faro is online";
    case "offline":
      return "Offline";
    default:
      return "Checking";
  }
}
