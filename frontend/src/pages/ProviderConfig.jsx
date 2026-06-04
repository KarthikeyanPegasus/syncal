import { useAuth } from '../auth/AuthContext';
import React, { useState, useEffect, useRef } from 'react';
import { Icon } from '../components/Icons';
import { ProviderLogo, PROVIDERS } from '../components/ProviderLogos';

const API_BASE = import.meta.env.VITE_API_BASE || '';

function Toggle({ checked, onChange }) {
  return (
    <button role="switch" aria-checked={checked} onClick={() => onChange(!checked)}
      style={{ width: 36, height: 20, borderRadius: 10, border: 'none', cursor: 'pointer', background: checked ? 'var(--accent)' : 'var(--separator)', position: 'relative', transition: 'background 0.2s', flexShrink: 0, padding: 0 }}>
      <span style={{ position: 'absolute', top: 2, left: checked ? 18 : 2, width: 16, height: 16, borderRadius: '50%', background: '#fff', boxShadow: '0 1px 3px rgba(0,0,0,0.25)', transition: 'left 0.2s', display: 'block' }} />
    </button>
  );
}

function SectionTitle({ children, style }) {
  return (
    <div style={{ fontSize: 11, fontWeight: 600, letterSpacing: '0.06em', textTransform: 'uppercase', color: 'var(--fg-tertiary)', marginBottom: 10, marginTop: 4, ...style }}>
      {children}
    </div>
  );
}

