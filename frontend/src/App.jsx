import React, { useState, useEffect, useRef, useCallback } from 'react';
import { Routes, Route, Navigate, useLocation, Link } from 'react-router-dom';
import { useAuth } from './auth/AuthContext';
import Sidebar from './components/Sidebar';
import TenantSelector from './components/TenantSelector';
import SloMonitor from './pages/SloMonitor';
import SlaMonitor from './pages/SlaMonitor';
import TenantSettings from './pages/TenantSettings';
import SyncAccounts from './pages/SyncAccounts';
import ConnectPage from './pages/ConnectPage';
import Events from './pages/Events';
import PushWebhooks from './pages/PushWebhooks';
import ProviderConfig from './pages/ProviderConfig';
import DLQPage from './pages/DLQPage';
import Docs from './pages/Docs';
import SyncActivity from './pages/SyncActivity';
import LoginPage from './pages/LoginPage';
import PeoplesPage from './pages/PeoplesPage';
import OnboardingPage from './pages/OnboardingPage';
import LandingPage from './pages/LandingPage';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const LS_SLO_LIVE      = 'syncal_slo_live';
const LS_ACCOUNTS_LIVE = 'syncal_accounts_live';
const LS_TENANT        = 'syncal_selected_tenant';
const LIVE_INTERVAL_MS = 3_000;

// Route → permission key mapping (must stay in sync with Sidebar.jsx)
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
  // /admin/docs: always visible
};

function useTheme() {
  const [theme, setTheme] = useState(() =>
    document.documentElement.getAttribute('data-theme') || 'light'
  );
  const toggle = () => {
    setTheme(prev => {
      const next = prev === 'dark' ? 'light' : 'dark';
      document.documentElement.setAttribute('data-theme', next);
      localStorage.setItem('syncal_theme', next);
      return next;
    });
  };
  return [theme, toggle];
}

function ThemeToggle({ theme, onToggle }) {
  return (
    <button
      onClick={onToggle}
      title={theme === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
      style={{
        display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
        width: 30, height: 30, borderRadius: 8,
        border: '1px solid var(--border)', background: 'var(--surface)',
        cursor: 'pointer', color: 'var(--fg-secondary)',
        transition: 'background 0.15s, color 0.15s',
        flexShrink: 0,
      }}
    >
      {theme === 'dark' ? (
        <svg width="15" height="15" viewBox="0 0 15 15" fill="none" aria-hidden="true">
          <circle cx="7.5" cy="7.5" r="2.5" stroke="currentColor" strokeWidth="1.3" />
          <path d="M7.5 1v1.5M7.5 12.5V14M1 7.5h1.5M12.5 7.5H14M3.1 3.1l1.05 1.05M10.85 10.85l1.05 1.05M10.85 4.15l1.05-1.05M3.1 11.9l1.05-1.05" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
        </svg>
      ) : (
        <svg width="15" height="15" viewBox="0 0 15 15" fill="none" aria-hidden="true">
          <path d="M13 9.5A6 6 0 0 1 5.5 2a6 6 0 1 0 7.5 7.5z" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      )}
    </button>
  );
}

/* ─── AdminLayout ───────────────────────────────────────────────────────── */

const AdminLayout = ({
  children, title, topbarControls,
  tenants, selectedTenant, onSelectTenant,
  theme, onToggleTheme,
  userPermissions, permissionsLoading, user, onSignOut,
}) => (
  <div className="app-shell">
    <Sidebar
      tenantName={tenants.find(t => t.id === selectedTenant)?.name}
      userPermissions={userPermissions}
      permissionsLoading={permissionsLoading}
    />
    <div className="app-stage">
      <header className="app-topbar">
        <div className="topbar-row topbar-row-title" style={{ justifyContent: 'space-between' }}>
          <h1 className="topbar-title">{title}</h1>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            {topbarControls}
            {topbarControls && <span className="topbar-separator" />}
            <TenantSelector
              tenants={tenants}
              selectedTenantId={selectedTenant}
              onSelect={onSelectTenant}
            />
            <ThemeToggle theme={theme} onToggle={onToggleTheme} />
            {user && (
              <div className="topbar-user">
                {user.picture ? (
                  <img
                    src={user.picture}
                    alt={user.name ?? user.email}
                    className="topbar-avatar"
                    referrerPolicy="no-referrer"
                  />
                ) : (
                  <div className="topbar-avatar topbar-avatar-initials">
                    {(user.name ?? user.email ?? "?")[0].toUpperCase()}
                  </div>
                )}
                <button className="topbar-signout-btn" onClick={onSignOut} title="Sign out">
                  <svg width="13" height="13" viewBox="0 0 13 13" fill="none" aria-hidden="true">
                    <path d="M5 2H2a1 1 0 00-1 1v7a1 1 0 001 1h3" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                    <polyline points="9,9 12,6.5 9,4" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
                    <line x1="12" y1="6.5" x2="5" y2="6.5" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                  </svg>
                </button>
              </div>
            )}
          </div>
        </div>
      </header>
      <main className="app-main">
        {children}
      </main>
    </div>
  </div>
);

/* ─── LiveButton ────────────────────────────────────────────────────────── */

function LiveButton({ live, onToggle, onRefresh, refreshing, lastUpdated }) {
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
      {refreshing ? (
        <div className="meta-pill meta-pill-live"><span className="spinner-tiny" />Updating</div>
      ) : lastUpdated ? (
        <div className="meta-pill">Updated {lastUpdated}</div>
      ) : null}
      <button
        className={`topbar-auto-refresh-btn${live ? ' active' : ''}`}
        onClick={onToggle}
        title={live ? `Live · click to pause` : 'Paused · click to enable'}
      >
        <span className="live-dot" />
        {live ? 'Live' : 'Paused'}
      </button>
      <button className="topbar-primary-btn" onClick={onRefresh} disabled={refreshing}>
        Refresh
      </button>
    </div>
  );
}

