import { useState } from "react";
import { NavLink } from "react-router-dom";
import "./Sidebar.css";

const Icon = ({ d, viewBox = "0 0 15 15" }) => (
  <svg width="15" height="15" viewBox={viewBox} fill="none" aria-hidden="true">
    <path d={d} stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" strokeLinejoin="round" />
  </svg>
);

const IconGrid = () => (
  <svg width="15" height="15" viewBox="0 0 15 15" fill="none">
    <rect x="1" y="1" width="5.5" height="5.5" rx="1.25" fill="currentColor" />
    <rect x="8.5" y="1" width="5.5" height="5.5" rx="1.25" fill="currentColor" />
    <rect x="1" y="8.5" width="5.5" height="5.5" rx="1.25" fill="currentColor" />
    <rect x="8.5" y="8.5" width="5.5" height="5.5" rx="1.25" fill="currentColor" />
  </svg>
);

const IconPeople = () => (
  <svg width="15" height="15" viewBox="0 0 15 15" fill="none" aria-hidden="true">
    <circle cx="5.5" cy="4.5" r="2.5" stroke="currentColor" strokeWidth="1.25" />
    <path d="M1 13C1 10.5 3 9 5.5 9S10 10.5 10 13" stroke="currentColor" strokeWidth="1.25" strokeLinecap="round" />
    <circle cx="11" cy="5" r="2" stroke="currentColor" strokeWidth="1.2" />
    <path d="M14 12.5C14 10.8 12.7 9.5 11 9.5C10.3 9.5 9.6 9.7 9.1 10.1" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" />
  </svg>
);

// Route → permission key (must match ROUTE_PERM in App.jsx)
const ROUTE_PERM = {
  '/admin':           'sla',
  '/admin/slo':       'slo',
  '/admin/activity':  'activity',
  '/admin/accounts':  'accounts',
  '/admin/providers': 'providers',
  '/admin/console':   'console',
  '/admin/webhooks':  'webhooks',
  '/admin/dlq':       'dlq',
  '/admin/people':    'people',
};

const NAV_SECTIONS = [
  {
    label: "Observability",
    items: [
      { to: "/admin",          label: "SLA Dashboard",   Icon: IconGrid, end: true },
      { to: "/admin/slo",      label: "Platform Health", Icon: () => <Icon d="M1 11 L4 7 L7 9 L10 4 L14 6" /> },
      { to: "/admin/activity", label: "Sync Activity",   Icon: () => <Icon d="M1.5 7.5h12M7.5 1.5v12M4 4l7 7M11 4l-7 7" /> },
    ],
  },
  {
    label: "Sync",
    items: [
      { to: "/admin/accounts", label: "Sync Accounts", Icon: () => <Icon d="M7.5 1.5a6 6 0 1 1 0 12 6 6 0 0 1 0-12zm0 3v3.5l2.5 1.5" /> },
    ],
  },
  {
    label: "Configuration",
    items: [
      { to: "/admin/providers", label: "Provider Config",   Icon: () => <Icon d="M1.5 7.5a6 6 0 1 0 12 0 6 6 0 0 0-12 0zm3-3.5C5.5 5.5 6.5 7 7.5 7s2-1.5 3-3.5M1.5 7.5h12M4.5 11C5.5 9 6.5 7.5 7.5 7.5s2 1.5 3 3.5" /> },
      { to: "/admin/webhooks",  label: "Outbound Webhooks", Icon: () => <Icon d="M2.5 7.5h10M9 3.5l4 4-4 4M1 5.5v4a1 1 0 0 0 1 1h1" /> },
      { to: "/admin/dlq",       label: "Dead Letter Queue", Icon: () => <Icon d="M2 4h11a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1H2a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1zm5.5 3.5L10 5H3l2.5 2.5M1 8h13" /> },
    ],
  },
  {
    label: "Access",
    items: [
      { to: "/admin/console", label: "Tenants", Icon: () => <Icon d="M7.5 9.5a2 2 0 1 0 0-4 2 2 0 0 0 0 4zm4.5-2a4.5 4.5 0 0 1-.3 1.6l1.4 1.1-1 1.7-1.7-.7a4.5 4.5 0 0 1-1.4.8L8.7 14H6.3l-.3-1.8a4.5 4.5 0 0 1-1.4-.7L2.9 12l-1-1.7L3.3 9A4.5 4.5 0 0 1 3 7.5" /> },
      { to: "/admin/people",   label: "People",  Icon: IconPeople },
    ],
  },
];