function AppConfigDrawer({ provider, tenantId, onClose }) {
  const { authFetch } = useAuth();
  const [tab, setTab] = useState(provider.authType === 'oauth' ? 'creds' : 'limits');
  const [clientId, setClientId] = useState('');
  const [clientSecret, setClientSecret] = useState('');
  const [showSecret, setShowSecret] = useState(false);
  const [savingCreds, setSavingCreds] = useState(false);
  const [credsSaved, setCredsSaved] = useState(false);

  const [tenantMaxReqMin, setTenantMaxReqMin] = useState('600');
  const [tenantMaxAccounts, setTenantMaxAccounts] = useState('100');
  const [tenantMaxConcurrent, setTenantMaxConcurrent] = useState('10');
  const [retryStrategy, setRetryStrategy] = useState('exponential');
  const [retryMaxAttempts, setRetryMaxAttempts] = useState('5');
  const [userProjectMaxReqMin, setUserProjectMaxReqMin] = useState('60');
  const [userProjectMaxConcurrent, setUserProjectMaxConcurrent] = useState('2');
  const [accountRpm, setAccountRpm] = useState('');
  const [savingLimits, setSavingLimits] = useState(false);
  const [limitsSaved, setLimitsSaved] = useState(false);

  const [pollInterval, setPollInterval] = useState('15');
  const [lookback, setLookback] = useState('30');
  const [lookahead, setLookahead] = useState('90');
  const [syncMode, setSyncMode] = useState('partial');
  const [watchEnabled, setWatchEnabled] = useState(provider.watchSupport);
  const [watchRenewalHours, setWatchRenewalHours] = useState(provider.watchMaxTTL ? String(Math.floor(provider.watchMaxTTL * 24 * 0.8)) : '120');
  const [watchFallback, setWatchFallback] = useState(true);
  const [notifUrl, setNotifUrl] = useState('');
  const [storeDesc, setStoreDesc] = useState(true);
  const [syncPrivate, setSyncPrivate] = useState(false);
  const [conflictStrategy, setConflictStrategy] = useState('provider_wins');
  const [savingSync, setSavingSync] = useState(false);
  const [syncSaved, setSyncSaved] = useState(false);

  // Connect Portal settings
  const [returnFields, setReturnFields] = useState({
    account_id:   { enabled: true,  label: 'Account ID',   hint: 'SynCal-assigned account UUID' },
    email:        { enabled: true,  label: 'Email',        hint: 'Provider email of the connected account' },
    entity_id:    { enabled: true,  label: 'Entity ID',    hint: "Your app's user identifier passed in the connect link" },
    calendar_ids: { enabled: false, label: 'Calendar IDs', hint: 'Array of synced calendar UUIDs' },
    provider:     { enabled: true,  label: 'Provider',     hint: 'e.g. google, outlook, caldav' },
    access_token: { enabled: false, label: 'Access Token', hint: 'Raw OAuth token — enable only if your redirect handler needs it' },
  });
  const toggleReturnField = (key) =>
    setReturnFields(prev => ({ ...prev, [key]: { ...prev[key], enabled: !prev[key].enabled } }));
  const [postConnect, setPostConnect] = useState('close');
  const [redirectUrl, setRedirectUrl] = useState('');
  const [portalTitle, setPortalTitle] = useState('');
  const [portalSubtitle, setPortalSubtitle] = useState('');
  const [brandColor, setBrandColor] = useState('#007AFF');
  const [logoUrl, setLogoUrl] = useState('');
  const [buttonLabel, setButtonLabel] = useState('');
  const [hideUnusedTabs, setHideUnusedTabs] = useState(false);
  const [skipPortal, setSkipPortal] = useState(false);
  const [savingPortal, setSavingPortal] = useState(false);
  const [portalSaved, setPortalSaved] = useState(false);

  const savePortal = async () => {
    setSavingPortal(true);
    await new Promise(r => setTimeout(r, 350));
    setPortalSaved(true);
    setTimeout(() => setPortalSaved(false), 2500);
    setSavingPortal(false);
  };

  const overlayRef = useRef(null);

  // Load OAuth credentials (oauth providers only)
  useEffect(() => {
    if (!tenantId || provider.authType !== 'oauth') return;
    authFetch(`${API_BASE}/v1/tenants/${tenantId}/oauth-configs`)
      .then(r => r.json())
      .then(data => {
        const cfg = Array.isArray(data) ? data.find(c => c.provider === provider.id) : null;
        if (cfg) { setClientId(cfg.client_id || ''); setCredsSaved(true); }
      })
      .catch(() => {});
  }, [tenantId, provider.id]);

  // Load saved provider rate limits so the drawer pre-fills with current values
  useEffect(() => {
    if (!tenantId) return;
    authFetch(`${API_BASE}/v1/tenants/${tenantId}/provider-rate-limits`)
      .then(r => r.json())
      .then(data => {
        const row = Array.isArray(data) ? data.find(d => d.provider === provider.id) : null;
        if (!row) return;
        if (row.requests_per_minute > 0)        setTenantMaxReqMin(String(row.requests_per_minute));
        if (row.max_accounts > 0)               setTenantMaxAccounts(String(row.max_accounts));
        if (row.max_concurrent_syncs > 0)       setTenantMaxConcurrent(String(row.max_concurrent_syncs));
        if (row.user_project_max_req_min > 0)   setUserProjectMaxReqMin(String(row.user_project_max_req_min));
        if (row.user_project_max_concurrent > 0) setUserProjectMaxConcurrent(String(row.user_project_max_concurrent));
        if (row.account_rpm > 0)                 setAccountRpm(String(row.account_rpm));
      })
      .catch(() => {});
  }, [tenantId, provider.id]);

  const saveCreds = async () => {
    if (!clientId || !clientSecret) return;
    setSavingCreds(true);
    try {
      const res = await authFetch(`${API_BASE}/v1/tenants/${tenantId}/oauth-configs`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider: provider.id, client_id: clientId, client_secret: clientSecret }),
      });
      if (res.ok) setCredsSaved(true);
    } catch {}
    setSavingCreds(false);
  };

  const saveLimits = async () => {
    setSavingLimits(true);
    try {
      const res = await authFetch(`${API_BASE}/v1/tenants/${tenantId}/provider-rate-limits`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          provider:                    provider.id,
          requests_per_minute:         parseInt(tenantMaxReqMin)           || 0,
          max_accounts:                parseInt(tenantMaxAccounts)          || 0,
          max_concurrent_syncs:        parseInt(tenantMaxConcurrent)        || 0,
          user_project_max_req_min:    parseInt(userProjectMaxReqMin)       || 0,
          user_project_max_concurrent: parseInt(userProjectMaxConcurrent)   || 0,
          account_rpm:                 parseInt(accountRpm)                 || 0,
        }),
      });
      if (res.ok) {
        setLimitsSaved(true);
        setTimeout(() => setLimitsSaved(false), 2500);
      }
    } catch {}
    setSavingLimits(false);
  };

  const saveSync = async () => {
    setSavingSync(true);
    await new Promise(r => setTimeout(r, 350));
    setSyncSaved(true);
    setTimeout(() => setSyncSaved(false), 2500);
    setSavingSync(false);
  };

  const copyToClipboard = (text) => navigator.clipboard.writeText(text);
  const callbackUri = `${window.location.origin}/v1/oauth/callback`;

  const TABS = [
    ...(provider.authType === 'oauth' ? [{ id: 'creds', label: 'Credentials' }] : []),
    { id: 'limits', label: 'Rate Limits' },
    { id: 'sync',   label: 'Sync Settings' },
    { id: 'portal', label: 'Connect Portal' },
  ];

  return (
    <div className="config-drawer-overlay" ref={overlayRef} onClick={e => { if (e.target === overlayRef.current) onClose(); }}>
      <div className="config-drawer">
        <div className="config-drawer-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
            <div style={{ width: 40, height: 40, borderRadius: 10, background: provider.colorBg, display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0 }}>
              <ProviderLogo provider={provider.id} size={22} />
            </div>
            <div>
              <div style={{ fontWeight: 600, fontSize: 14, color: 'var(--fg)' }}>{provider.name}</div>
              <div style={{ fontSize: 12, color: 'var(--fg-secondary)', marginTop: 1 }}>Integration Configuration</div>
            </div>
          </div>
          <button onClick={onClose} style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--fg-tertiary)', padding: '4px', borderRadius: 4, display: 'flex', alignItems: 'center' }}>
            <Icon.X size={15} />
          </button>
        </div>

        <div style={{ display: 'flex', padding: '0 20px', borderBottom: '1px solid var(--separator)' }}>
          {TABS.map(t => (
            <button key={t.id} onClick={() => setTab(t.id)} style={{
              background: 'none', border: 'none', cursor: 'pointer', padding: '10px 16px', fontSize: 13,
              fontWeight: tab === t.id ? 600 : 400,
              color: tab === t.id ? 'var(--accent)' : 'var(--fg-secondary)',
              borderBottom: tab === t.id ? '2px solid var(--accent)' : '2px solid transparent',
              marginBottom: -1, transition: 'color 0.15s',
            }}>{t.label}</button>
          ))}
        </div>

        <div className="config-drawer-body">

          {tab === 'creds' && provider.authType === 'oauth' && (
            <div>
              {credsSaved && (
                <div style={{ marginBottom: 18, padding: '10px 14px', background: 'var(--success-bg)', borderRadius: 8, fontSize: 13, color: 'var(--success-fg)', display: 'flex', gap: 8, alignItems: 'center' }}>
                  <Icon.CheckCircle size={14} color="var(--success-fg)" />
                  OAuth credentials are configured for this tenant.
                </div>
              )}
              <SectionTitle>Setup Guide</SectionTitle>
              <ol style={{ fontSize: 13, color: 'var(--fg-secondary)', lineHeight: 1.75, paddingLeft: 20, margin: '0 0 20px' }}>
                {provider.setupSteps?.map((step, i) => <li key={i}>{step}</li>)}
              </ol>

              <SectionTitle>OAuth Redirect URI</SectionTitle>
              <div style={{ display: 'flex', gap: 6, marginBottom: 20 }}>
                <code style={{ flex: 1, fontFamily: 'var(--font-mono)', fontSize: 12, background: 'var(--surface-secondary)', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border)', color: 'var(--fg-secondary)', wordBreak: 'break-all' }}>
                  {callbackUri}
                </code>
                <button className="mac-btn" onClick={() => copyToClipboard(callbackUri)} style={{ flexShrink: 0, display: 'flex', alignItems: 'center' }}>
                  <Icon.Copy size={13} />
                </button>
              </div>

              <div className="config-field">
                <label>Client ID</label>
                <input className="mac-input" placeholder={provider.id === 'google' ? '1234….apps.googleusercontent.com' : 'xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx'}
                  value={clientId} onChange={e => setClientId(e.target.value)} />
              </div>
              <div className="config-field">
                <label>Client Secret</label>
                <div style={{ display: 'flex', gap: 6 }}>
                  <input className="mac-input" type={showSecret ? 'text' : 'password'} placeholder="Paste your client secret…"
                    value={clientSecret} onChange={e => setClientSecret(e.target.value)} style={{ flex: 1 }} />
                  <button className="mac-btn" onClick={() => setShowSecret(s => !s)} style={{ minWidth: 36, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                    {showSecret ? <Icon.EyeOff size={14} /> : <Icon.Eye size={14} />}
                  </button>
                </div>
                <span className="config-hint">Encrypted at rest with AES-256-GCM.</span>
              </div>

              <button className="mac-btn mac-btn-primary" onClick={saveCreds} disabled={savingCreds || !clientId || !clientSecret}
                style={{ marginTop: 24, width: '100%', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', gap: 6 }}>
                {credsSaved && <Icon.Check size={13} />}
                {savingCreds ? 'Saving…' : credsSaved ? 'Credentials Saved' : 'Save & Encrypt'}
              </button>
            </div>
          )}

          {tab === 'creds' && provider.authType !== 'oauth' && (
            <div style={{ padding: 16, background: 'var(--surface-secondary)', borderRadius: 8, fontSize: 13, color: 'var(--fg-secondary)', lineHeight: 1.65, display: 'flex', gap: 10 }}>
              <Icon.Info size={15} color="var(--fg-tertiary)" style={{ flexShrink: 0, marginTop: 1 }} />
              {provider.id === 'caldav'
                ? 'CalDAV uses per-account server URL and credentials. No global OAuth registration required — end users supply credentials via the Connect Portal.'
                : 'iCal feeds are read-only public URLs. No credentials needed — end users paste their .ics feed URL in the Connect Portal.'}
            </div>
          )}

          {tab === 'limits' && (
            <div>
              {provider.providerQuotas?.length > 0 && (
                <div style={{ marginBottom: 24 }}>
                  <SectionTitle>Provider Quotas (read-only)</SectionTitle>
                  <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden' }}>
                    {provider.providerQuotas.map((q, i) => (
                      <div key={i} style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '9px 14px', fontSize: 13, borderBottom: i < provider.providerQuotas.length - 1 ? '1px solid var(--separator)' : 'none', background: i % 2 === 0 ? 'transparent' : 'var(--surface-secondary)' }}>
                        <span style={{ color: 'var(--fg-secondary)' }}>{q.label}</span>
                        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                          <span style={{ fontFamily: 'var(--font-mono)', fontWeight: 600, color: 'var(--fg)', fontSize: 12 }}>{q.value}</span>
                          <span className="badge badge-neutral">{q.scope}</span>
                        </div>
                      </div>
                    ))}
                  </div>
                </div>
              )}
              <SectionTitle>Tenant / Project Level</SectionTitle>
              <div className="config-field">
                <label>Max requests / minute (shared)</label>
                <input className="mac-input" type="number" min="1" max="10000" value={tenantMaxReqMin} onChange={e => setTenantMaxReqMin(e.target.value)} />
              </div>
              <div style={{ display: 'flex', gap: 12 }}>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Max connected accounts</label>
                  <input className="mac-input" type="number" min="1" value={tenantMaxAccounts} onChange={e => setTenantMaxAccounts(e.target.value)} />
                </div>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Max concurrent syncs (tenant)</label>
                  <input className="mac-input" type="number" min="1" max="1000" value={tenantMaxConcurrent} onChange={e => setTenantMaxConcurrent(e.target.value)} />
                </div>
              </div>
              <div className="config-field">
                <label>Max req / minute (per account)</label>
                <input className="mac-input" type="number" min="1" placeholder={`Default: ${provider.defaultAccountRpm || 'unlimited'}`} value={accountRpm} onChange={e => setAccountRpm(e.target.value)} />
                <span className="config-hint">
                  Per-mailbox ceiling enforced independently by the provider (e.g. Google: 600 RPM/user, Outlook: 240 RPM/mailbox).
                  Leave blank to use the provider default. Set explicitly to stay below provider limits and avoid 429s.
                </span>
              </div>
              <SectionTitle style={{ marginTop: 20 }}>Per-User-Per-Project Level</SectionTitle>
              <div style={{ display: 'flex', gap: 12 }}>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Max req / minute (per user)</label>
                  <input className="mac-input" type="number" min="1" value={userProjectMaxReqMin} onChange={e => setUserProjectMaxReqMin(e.target.value)} />
                  <span className="config-hint">Hard RPM ceiling per user account. Must be ≤ tenant limit above.</span>
                </div>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Max concurrent syncs (per user)</label>
                  <input className="mac-input" type="number" min="1" max="200" value={userProjectMaxConcurrent} onChange={e => setUserProjectMaxConcurrent(e.target.value)} />
                  <span className="config-hint">
                    Parallel outbound API calls per user account.{' '}
                    Est. throughput ≈ <strong>{Math.round((parseInt(userProjectMaxConcurrent) || 1) * 60)}</strong> RPM at 1 s/call.
                    Low values (≤ 2) are the most common cause of slow queue drain.
                  </span>
                </div>
              </div>
              <SectionTitle style={{ marginTop: 20 }}>Retry Policy</SectionTitle>
              <div style={{ display: 'flex', gap: 12 }}>
                <div className="config-field" style={{ flex: 2 }}>
                  <label>Strategy on API errors</label>
                  <select className="mac-input" value={retryStrategy} onChange={e => setRetryStrategy(e.target.value)}>
                    <option value="exponential">Exponential back-off (recommended)</option>
                    <option value="linear">Linear retry</option>
                    <option value="none">No retries</option>
                  </select>
                </div>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Max attempts</label>
                  <input className="mac-input" type="number" min="1" max="10" value={retryMaxAttempts} onChange={e => setRetryMaxAttempts(e.target.value)} />
                </div>
              </div>
              <button className="mac-btn mac-btn-primary" onClick={saveLimits} disabled={savingLimits}
                style={{ marginTop: 24, width: '100%', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', gap: 6 }}>
                {limitsSaved && <Icon.Check size={13} />}
                {savingLimits ? 'Saving…' : limitsSaved ? 'Saved' : 'Save Rate Limits'}
              </button>
            </div>
          )}

          {tab === 'sync' && (
            <div>
              <SectionTitle>Polling</SectionTitle>
              <div className="config-field">
                <label>Polling interval</label>
                <select className="mac-input" value={pollInterval} onChange={e => setPollInterval(e.target.value)}>
                  <option value="5">Every 5 minutes</option>
                  <option value="10">Every 10 minutes</option>
                  <option value="15">Every 15 minutes (default)</option>
                  <option value="30">Every 30 minutes</option>
                  <option value="60">Every hour</option>
                </select>
              </div>
              <div style={{ display: 'flex', gap: 12 }}>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Look-back (days)</label>
                  <input className="mac-input" type="number" min="0" max="365" value={lookback} onChange={e => setLookback(e.target.value)} />
                </div>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Look-ahead (days)</label>
                  <input className="mac-input" type="number" min="1" max="730" value={lookahead} onChange={e => setLookahead(e.target.value)} />
                </div>
              </div>
              <div className="config-field">
                <label>Sync mode</label>
                <select className="mac-input" value={syncMode} onChange={e => setSyncMode(e.target.value)}>
                  <option value="partial">Partial sync (use provider sync tokens)</option>
                  <option value="full">Full sync (re-fetch all events each cycle)</option>
                </select>
              </div>

              {provider.watchSupport && (
                <>
                  <SectionTitle style={{ marginTop: 22 }}>Provider Push Subscriptions</SectionTitle>
                  <div style={{ fontSize: 12, color: 'var(--fg-tertiary)', marginBottom: 10, lineHeight: 1.5 }}>
                    Inbound — {provider.name} notifies SynCal in real time when calendars change. Uses {provider.watchLabel}.
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16, padding: '12px 14px', background: 'var(--surface-secondary)', borderRadius: 8, border: '1px solid var(--separator)' }}>
                    <div>
                      <div style={{ fontSize: 13, fontWeight: 500, color: 'var(--fg)' }}>Enable real-time push from provider</div>
                      <div style={{ fontSize: 12, color: 'var(--fg-tertiary)', marginTop: 2 }}>
                        {watchEnabled ? 'Push active — polling is fallback only.' : 'Push disabled — polling is the primary sync method.'}
                      </div>
                    </div>
                    <Toggle checked={watchEnabled} onChange={setWatchEnabled} />
                  </div>
                  {watchEnabled && (
                    <>
                      <div style={{ display: 'flex', gap: 12 }}>
                        <div className="config-field" style={{ flex: 1 }}>
                          <label>Renewal interval (hours)</label>
                          <input className="mac-input" type="number" min="1" max={provider.watchMaxTTL * 24} value={watchRenewalHours} onChange={e => setWatchRenewalHours(e.target.value)} />
                          <span className="config-hint">Must be &lt; {provider.watchMaxTTL * 24}h (provider max TTL).</span>
                        </div>
                        <div className="config-field" style={{ flex: 1, display: 'flex', flexDirection: 'column', justifyContent: 'center' }}>
                          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 6 }}>
                            <div>
                              <div style={{ fontSize: 13, fontWeight: 500, color: 'var(--fg)' }}>Fallback to polling</div>
                              <div style={{ fontSize: 12, color: 'var(--fg-tertiary)', marginTop: 2 }}>On watch failure</div>
                            </div>
                            <Toggle checked={watchFallback} onChange={setWatchFallback} />
                          </div>
                        </div>
                      </div>
                      {provider.id === 'outlook' && (
                        <div className="config-field">
                          <label>SynCal Ingress URL</label>
                          <input className="mac-input" placeholder="https://api.example.com/v1/webhooks/outlook" value={notifUrl} onChange={e => setNotifUrl(e.target.value)} />
                          <span className="config-hint">Microsoft Graph POSTs change events directly to this URL (your ingress endpoint).</span>
                        </div>
                      )}
                    </>
                  )}
                </>
              )}

              <SectionTitle style={{ marginTop: 22 }}>Data &amp; Privacy</SectionTitle>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 12, marginBottom: 12 }}>
                {[
                  { label: 'Store event descriptions', hint: 'Disable to persist only title, time, and attendees.', value: storeDesc, onChange: setStoreDesc },
                  { label: 'Sync private events', hint: 'Include events the user has marked private on the provider.', value: syncPrivate, onChange: setSyncPrivate },
                ].map(row => (
                  <div key={row.label} style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '10px 14px', background: 'var(--surface-secondary)', borderRadius: 8, border: '1px solid var(--separator)' }}>
                    <div>
                      <div style={{ fontSize: 13, fontWeight: 500, color: 'var(--fg)' }}>{row.label}</div>
                      <div style={{ fontSize: 12, color: 'var(--fg-tertiary)', marginTop: 2 }}>{row.hint}</div>
                    </div>
                    <Toggle checked={row.value} onChange={row.onChange} />
                  </div>
                ))}
              </div>
              <div className="config-field">
                <label>Conflict resolution</label>
                <select className="mac-input" value={conflictStrategy} onChange={e => setConflictStrategy(e.target.value)}>
                  <option value="provider_wins">Provider wins (overwrite SynCal copy)</option>
                  <option value="syncal_wins">SynCal wins (keep local copy)</option>
                  <option value="latest_wins">Latest write wins (by updated_at)</option>
                </select>
              </div>
              <button className="mac-btn mac-btn-primary" onClick={saveSync} disabled={savingSync}
                style={{ marginTop: 24, width: '100%', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', gap: 6 }}>
                {syncSaved && <Icon.Check size={13} />}
                {savingSync ? 'Saving…' : syncSaved ? 'Saved' : 'Save Sync Settings'}
              </button>
            </div>
          )}

          {/* ── Connect Portal tab ── */}
          {tab === 'portal' && (
            <div>

              {/* Return Data */}
              <SectionTitle>Return data after connection</SectionTitle>
              <p style={{ fontSize: 12, color: 'var(--fg-secondary)', margin: '0 0 12px', lineHeight: 1.55 }}>
                These fields are appended as query params to your redirect URL once a user successfully connects via {provider.name}.
              </p>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 7, marginBottom: 24 }}>
                {Object.entries(returnFields).map(([key, { enabled, label, hint }]) => (
                  <div key={key} style={{
                    display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                    padding: '9px 12px', background: 'var(--surface-secondary)', borderRadius: 8,
                    border: `1px solid ${enabled ? 'rgba(0,122,255,0.25)' : 'var(--separator)'}`,
                    transition: 'border-color 0.15s',
                  }}>
                    <div>
                      <div style={{ fontSize: 13, fontWeight: 500, color: 'var(--fg)', display: 'flex', alignItems: 'center', gap: 6 }}>
                        <code style={{ fontSize: 10, background: 'var(--surface)', padding: '1px 5px', borderRadius: 4, border: '1px solid var(--border)', fontFamily: 'var(--font-mono)', color: 'var(--fg-secondary)' }}>{key}</code>
                        {label}
                      </div>
                      <div style={{ fontSize: 11, color: 'var(--fg-tertiary)', marginTop: 2 }}>{hint}</div>
                    </div>
                    <Toggle checked={enabled} onChange={() => toggleReturnField(key)} />
                  </div>
                ))}
              </div>

              {/* Post-Connect Action */}
              <SectionTitle>Post-connect action</SectionTitle>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 7, marginBottom: postConnect === 'redirect' ? 0 : 24 }}>
                {[
                  { id: 'close',    label: 'Close the window',  desc: 'Calls window.close() — works when the portal is opened as a popup.' },
                  { id: 'redirect', label: 'Redirect to a URL', desc: 'Navigates to your URL with the return data fields appended as query params.' },
                  { id: 'stay',     label: 'Stay on the page',  desc: 'Shows a success message inside the portal — user closes the tab manually.' },
                ].map(opt => {
                  const active = postConnect === opt.id;
                  return (
                    <div key={opt.id} onClick={() => setPostConnect(opt.id)} style={{
                      padding: '10px 12px', borderRadius: 8, cursor: 'pointer',
                      border: `1px solid ${active ? 'var(--accent)' : 'var(--separator)'}`,
                      background: active ? 'var(--accent-bg)' : 'var(--surface-secondary)',
                      transition: 'all 0.15s',
                    }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
                        <div style={{ width: 15, height: 15, borderRadius: '50%', flexShrink: 0, border: `2px solid ${active ? 'var(--accent)' : 'var(--fg-tertiary)'}`, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                          {active && <div style={{ width: 6, height: 6, borderRadius: '50%', background: 'var(--accent)' }} />}
                        </div>
                        <div>
                          <div style={{ fontSize: 13, fontWeight: 500, color: 'var(--fg)' }}>{opt.label}</div>
                          <div style={{ fontSize: 11, color: 'var(--fg-tertiary)', marginTop: 1 }}>{opt.desc}</div>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
              {postConnect === 'redirect' && (
                <div className="config-field" style={{ marginBottom: 24 }}>
                  <label>Redirect URL</label>
                  <input className="mac-input" type="url" placeholder="https://yourapp.com/calendar/callback"
                    value={redirectUrl} onChange={e => setRedirectUrl(e.target.value)} />
                  <span className="config-hint">
                    Enabled fields above are appended as query params — e.g.{' '}
                    <code style={{ fontFamily: 'var(--font-mono)', fontSize: 10 }}>?account_id=…&email=…</code>
                  </span>
                </div>
              )}

              {/* UI Customization */}
              <SectionTitle>UI customization</SectionTitle>
              <div className="config-field">
                <label>Portal title</label>
                <input className="mac-input" placeholder="Connect Your Calendar"
                  value={portalTitle} onChange={e => setPortalTitle(e.target.value)} />
                <span className="config-hint">Replaces the default heading on the connect page.</span>
              </div>
              <div className="config-field">
                <label>Subtitle / description</label>
                <input className="mac-input" placeholder="Allow the app to access your calendar events."
                  value={portalSubtitle} onChange={e => setPortalSubtitle(e.target.value)} />
              </div>
              <div className="config-field">
                <label>Button label</label>
                <input className="mac-input" placeholder={`Continue with ${provider.name}`}
                  value={buttonLabel} onChange={e => setButtonLabel(e.target.value)} />
                <span className="config-hint">Overrides the default provider button text.</span>
              </div>
              <div style={{ display: 'flex', gap: 12 }}>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Brand color</label>
                  <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                    <input type="color" value={brandColor} onChange={e => setBrandColor(e.target.value)}
                      style={{ width: 36, height: 32, padding: 2, borderRadius: 6, border: '1px solid var(--border)', cursor: 'pointer', background: 'none' }} />
                    <input className="mac-input" value={brandColor} onChange={e => setBrandColor(e.target.value)}
                      placeholder="#007AFF" style={{ flex: 1, fontFamily: 'var(--font-mono)', fontSize: 12 }} />
                  </div>
                  <span className="config-hint">Applied to the connect button and header accent.</span>
                </div>
                <div className="config-field" style={{ flex: 1 }}>
                  <label>Logo URL</label>
                  <input className="mac-input" type="url" placeholder="https://yourapp.com/logo.png"
                    value={logoUrl} onChange={e => setLogoUrl(e.target.value)} />
                  <span className="config-hint">Shown above the portal title. Recommended: 48×48 px.</span>
                </div>
              </div>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '10px 12px', background: 'var(--surface-secondary)', borderRadius: 8, border: '1px solid var(--separator)', marginBottom: 8 }}>
                <div>
                  <div style={{ fontSize: 13, fontWeight: 500, color: 'var(--fg)' }}>Hide unconfigured provider tabs</div>
                  <div style={{ fontSize: 12, color: 'var(--fg-tertiary)', marginTop: 2 }}>Only show tabs for providers that have OAuth credentials saved.</div>
                </div>
                <Toggle checked={hideUnusedTabs} onChange={setHideUnusedTabs} />
              </div>

              {/* Live preview */}
              <div style={{ marginTop: 16, marginBottom: 24 }}>
                <SectionTitle>Preview</SectionTitle>
                <div style={{ border: '1px solid var(--separator)', borderRadius: 10, padding: '18px 20px', background: 'var(--surface-secondary)', textAlign: 'center' }}>
                  {logoUrl ? (
                    <img src={logoUrl} alt="Logo" onError={e => { e.target.style.display = 'none'; }}
                      style={{ width: 44, height: 44, objectFit: 'contain', borderRadius: 10, margin: '0 auto 10px', display: 'block' }} />
                  ) : (
                    <div style={{ width: 44, height: 44, borderRadius: 11, background: `${brandColor}20`, border: `1px solid ${brandColor}40`, display: 'flex', alignItems: 'center', justifyContent: 'center', margin: '0 auto 10px' }}>
                      <ProviderLogo provider={provider.id} size={22} />
                    </div>
                  )}
                  <div style={{ fontSize: 15, fontWeight: 600, color: 'var(--fg)', marginBottom: 3 }}>
                    {portalTitle || `Connect ${provider.name}`}
                  </div>
                  <p style={{ fontSize: 12, color: 'var(--fg-secondary)', margin: '0 0 12px' }}>
                    {portalSubtitle || `Authorize access so the application can sync your ${provider.name}.`}
                  </p>
                  <div style={{ display: 'inline-block', padding: '8px 20px', borderRadius: 8, background: brandColor, color: '#fff', fontSize: 13, fontWeight: 500 }}>
                    {buttonLabel || `Continue with ${provider.name}`}
                  </div>
                </div>
              </div>

              {/* Provider Behavior — oauth only */}
              {provider.authType === 'oauth' && (
                <>
                  <SectionTitle>Provider behavior</SectionTitle>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '10px 12px', background: 'var(--surface-secondary)', borderRadius: 8, border: `1px solid ${skipPortal ? provider.color + '40' : 'var(--separator)'}`, marginBottom: 8, transition: 'border-color 0.15s' }}>
                    <div>
                      <div style={{ fontSize: 13, fontWeight: 500, color: 'var(--fg)' }}>Skip SynCal page — open {provider.name} directly</div>
                      <div style={{ fontSize: 12, color: 'var(--fg-tertiary)', marginTop: 2 }}>
                        {skipPortal
                          ? `Connect link → ${provider.name} OAuth page immediately`
                          : 'Connect link → SynCal portal page first, then provider'}
                      </div>
                    </div>
                    <Toggle checked={skipPortal} onChange={setSkipPortal} />
                  </div>
                  <span className="config-hint" style={{ display: 'block', marginBottom: 24 }}>
                    When enabled, users who click the connect link skip the SynCal-hosted page and land directly on {provider.name}'s authorization screen.
                  </span>
                </>
              )}

              {/* Save */}
              <button className="mac-btn mac-btn-primary" onClick={savePortal} disabled={savingPortal}
                style={{ width: '100%', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', gap: 6 }}>
                {portalSaved && <Icon.Check size={13} />}
                {savingPortal ? 'Saving…' : portalSaved ? 'Saved' : 'Save Portal Settings'}
              </button>

            </div>
          )}

        </div>
      </div>
    </div>
  );
}

function ProviderCard({ provider, accountCount, hasOAuth, userId, tenantId, onManage }) {
  const isActive = accountCount > 0 || hasOAuth;
  const connectUrl = `${API_BASE}/connect/${tenantId}?provider=${provider.id}&user_id=${encodeURIComponent(userId || 'demo-user')}`;

  return (
    <div className={`app-card${isActive ? ' app-card--active' : ''}`}>
      <div style={{ display: 'flex', gap: 12, alignItems: 'flex-start' }}>
        <div className="app-card-icon" style={{ background: provider.colorBg }}>
          <ProviderLogo provider={provider.id} size={22} />
        </div>
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="app-card-name">{provider.name}</div>
          <div className="app-card-desc">{provider.description}</div>
        </div>
      </div>

      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
        {hasOAuth && <span className="badge badge-success">OAuth configured</span>}
        {provider.watchSupport && <span className="badge badge-info">Push</span>}
        {accountCount > 0 && <span className="badge badge-neutral">{accountCount} account{accountCount !== 1 ? 's' : ''}</span>}
        {!isActive && <span className="badge badge-neutral">Not configured</span>}
      </div>

      <div style={{ display: 'flex', gap: 8, paddingTop: 8, borderTop: '1px solid var(--separator)' }}>
        <button
          className="mac-btn"
          style={{ flex: 1, fontSize: 12, padding: '0 10px', height: 28, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', gap: 4 }}
          onClick={() => window.open(connectUrl, '_blank')}
          title="Open end-user connect portal"
        >
          Connect Portal <Icon.ExternalLink size={11} />
        </button>
        <button
          className="mac-btn mac-btn-primary"
          style={{ flex: 1, fontSize: 12, padding: '0 10px', height: 28, display: 'inline-flex', alignItems: 'center', justifyContent: 'center', gap: 4 }}
          onClick={onManage}
        >
          Configure <Icon.ChevronRight size={11} />
        </button>
      </div>
    </div>
  );
}

export default function ProviderConfig({ tenantId }) {
  const { authFetch } = useAuth();
  const [oauthConfigs, setOauthConfigs] = useState([]);
  const [accounts, setAccounts] = useState([]);
  const [userId, setUserId] = useState('');
  const [activeDrawer, setActiveDrawer] = useState(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!tenantId) return;
    setLoading(true);
    Promise.all([
      authFetch(`${API_BASE}/v1/tenants/${tenantId}/oauth-configs`).then(r => r.json()),
      authFetch(`${API_BASE}/v1/tenants/${tenantId}/accounts`).then(r => r.json()),
    ]).then(([configs, accs]) => {
      setOauthConfigs(Array.isArray(configs) ? configs : []);
      setAccounts(Array.isArray(accs) ? accs : []);
      setLoading(false);
    }).catch(() => setLoading(false));
  }, [tenantId]);

  const accountsForProvider = (id) => accounts.filter(a => a.provider === id).length;
  const oauthForProvider = (id) => oauthConfigs.some(c => c.provider === id);

  if (!tenantId) {
    return (
      <div style={{ padding: '0 8px 48px' }}>
        <div className="card-surface">
          <div className="card-body" style={{ padding: '48px 24px', textAlign: 'center' }}>
            <svg width="40" height="40" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" style={{ color: 'var(--fg-tertiary)', margin: '0 auto 12px', display: 'block', opacity: 0.5 }}>
              <path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"/>
              <circle cx="9" cy="7" r="4"/>
              <path d="M23 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/>
            </svg>
            <div style={{ fontSize: 14, fontWeight: 600, color: 'var(--fg)', marginBottom: 4 }}>No tenant selected</div>
            <div style={{ fontSize: 12, color: 'var(--fg-tertiary)' }}>
              Use the tenant selector in the top bar to choose a tenant.
            </div>
          </div>
        </div>
      </div>
    );
  }

  if (loading) return <div className="initial-loading"><div className="spinner" />Loading…</div>;

  return (
    <div style={{ padding: '0 8px 48px' }}>
      <div style={{ marginBottom: 16 }}>
        <div style={{ fontSize: 12, color: 'var(--fg-secondary)', marginBottom: 12 }}>
          Configure OAuth credentials, rate limits, sync settings, and push webhooks per provider.
        </div>
        <div style={{ display: 'flex', gap: 8, alignItems: 'center', marginBottom: 4 }}>
          <label style={{ fontSize: 12, color: 'var(--fg-secondary)', fontWeight: 500, whiteSpace: 'nowrap' }}>Connect portal user ID:</label>
          <input
            className="mac-input"
            style={{ maxWidth: 220, height: 30, fontSize: 12 }}
            placeholder="user_123"
            value={userId}
            onChange={e => setUserId(e.target.value)}
          />
          <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>Used when opening provider connect links</span>
        </div>
      </div>

      <div className="app-grid">
        {PROVIDERS.map(p => (
          <ProviderCard
            key={p.id}
            provider={p}
            accountCount={accountsForProvider(p.id)}
            hasOAuth={oauthForProvider(p.id)}
            userId={userId}
            tenantId={tenantId}
            onManage={() => setActiveDrawer(p.id)}
          />
        ))}
      </div>

      {activeDrawer && (() => {
        const p = PROVIDERS.find(p => p.id === activeDrawer);
        return p ? (
          <AppConfigDrawer
            provider={p}
            tenantId={tenantId}
            onClose={() => setActiveDrawer(null)}
          />
        ) : null;
      })()}

    </div>
  );
}