/* ─── SloRoute ──────────────────────────────────────────────────────────── */

function SloRoute(lp) {
  const [live, setLive]               = useState(() => localStorage.getItem(LS_SLO_LIVE) !== 'false');
  const [refreshing, setRefreshing]   = useState(false);
  const [lastUpdated, setLastUpdated] = useState(null);
  const doRefreshRef = useRef(null);

  const toggleLive = () => setLive(prev => {
    const next = !prev;
    localStorage.setItem(LS_SLO_LIVE, String(next));
    return next;
  });

  return (
    <AdminLayout title="Platform Health" topbarControls={
      <LiveButton live={live} onToggle={toggleLive} onRefresh={() => doRefreshRef.current?.()} refreshing={refreshing} lastUpdated={lastUpdated} />
    } {...lp}>
      <SloMonitor tenantId={lp.selectedTenant} autoRefresh={live} intervalMs={LIVE_INTERVAL_MS} onRefreshing={setRefreshing} onLastUpdated={setLastUpdated} refreshRef={doRefreshRef} />
    </AdminLayout>
  );
}

/* ─── AccountsRoute ─────────────────────────────────────────────────────── */

function AccountsRoute(lp) {
  const [live, setLive]               = useState(() => localStorage.getItem(LS_ACCOUNTS_LIVE) !== 'false');
  const [refreshing, setRefreshing]   = useState(false);
  const [lastUpdated, setLastUpdated] = useState(null);
  const doRefreshRef = useRef(null);

  const toggleLive = () => setLive(prev => {
    const next = !prev;
    localStorage.setItem(LS_ACCOUNTS_LIVE, String(next));
    return next;
  });

  return (
    <AdminLayout title="Sync Accounts" topbarControls={
      <LiveButton live={live} onToggle={toggleLive} onRefresh={() => doRefreshRef.current?.()} refreshing={refreshing} lastUpdated={lastUpdated} />
    } {...lp}>
      <SyncAccounts tenantId={lp.selectedTenant} live={live} liveIntervalMs={LIVE_INTERVAL_MS} onRefreshing={setRefreshing} onLastUpdated={setLastUpdated} refreshRef={doRefreshRef} />
    </AdminLayout>
  );
}

/* ─── Snackbar ──────────────────────────────────────────────────────────── */

function useSnackbar() {
  const [snackbar, setSnackbar] = useState({ message: '', type: 'success', visible: false });
  const showSnackbar = useCallback((message, type = 'success') => {
    setSnackbar({ message, type, visible: true });
    setTimeout(() => setSnackbar(prev => ({ ...prev, visible: false })), 3000);
  }, []);
  return [snackbar, showSnackbar];
}

