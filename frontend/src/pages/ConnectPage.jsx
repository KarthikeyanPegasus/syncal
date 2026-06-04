import React, { useState, useEffect } from 'react';
import { useParams, useSearchParams } from 'react-router-dom';
import { ProviderLogo, PROVIDERS } from '../components/ProviderLogos';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const PROVIDER_MAP = Object.fromEntries(PROVIDERS.map(p => [p.id, p]));

const DIRECTION_OPTIONS = [
  { value: 'both',     label: 'Both',     desc: 'Receive events & write events' },
  { value: 'inbound',  label: 'Inbound',  desc: 'Receive events only' },
  { value: 'outbound', label: 'Outbound', desc: 'Write events only' },
];

// ─────────────────────────────────────────────────────────────────────────────
// Calendar Picker — shown after OAuth completes
// ─────────────────────────────────────────────────────────────────────────────
function CalendarPicker({ accountId, provider, email, entityId, connectToken, onDone }) {
  const meta = PROVIDER_MAP[provider] || null;
  const [calendars, setCalendars]   = useState([]);
  const [loading, setLoading]       = useState(true);
  const [error, setError]           = useState('');
  const [saving, setSaving]         = useState(false);
  const [done, setDone]             = useState(false);

  // Per-calendar selection state: { [providerCalendarId]: { selected, direction, name } }
  const [selections, setSelections] = useState({});

  const authHeaders = connectToken ? { 'X-Connect-Token': connectToken } : {};

  useEffect(() => {
    fetch(`${API_BASE}/v1/accounts/${accountId}/calendars/available`, { headers: authHeaders })
      .then(r => r.json())
      .then(data => {
        const list = Array.isArray(data) ? data : [];
        setCalendars(list);
        // Pre-populate selections — already-tracked calendars are pre-checked
        const initial = {};
        list.forEach(cal => {
          initial[cal.id] = {
            selected:  cal.tracked,
            direction: cal.sync_direction || 'both',
            name:      cal.name,
          };
        });
        setSelections(initial);
        setLoading(false);
      })
      .catch(() => {
        setError('Failed to load calendars. Please try again.');
        setLoading(false);
      });
  }, [accountId]);

  const toggle = (calId) =>
    setSelections(prev => ({ ...prev, [calId]: { ...prev[calId], selected: !prev[calId].selected } }));

  const setDirection = (calId, dir) =>
    setSelections(prev => ({ ...prev, [calId]: { ...prev[calId], direction: dir } }));

  const handleSave = async () => {
    const chosen = Object.entries(selections).filter(([, v]) => v.selected);
    if (chosen.length === 0) {
      setError('Please select at least one calendar.');
      return;
    }
    setSaving(true);
    setError('');
    try {
      for (const [providerCalendarId, { direction, name }] of chosen) {
        const res = await fetch(`${API_BASE}/v1/accounts/${accountId}/calendars`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', ...authHeaders },
          body: JSON.stringify({ provider_calendar_id: providerCalendarId, name, sync_direction: direction }),
        });
        if (!res.ok) {
          const d = await res.json();
          throw new Error(d.error || 'Failed to connect calendar');
        }
      }
      setDone(true);
    } catch (e) {
      setError(e.message);
    }
    setSaving(false);
  };

  if (done) {
    return (
      <div style={{ textAlign: 'center', padding: '32px 0' }}>
        <div style={{
          width: 56, height: 56, borderRadius: '50%', background: 'var(--success-bg)',
          display: 'flex', alignItems: 'center', justifyContent: 'center', margin: '0 auto 16px',
        }}>
          <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="var(--success-fg)" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
            <polyline points="20 6 9 17 4 12"/>
          </svg>
        </div>
        <h2 style={{ fontSize: 18, fontWeight: 600, color: 'var(--fg)', margin: '0 0 8px' }}>Calendars Connected</h2>
        <p style={{ fontSize: 13, color: 'var(--fg-secondary)', margin: 0 }}>
          Your selected calendars are now syncing. You can close this window.
        </p>
      </div>
    );
  }

  return (
    <div>
      {/* Header */}
      <div style={{ textAlign: 'center', marginBottom: 24 }}>
        <div style={{
          width: 48, height: 48, borderRadius: 12,
          background: meta ? meta.colorBg : 'var(--accent-bg)',
          display: 'flex', alignItems: 'center', justifyContent: 'center',
          margin: '0 auto 12px',
          border: `1px solid ${meta ? meta.color + '30' : 'var(--separator)'}`,
        }}>
          {meta ? <ProviderLogo provider={meta.id} size={26} /> : null}
        </div>
        <h2 style={{ fontSize: 16, fontWeight: 600, color: 'var(--fg)', margin: '0 0 4px' }}>Select Calendars to Sync</h2>
        <p style={{ fontSize: 12, color: 'var(--fg-secondary)', margin: 0 }}>
          Signed in as <strong>{email}</strong>. Choose which calendars to connect and how.
        </p>
      </div>

      {/* Direction legend */}
      <div style={{
        background: 'var(--surface-secondary)', borderRadius: 8,
        padding: '10px 14px', marginBottom: 16,
        display: 'flex', gap: 16, flexWrap: 'wrap',
      }}>
        {DIRECTION_OPTIONS.map(o => (
          <div key={o.value} style={{ fontSize: 11, color: 'var(--fg-secondary)' }}>
            <span style={{ fontWeight: 600, color: 'var(--fg)' }}>{o.label}</span>
            {' — '}{o.desc}
          </div>
        ))}
      </div>

      {error && (
        <div style={{
          background: 'rgba(255,59,48,0.08)', border: '1px solid rgba(255,59,48,0.2)',
          borderRadius: 8, padding: '10px 14px', fontSize: 13, color: '#ff3b30', marginBottom: 12,
        }}>{error}</div>
      )}

      {loading ? (
        <div style={{ textAlign: 'center', padding: 32, color: 'var(--fg-secondary)', fontSize: 13 }}>
          Loading calendars…
        </div>
      ) : calendars.length === 0 ? (
        <div style={{ textAlign: 'center', padding: 24, color: 'var(--fg-secondary)', fontSize: 13 }}>
          No calendars found on this account.
        </div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginBottom: 20 }}>
          {calendars.map(cal => {
            const sel = selections[cal.id] || { selected: false, direction: 'both' };
            return (
              <div
                key={cal.id}
                style={{
                  border: `1px solid ${sel.selected ? 'var(--accent)' : 'var(--separator)'}`,
                  borderRadius: 10, padding: '12px 14px',
                  background: sel.selected ? 'var(--accent-bg)' : 'var(--surface)',
                  cursor: 'pointer', transition: 'all 0.15s',
                }}
                onClick={() => toggle(cal.id)}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                  {/* Checkbox */}
                  <div style={{
                    width: 18, height: 18, borderRadius: 5, border: `2px solid ${sel.selected ? 'var(--accent)' : 'var(--fg-tertiary)'}`,
                    background: sel.selected ? 'var(--accent)' : 'transparent',
                    display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0,
                  }}>
                    {sel.selected && (
                      <svg width="10" height="10" viewBox="0 0 12 12" fill="none" stroke="white" strokeWidth="2" strokeLinecap="round">
                        <polyline points="10 3 5 9 2 6"/>
                      </svg>
                    )}
                  </div>

                  {/* Calendar info */}
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                      <span style={{ fontSize: 13, fontWeight: 500, color: 'var(--fg)', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        {cal.name}
                      </span>
                      {cal.primary && (
                        <span style={{ fontSize: 10, background: 'var(--accent)', color: '#fff', borderRadius: 4, padding: '1px 5px', flexShrink: 0 }}>
                          Primary
                        </span>
                      )}
                      {cal.tracked && (
                        <span style={{ fontSize: 10, background: 'var(--success-bg)', color: 'var(--success-fg)', borderRadius: 4, padding: '1px 5px', flexShrink: 0 }}>
                          Connected
                        </span>
                      )}
                    </div>
                    {!cal.can_edit && (
                      <div style={{ fontSize: 11, color: 'var(--fg-tertiary)', marginTop: 2 }}>Read-only</div>
                    )}
                  </div>
                </div>

                {/* Direction selector — only shown when this calendar is selected */}
                {sel.selected && (
                  <div style={{ marginTop: 10, display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                    {DIRECTION_OPTIONS.map(opt => (
                      <button
                        key={opt.value}
                        onClick={() => setDirection(cal.id, opt.value)}
                        style={{
                          flex: 1, padding: '5px 0', fontSize: 11, fontWeight: 500,
                          borderRadius: 6, border: `1px solid ${sel.direction === opt.value ? 'var(--accent)' : 'var(--separator)'}`,
                          background: sel.direction === opt.value ? 'var(--accent)' : 'var(--surface)',
                          color: sel.direction === opt.value ? '#fff' : 'var(--fg-secondary)',
                          cursor: 'pointer',
                        }}
                      >
                        {opt.label}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}

      <button
        className="mac-btn mac-btn-primary"
        style={{ width: '100%', height: 42, fontSize: 14 }}
        onClick={handleSave}
        disabled={saving || loading}
      >
        {saving ? 'Connecting…' : 'Connect Selected Calendars'}
      </button>
    </div>
  );
}

// ─────────────────────────────────────────────────────────────────────────────
// Main ConnectPage
// ─────────────────────────────────────────────────────────────────────────────
export default function ConnectPage() {
  const { tenantId } = useParams();
  const [searchParams] = useSearchParams();

  const provider       = searchParams.get('provider')      || '';
  const entityId       = searchParams.get('entity_id')    || searchParams.get('user_id') || '';
  const redirectUriParam = searchParams.get('redirect_uri') || '';
  const status         = searchParams.get('status')        || '';
  const accountId      = searchParams.get('account_id')    || '';
  const email          = searchParams.get('email')          || '';
  const connectToken   = searchParams.get('connect_token')  || '';

  const meta = PROVIDER_MAP[provider] || null;

  const [activeTab, setActiveTab] = useState(
    provider === 'caldav' ? 'caldav' :
    provider === 'ical'   ? 'ical'   : 'oauth'
  );
  const [caldav, setCalDAV] = useState({ serverUrl: '', username: '', password: '' });
  const [ical, setIcal]     = useState({ feedUrl: '', email: '' });
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError]   = useState('');
  const [success, setSuccess] = useState('');

  // ── OAuth completed → show calendar picker ───────────────────────────────
  if (status === 'success' && accountId) {
    return (
      <div style={{ minHeight: '100vh', display: 'flex', justifyContent: 'center', alignItems: 'center', background: 'var(--bg)' }}>
        <div className="card-surface" style={{ width: '100%', maxWidth: 480, padding: 28 }}>
          <CalendarPicker
            accountId={accountId}
            provider={provider}
            email={email}
            entityId={entityId}
            connectToken={connectToken}
          />
        </div>
      </div>
    );
  }

  // ── No entity_id → invalid link ──────────────────────────────────────────
  if (!entityId) {
    return (
      <div style={{ minHeight: '100vh', display: 'flex', justifyContent: 'center', alignItems: 'center', background: 'var(--bg)' }}>
        <div className="card-surface" style={{ width: '100%', maxWidth: 440, padding: 28, textAlign: 'center' }}>
          <div style={{ color: '#ff3b30', fontSize: 14 }}>
            Invalid or expired connect link. Please ask your administrator for a new link.
          </div>
        </div>
      </div>
    );
  }

  // ── OAuth: redirect to provider ──────────────────────────────────────────
  const handleOAuth = async (prov) => {
    setError('');
    setIsLoading(true);
    try {
      // After OAuth the backend will redirect to this base URL and append
      // status, account_id, entity_id, provider, email as query params.
      const postOAuthDest = redirectUriParam
        ? redirectUriParam
        : `${window.location.origin}/connect/${tenantId}`;

      const res = await fetch(
        `${API_BASE}/v1/oauth/authorize` +
        `?provider=${prov}` +
        `&tenant_id=${encodeURIComponent(tenantId)}` +
        `&entity_id=${encodeURIComponent(entityId)}` +
        `&redirect_uri=${encodeURIComponent(postOAuthDest)}`
      );
      const data = await res.json();
      if (data.url) {
        window.location.href = data.url;
      } else {
        setError(data.error || 'Failed to get authorization URL');
        setIsLoading(false);
      }
    } catch {
      setError('Network error. Please try again.');
      setIsLoading(false);
    }
  };

  // ── CalDAV connect ───────────────────────────────────────────────────────
  const handleCalDAV = async (e) => {
    e.preventDefault();
    if (!caldav.serverUrl || !caldav.username || !caldav.password) {
      setError('All CalDAV fields are required');
      return;
    }
    setError(''); setIsLoading(true);
    try {
      const res = await fetch(`${API_BASE}/v1/caldav/connect`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          tenant_id: tenantId,
          entity_id: entityId,
          server_url: caldav.serverUrl,
          username: caldav.username,
          password: caldav.password,
        }),
      });
      const data = await res.json();
      if (res.ok) {
        setSuccess('CalDAV calendar connected successfully.');
        setCalDAV({ serverUrl: '', username: '', password: '' });
      } else {
        setError(data.error || 'Connection failed');
      }
    } catch {
      setError('Network error. Please try again.');
    }
    setIsLoading(false);
  };

  // ── iCal connect ─────────────────────────────────────────────────────────
  const handleIcal = async (e) => {
    e.preventDefault();
    if (!ical.feedUrl) { setError('Feed URL is required'); return; }
    setError(''); setIsLoading(true);
    try {
      const res = await fetch(`${API_BASE}/v1/ical/connect`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          tenant_id: tenantId,
          entity_id: entityId,
          feed_url: ical.feedUrl,
          email: ical.email || entityId,
        }),
      });
      const data = await res.json();
      if (res.ok) {
        setSuccess('iCal feed connected successfully.');
        setIcal({ feedUrl: '', email: '' });
      } else {
        setError(data.error || 'Connection failed');
      }
    } catch {
      setError('Network error. Please try again.');
    }
    setIsLoading(false);
  };

  const pageTitle    = meta ? `Connect ${meta.name}` : 'Connect Your Calendar';
  const pageSub      = meta
    ? `Authorize access so the application can sync your ${meta.name}.`
    : 'Allow the application to sync your availability and schedule meetings on your behalf.';
  const singleProvider = !!provider;
  const tabs = [
    { id: 'oauth',  label: 'Google / Outlook' },
    { id: 'caldav', label: 'CalDAV' },
    { id: 'ical',   label: 'iCal Feed' },
  ];

  return (
    <div style={{ minHeight: '100vh', display: 'flex', justifyContent: 'center', alignItems: 'center', background: 'var(--bg)' }}>
      <div className="card-surface" style={{ width: '100%', maxWidth: 440, padding: 28 }}>

        {/* Header */}
        <div style={{ textAlign: 'center', marginBottom: 28 }}>
          <div style={{
            width: 56, height: 56, borderRadius: 14,
            background: meta ? meta.colorBg : 'var(--accent-bg)',
            display: 'flex', alignItems: 'center', justifyContent: 'center',
            margin: '0 auto 14px',
            border: `1px solid ${meta ? meta.color + '30' : 'var(--separator)'}`,
          }}>
            {meta
              ? <ProviderLogo provider={meta.id} size={30} />
              : <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="var(--accent)" strokeWidth="1.5" strokeLinecap="round"><rect x="2" y="3" width="20" height="18" rx="2"/><line x1="2" y1="7" x2="22" y2="7"/><line x1="7" y1="2" x2="7" y2="5"/><line x1="17" y1="2" x2="17" y2="5"/></svg>
            }
          </div>
          <h2 style={{ fontSize: 18, fontWeight: 600, color: 'var(--fg)', margin: 0 }}>{pageTitle}</h2>
          <p style={{ fontSize: 13, color: 'var(--fg-secondary)', marginTop: 6 }}>{pageSub}</p>
        </div>

        {/* Tab switcher */}
        {!singleProvider && (
          <div style={{ display: 'flex', gap: 4, marginBottom: 20, background: 'var(--surface-secondary)', borderRadius: 8, padding: 3 }}>
            {tabs.map(t => (
              <button
                key={t.id}
                onClick={() => { setActiveTab(t.id); setError(''); setSuccess(''); }}
                style={{
                  flex: 1, padding: '6px 0', borderRadius: 6, border: 'none', cursor: 'pointer', fontSize: 12, fontWeight: 500,
                  background: activeTab === t.id ? 'var(--surface)'       : 'transparent',
                  color:      activeTab === t.id ? 'var(--fg)'            : 'var(--fg-secondary)',
                  boxShadow:  activeTab === t.id ? '0 1px 3px rgba(0,0,0,0.1)' : 'none',
                }}
              >
                {t.label}
              </button>
            ))}
          </div>
        )}

        {error   && <div style={{ background: 'rgba(255,59,48,0.08)', border: '1px solid rgba(255,59,48,0.2)', borderRadius: 8, padding: '10px 14px', fontSize: 13, color: '#ff3b30', marginBottom: 16 }}>{error}</div>}
        {success && <div style={{ background: 'rgba(52,199,89,0.08)', border: '1px solid rgba(52,199,89,0.2)', borderRadius: 8, padding: '10px 14px', fontSize: 13, color: '#34c759', marginBottom: 16 }}>{success}</div>}

        {/* OAuth panel */}
        {(activeTab === 'oauth' || singleProvider) && !['caldav', 'ical'].includes(provider) && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            {(!singleProvider || provider === 'google') && (
              <button
                className="mac-btn"
                style={{ width: '100%', height: 44, fontSize: 14, fontWeight: 500, gap: 10, border: '1px solid var(--border)' }}
                onClick={() => handleOAuth('google')}
                disabled={isLoading}
              >
                <GoogleLogo size={20} />
                {isLoading ? 'Connecting…' : 'Continue with Google'}
              </button>
            )}
            {(!singleProvider || provider === 'outlook') && (
              <button
                className="mac-btn"
                style={{ width: '100%', height: 44, fontSize: 14, fontWeight: 500, gap: 10, border: '1px solid var(--border)' }}
                onClick={() => handleOAuth('outlook')}
                disabled={isLoading}
              >
                <OutlookLogo size={20} />
                {isLoading ? 'Connecting…' : 'Continue with Microsoft'}
              </button>
            )}
          </div>
        )}

        {/* CalDAV panel */}
        {(activeTab === 'caldav' || provider === 'caldav') && (
          <form onSubmit={handleCalDAV} style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div>
              <label className="form-label" style={{ display: 'block', marginBottom: 5 }}>CalDAV Server URL</label>
              <input type="url" className="mac-input" placeholder="https://caldav.example.com/dav/"
                value={caldav.serverUrl} onChange={e => setCalDAV(p => ({ ...p, serverUrl: e.target.value }))} style={{ boxSizing: 'border-box' }} />
            </div>
            <div>
              <label className="form-label" style={{ display: 'block', marginBottom: 5 }}>Username</label>
              <input type="text" className="mac-input" placeholder="your@email.com"
                value={caldav.username} onChange={e => setCalDAV(p => ({ ...p, username: e.target.value }))} style={{ boxSizing: 'border-box' }} />
            </div>
            <div>
              <label className="form-label" style={{ display: 'block', marginBottom: 5 }}>App Password</label>
              <input type="password" className="mac-input" placeholder="App-specific password"
                value={caldav.password} onChange={e => setCalDAV(p => ({ ...p, password: e.target.value }))} style={{ boxSizing: 'border-box' }} />
            </div>
            <button type="submit" className="mac-btn mac-btn-primary"
              style={{ width: '100%', height: 44, fontSize: 14 }} disabled={isLoading}>
              {isLoading ? 'Connecting…' : 'Connect CalDAV Calendar'}
            </button>
          </form>
        )}

        {/* iCal panel */}
        {(activeTab === 'ical' || provider === 'ical') && (
          <form onSubmit={handleIcal} style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div>
              <label className="form-label" style={{ display: 'block', marginBottom: 5 }}>iCal Feed URL</label>
              <input type="url" className="mac-input" placeholder="https://calendar.example.com/feed.ics"
                value={ical.feedUrl} onChange={e => setIcal(p => ({ ...p, feedUrl: e.target.value }))} style={{ boxSizing: 'border-box' }} />
            </div>
            <div>
              <label className="form-label" style={{ display: 'block', marginBottom: 5 }}>Email (optional)</label>
              <input type="email" className="mac-input" placeholder="your@email.com"
                value={ical.email} onChange={e => setIcal(p => ({ ...p, email: e.target.value }))} style={{ boxSizing: 'border-box' }} />
            </div>
            <button type="submit" className="mac-btn mac-btn-primary"
              style={{ width: '100%', height: 44, fontSize: 14 }} disabled={isLoading}>
              {isLoading ? 'Connecting…' : 'Connect iCal Feed'}
            </button>
          </form>
        )}

        <div style={{ marginTop: 24, textAlign: 'center', fontSize: 11, color: 'var(--fg-tertiary)' }}>
          Secured by SynCal Platform
        </div>
      </div>
    </div>
  );
}

function GoogleLogo({ size = 20 }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92c-.26 1.37-1.04 2.53-2.21 3.31v2.77h3.57c2.08-1.92 3.28-4.74 3.28-8.09z" fill="#4285F4"/>
      <path d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.57-2.77c-.98.66-2.23 1.06-3.71 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84C3.99 20.53 7.7 23 12 23z" fill="#34A853"/>
      <path d="M5.84 14.09c-.22-.66-.35-1.36-.35-2.09s.13-1.43.35-2.09V7.07H2.18C1.43 8.55 1 10.22 1 12s.43 3.45 1.18 4.93l3.66-2.84z" fill="#FBBC05"/>
      <path d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15C17.45 2.09 14.97 1 12 1 7.7 1 3.99 3.47 2.18 7.07l3.66 2.84c.87-2.6 3.3-4.53 6.16-4.53z" fill="#EA4335"/>
    </svg>
  );
}

function OutlookLogo({ size = 20 }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <rect width="24" height="24" rx="4" fill="#0078D4"/>
      <path d="M6.5 10C6.5 8.9 7.4 8 8.5 8C9.6 8 10.5 8.9 10.5 10V14C10.5 15.1 9.6 16 8.5 16C7.4 16 6.5 15.1 6.5 14V10Z" fill="white"/>
      <rect x="11.5" y="9" width="7" height="6" rx="1" fill="white" fillOpacity="0.9"/>
      <path d="M11.5 10.5L15 12.5L18.5 10.5" stroke="#0078D4" strokeWidth="1" strokeLinecap="round"/>
    </svg>
  );
}