const DOCS_ITEM = {
  to: "/admin/docs",
  label: "Docs & API",
  Icon: () => <Icon d="M4 6h7M4 10h7M4 14h4M2 3h11a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H2a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1z" />,
};

function Sidebar({ tenantName, userPermissions = [], permissionsLoading = true }) {
  const [collapsed, setCollapsed] = useState(
    () => localStorage.getItem("syncal_sidebar_collapsed") === "true"
  );

  const toggleCollapsed = () => {
    setCollapsed(prev => {
      localStorage.setItem("syncal_sidebar_collapsed", !prev);
      return !prev;
    });
  };

  const canSee = (to) => {
    const required = ROUTE_PERM[to];
    if (!required) return true;               // unprotected routes (e.g. /docs) always visible
    if (permissionsLoading) return false;     // hide everything until permissions are fetched
    return userPermissions.includes(required) || userPermissions.includes('admin');
  };

  return (
    <aside className={`sidebar${collapsed ? " collapsed" : ""}`}>
      <div className="sidebar-header">
        <img
          src="/syncal-logo.png"
          alt="SynCal"
          style={{ width: 28, height: 28, objectFit: 'contain', flexShrink: 0, borderRadius: 4 }}
        />
        {!collapsed && <span className="sidebar-brand">SynCal</span>}
      </div>

      <nav className="sidebar-nav">
        {NAV_SECTIONS.map(section => {
          const visibleItems = section.items.filter(item => canSee(item.to));
          if (visibleItems.length === 0) return null;
          return (
            <div key={section.label} className="sidebar-section">
              {!collapsed && <span className="sidebar-section-label">{section.label}</span>}
              {visibleItems.map(item => (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end ?? false}
                  className={({ isActive }) => `sidebar-link${isActive ? " active" : ""}`}
                  title={collapsed ? item.label : undefined}
                >
                  <span className="sidebar-link-icon"><item.Icon /></span>
                  {!collapsed && <span className="sidebar-link-label">{item.label}</span>}
                </NavLink>
              ))}
            </div>
          );
        })}

        <div className="sidebar-section" style={{ marginTop: 'auto', paddingTop: 8 }}>
          {!collapsed && <span className="sidebar-section-label">Docs</span>}
          <NavLink
            to={DOCS_ITEM.to}
            className={({ isActive }) => `sidebar-link${isActive ? " active" : ""}`}
            title={collapsed ? DOCS_ITEM.label : undefined}
          >
            <span className="sidebar-link-icon"><DOCS_ITEM.Icon /></span>
            {!collapsed && <span className="sidebar-link-label">{DOCS_ITEM.label}</span>}
          </NavLink>
        </div>
      </nav>

      <div className="sidebar-footer">
        {!collapsed && tenantName && (
          <div className="sidebar-scope">
            <span className="sidebar-scope-label">Active Tenant</span>
            <span className="sidebar-scope-value">{tenantName}</span>
          </div>
        )}
        <button
          className="sidebar-collapse-btn"
          onClick={toggleCollapsed}
          title={collapsed ? "Expand" : "Collapse"}
        >
          <svg width="13" height="13" viewBox="0 0 13 13" fill="none">
            {collapsed
              ? <path d="M4 2L8 6.5L4 11" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
              : <path d="M9 2L5 6.5L9 11" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
            }
          </svg>
        </button>
      </div>
    </aside>
  );
}

export default Sidebar;