function PublicDocsPage() {
  const { user } = useAuth();
  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100vh', background: 'var(--bg)', color: 'var(--fg)' }}>
      <header style={{
        display: "flex",
        alignItems: "center",
        justifyContent: "space-between",
        padding: "0 40px",
        height: 60,
        borderBottom: "1px solid var(--separator)",
        boxSizing: "border-box",
        background: "var(--surface)"
      }}>
        <div style={{ fontWeight: 600, fontSize: 18, letterSpacing: "-0.02em" }}>
          <Link to="/" style={{ color: "var(--fg)", textDecoration: "none" }}>SynCal Docs</Link>
        </div>
        <nav style={{ display: "flex", gap: 24, alignItems: "center" }}>
          <Link to="/" style={{ color: "var(--fg-secondary)", textDecoration: "none", fontSize: 14, fontWeight: 500 }}>Home</Link>
          {!user ? (
            <Link to="/login" style={{
              background: "var(--accent)", color: "#ffffff", padding: "6px 14px", borderRadius: 16,
              textDecoration: "none", fontSize: 13, fontWeight: 500
            }}>
              Sign In
            </Link>
          ) : (
            <Link to="/admin" style={{
              background: "var(--accent)", color: "#ffffff", padding: "6px 14px", borderRadius: 16,
              textDecoration: "none", fontSize: 13, fontWeight: 500
            }}>
              Dashboard
            </Link>
          )}
        </nav>
      </header>
      <div style={{ flex: 1, minHeight: 0, overflow: "hidden" }}>
        <Docs />
      </div>
    </div>
  );
}

/* ─── App (auth guard) ──────────────────────────────────────────────────── */
export default function App() {
  const { user, checking } = useAuth();

  if (checking) return null;

  return (
    <Routes>
      <Route path="/docs" element={<PublicDocsPage />} />
      <Route path="/*" element={
        !user ? (
          <Routes>
            <Route path="/" element={<LandingPage />} />
            <Route path="/login" element={<LoginPage />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Routes>
        ) : (
          <AppContent />
        )
      } />
    </Routes>
  );
}
/* ─── AppContent ────────────────────────────────────────────────────────── */

function AppContent() {
  const { user, signOut, authFetch } = useAuth();
  const [tenants, setTenants] = useState([]);
  const [selectedTenant, setSelectedTenant] = useState(
    () => localStorage.getItem(LS_TENANT) || ''
  );
  const [theme, toggleTheme] = useTheme();
  const [userPermissions, setUserPermissions] = useState([]);
  const [permissionsLoading, setPermissionsLoading] = useState(true);
  const [showWelcome, setShowWelcome] = useState(false);
  const [snackbar, showSnackbar] = useSnackbar();

  const canAccess = useCallback((path) => {
    const required = ROUTE_PERM[path];
    if (!required) return true;
    return userPermissions.includes(required) || userPermissions.includes('admin');
  }, [userPermissions]);

  const fetchPermissions = useCallback(async (tenantId) => {
    if (!tenantId) {
      setPermissionsLoading(false);
      return;
    }
    try {
      const res = await authFetch(`/api/rbac?tenant_id=${tenantId}`);
      if (res.ok) {
        const json = await res.json();
        setUserPermissions(json.permissions || []);
      }
    } catch {}
    setPermissionsLoading(false);
  }, [authFetch]);

  // Check whether this user has any access at all; show welcome screen if not.
  const checkMyAccess = useCallback(async () => {
    try {
      const res = await authFetch('/api/rbac/my-access');
      if (res.ok) {
        const json = await res.json();
        if (!json.has_access) {
          setShowWelcome(true);
        }
      }
    } catch {}
  }, [authFetch]);

  const refreshTenants = useCallback((autoSelectId) => {
    // Fetch via authFetch so the admin session cookie is sent.
    authFetch(`/api/tenants`)
      .then(r => r.ok ? r.json() : fetch(`${API_BASE}/v1/tenants`).then(r2 => r2.json()))
      .then(data => {
        const list = Array.isArray(data) ? data : [];
        setTenants(list);
        if (autoSelectId) {
          // Explicit override (e.g. just created a tenant).
          setSelectedTenant(autoSelectId);
          localStorage.setItem(LS_TENANT, autoSelectId);
          fetchPermissions(autoSelectId);
        } else {
          // Restore stored tenant if it still exists in the list, otherwise fall
          // back to the first tenant. Either way, load permissions once.
          const stored = localStorage.getItem(LS_TENANT);
          const valid  = stored && list.find(t => t.id === stored);
          const pick   = valid ? stored : (list.length > 0 ? list[0].id : '');
          if (pick) {
            setSelectedTenant(pick);
            localStorage.setItem(LS_TENANT, pick);
            fetchPermissions(pick);
          } else {
            setPermissionsLoading(false);
          }
        }
      })
      .catch(() => setPermissionsLoading(false));
  }, [authFetch, fetchPermissions]);

  useEffect(() => {
    refreshTenants();
    checkMyAccess();
  }, []);

  const handleTenantSelect = (id) => {
    setSelectedTenant(id);
    localStorage.setItem(LS_TENANT, id);
    fetchPermissions(id);
  };

  const handleTenantCreated = (newTenant) => {
    setTenants(prev => {
      const exists = prev.find(t => t.id === newTenant.id);
      return exists ? prev : [newTenant, ...prev];
    });
    setSelectedTenant(newTenant.id);
    fetchPermissions(newTenant.id);
  };

  const lp = {
    tenants, selectedTenant, onSelectTenant: handleTenantSelect,
    theme, onToggleTheme: toggleTheme,
    userPermissions, permissionsLoading, user, onSignOut: signOut,
  };

  // While permissions are still loading from the API, render nothing for
  // protected routes so that canAccess() (which starts as false) doesn't
  // immediately fire <Navigate to="/admin" replace /> and overwrite the URL.
  const guardedRoute = (path, element) => {
    if (permissionsLoading) return null;
    return canAccess(path) ? element : <Navigate to="/admin" replace />;
  };

  if (showWelcome) {
    return (
      <OnboardingPage
        onAccessGranted={() => {
          setShowWelcome(false);
          refreshTenants();
        }}
      />
    );
  }

  return (
    <>
      <Routes>
        <Route path="/" element={<Navigate to="/admin" replace />} />

        <Route path="/admin" element={
          guardedRoute('/admin',
            <AdminLayout title="SLA Dashboard" {...lp}>
              <SlaMonitor tenantId={selectedTenant} />
            </AdminLayout>)
        } />

        <Route path="/admin/slo" element={
          guardedRoute('/admin/slo', <SloRoute {...lp} />)
        } />

        <Route path="/admin/activity" element={
          guardedRoute('/admin/activity',
            <AdminLayout title="Sync Activity" {...lp}><SyncActivity tenantId={selectedTenant} /></AdminLayout>)
        } />

        <Route path="/admin/accounts" element={
          guardedRoute('/admin/accounts', <AccountsRoute {...lp} />)
        } />

        <Route path="/admin/providers" element={
          guardedRoute('/admin/providers',
            <AdminLayout title="Provider Configuration" {...lp}><ProviderConfig tenantId={selectedTenant} /></AdminLayout>)
        } />

        <Route path="/admin/console" element={
          guardedRoute('/admin/console',
            <AdminLayout title="Tenant Settings" {...lp}><TenantSettings tenantId={selectedTenant} onTenantCreated={handleTenantCreated} onSelectTenant={handleTenantSelect} /></AdminLayout>)
        } />

        <Route path="/admin/webhooks" element={
          guardedRoute('/admin/webhooks',
            <AdminLayout title="Outbound Webhooks" {...lp}><PushWebhooks tenantId={selectedTenant} /></AdminLayout>)
        } />

        <Route path="/admin/dlq" element={
          guardedRoute('/admin/dlq',
            <AdminLayout title="Dead Letter Queue" {...lp}><DLQPage tenantId={selectedTenant} /></AdminLayout>)
        } />

        <Route path="/admin/people" element={
          guardedRoute('/admin/people',
            <AdminLayout title="People" {...lp}>
              <PeoplesPage selectedTenant={selectedTenant} showSnackbar={showSnackbar} />
            </AdminLayout>)
        } />

        <Route path="/admin/docs" element={<Navigate to="/docs" replace />} />

        <Route path="/connect/:tenantId" element={<ConnectPage />} />
        <Route path="*" element={<Navigate to="/admin" replace />} />
      </Routes>

      <div className={`snackbar snackbar-${snackbar.type}${snackbar.visible ? ' snackbar-visible' : ''}`}>
        {snackbar.message}
      </div>
    </>
  );
}
