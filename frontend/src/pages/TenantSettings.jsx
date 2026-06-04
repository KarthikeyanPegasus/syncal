import { useAuth } from '../auth/AuthContext';
import React, { useState, useEffect } from 'react';
import StatusIndicator from '../components/StatusIndicator';
import { Icon } from '../components/Icons';

const API_BASE = import.meta.env.VITE_API_BASE || '';

/* ─── Api-key row ────────────────────────────────────────────────── */
function KeyRow({ envKey, onRotate }) {
  const [copied, setCopied] = useState(false);
  const isTest = envKey?.environment === 'test';
  const label  = isTest ? 'TEST' : 'LIVE';
  const color  = isTest ? 'var(--warning-fg)' : 'var(--success-fg)';
  const bg     = isTest ? 'var(--warning-bg)'  : 'var(--success-bg)';

  const copy = () => {
    if (!envKey) return;
    navigator.clipboard.writeText(envKey.key_prefix + '…');
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };

  if (!envKey) {
    return (
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '7px 0' }}>
        <span style={{ fontSize: 10, fontWeight: 700, padding: '2px 7px', borderRadius: 20, background: bg, color, letterSpacing: '0.04em' }}>{label}</span>
        <span style={{ fontSize: 12, color: 'var(--fg-tertiary)', flex: 1 }}>No key yet</span>
        <button className="mac-btn" style={{ fontSize: 11, height: 24, padding: '0 10px', display: 'inline-flex', alignItems: 'center', gap: 4 }}
          onClick={() => onRotate(isTest ? 'test' : 'live')}>
          <Icon.Plus size={10} /> Generate
        </button>
      </div>
    );
  }

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '7px 0' }}>
      <span style={{ fontSize: 10, fontWeight: 700, padding: '2px 7px', borderRadius: 20, background: bg, color, letterSpacing: '0.04em', flexShrink: 0 }}>{label}</span>
      <code style={{ fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--fg-secondary)', flex: 1, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
        {envKey.key_prefix}…
      </code>
      <span style={{ fontSize: 11, color: 'var(--fg-tertiary)', flexShrink: 0 }}>
        {new Date(envKey.created_at).toLocaleDateString()}
      </span>
      <button className="mac-btn" style={{ fontSize: 11, height: 24, padding: '0 8px', flexShrink: 0, display: 'inline-flex', alignItems: 'center', gap: 3 }}
        onClick={copy} title="Copy prefix">
        {copied ? <Icon.Check size={11} color="var(--success-fg)" /> : <Icon.Copy size={11} />}
      </button>
      <button className="mac-btn" style={{ fontSize: 11, height: 24, padding: '0 8px', flexShrink: 0, display: 'inline-flex', alignItems: 'center', gap: 3 }}
        onClick={() => onRotate(envKey.environment)} title="Rotate key">
        <Icon.Refresh size={11} />
      </button>
    </div>
  );
}

/* ─── One-time API key display ───────────────────────────────────── */
function ApiKeyModal({ keys, onClose }) {
  const [copied, setCopied] = useState({});
  const copy = (key, idx) => {
    navigator.clipboard.writeText(key);
    setCopied(prev => ({ ...prev, [idx]: true }));
    setTimeout(() => setCopied(prev => ({ ...prev, [idx]: false })), 2000);
  };

  const keyList = Array.isArray(keys) ? keys : [{ env: 'live', apiKey: keys }];

  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.35)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000, backdropFilter: 'blur(4px)' }}>
      <div className="glass-card" style={{ width: 460, padding: 24 }}>
        <h3 style={{ fontSize: 15, fontWeight: 600, margin: '0 0 16px' }}>
          {keyList.length > 1 ? 'API Keys Generated' : 'API Key Generated'}
        </h3>
        <div style={{ marginBottom: 16, fontSize: 12, color: 'var(--warning-fg)', background: 'var(--warning-bg)', padding: '8px 12px', borderRadius: 6, display: 'flex', gap: 8, alignItems: 'flex-start' }}>
          <Icon.Warning size={14} color="var(--warning-fg)" style={{ marginTop: 1, flexShrink: 0 }} />
          Copy these keys now — we only store a hash and cannot show them again.
        </div>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          {keyList.map((k, i) => {
            const isTest = k.env === 'test';
            return (
              <div key={i} style={{ background: 'var(--surface-secondary)', borderRadius: 8, padding: '10px 12px' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 6 }}>
                  <span style={{
                    fontSize: 10, fontWeight: 700, padding: '2px 7px', borderRadius: 20, letterSpacing: '0.04em',
                    background: isTest ? 'var(--warning-bg)' : 'var(--success-bg)',
                    color:      isTest ? 'var(--warning-fg)' : 'var(--success-fg)',
                  }}>{isTest ? 'TEST' : 'LIVE'}</span>
                  <span style={{ fontSize: 12, color: 'var(--fg-secondary)' }}>{isTest ? 'Test API Key' : 'Production API Key'}</span>
                </div>
                <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                  <code style={{ fontFamily: 'var(--font-mono)', fontSize: 11, flex: 1, wordBreak: 'break-all', color: 'var(--fg)', background: 'var(--surface)', padding: '8px 10px', borderRadius: 6, border: '1px solid var(--separator)' }}>
                    {k.apiKey}
                  </code>
                  <button className="mac-btn" onClick={() => copy(k.apiKey, i)} style={{ flexShrink: 0, display: 'flex', alignItems: 'center', gap: 4, fontSize: 12 }}>
                    {copied[i] ? <Icon.Check size={12} color="var(--success-fg)" /> : <Icon.Copy size={12} />}
                    {copied[i] ? 'Copied' : 'Copy'}
                  </button>
                </div>
              </div>
            );
          })}
        </div>
        <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 20 }}>
          <button className="mac-btn mac-btn-primary" onClick={onClose}>Done</button>
        </div>
      </div>
    </div>
  );
}

/* ─── Add tenant modal ───────────────────────────────────────────── */
function AddTenantModal({ onClose, onCreated }) {
  const { authFetch } = useAuth();
  const [name, setName] = useState('');
  const [companyUrl, setCompanyUrl] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!name.trim()) return;
    setSubmitting(true);
    try {
      const res = await authFetch(`${API_BASE}/v1/tenants`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, company_url: companyUrl }),
      });
      const tenantData = await res.json();
      if (!res.ok) throw new Error(tenantData.error || 'Failed to create tenant');

      const [testRes, liveRes] = await Promise.all([
        authFetch(`${API_BASE}/v1/tenants/${tenantData.id}/keys?environment=test`, { method: 'POST' }),
        authFetch(`${API_BASE}/v1/tenants/${tenantData.id}/keys?environment=live`, { method: 'POST' }),
      ]);
      const [testData, liveData] = await Promise.all([testRes.json(), liveRes.json()]);
      if (!testRes.ok) throw new Error(testData.error || 'Failed to generate test key');
      if (!liveRes.ok) throw new Error(liveData.error || 'Failed to generate live key');

      onCreated(tenantData, [
        { env: 'test', apiKey: testData.api_key },
        { env: 'live', apiKey: liveData.api_key },
      ]);
    } catch (err) {
      alert(`Error: ${err.message}`);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.35)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000, backdropFilter: 'blur(4px)' }}>
      <div className="glass-card" style={{ width: 440, padding: 24 }}>
        <h3 style={{ fontSize: 15, fontWeight: 600, margin: '0 0 16px' }}>Register New Tenant</h3>
        <form onSubmit={handleSubmit}>
          <div style={{ marginBottom: 16 }}>
            <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 4, color: 'var(--fg-secondary)' }}>Tenant Name *</label>
            <input className="mac-input" placeholder="e.g., Stark Industries" value={name} onChange={e => setName(e.target.value)} required />
          </div>
          <div style={{ marginBottom: 24 }}>
            <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 4, color: 'var(--fg-secondary)' }}>Company URL</label>
            <input className="mac-input" placeholder="https://stark.com" type="url" value={companyUrl} onChange={e => setCompanyUrl(e.target.value)} />
          </div>
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
            <button type="button" className="mac-btn" onClick={onClose} disabled={submitting}>Cancel</button>
            <button type="submit" className="mac-btn mac-btn-primary" disabled={submitting || !name}>
              {submitting ? 'Creating…' : 'Create & Generate Keys'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

/* ─── Edit tenant modal ──────────────────────────────────────────── */
function EditTenantModal({ tenant, onClose, onSaved }) {
  const { authFetch } = useAuth();
  const [name, setName] = useState(tenant.name || '');
  const [companyUrl, setCompanyUrl] = useState(tenant.companyUrl || '');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!name.trim()) return;
    setSubmitting(true);
    setError('');
    try {
      const res = await authFetch(`${API_BASE}/v1/tenants/${tenant.id}`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, company_url: companyUrl }),
      });
      if (!res.ok) {
        const d = await res.json();
        throw new Error(d.error || 'Failed to update tenant');
      }
      onSaved({ ...tenant, name, companyUrl });
    } catch (err) {
      setError(err.message);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.35)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000, backdropFilter: 'blur(4px)' }}>
      <div className="glass-card" style={{ width: 440, padding: 24 }}>
        <h3 style={{ fontSize: 15, fontWeight: 600, margin: '0 0 16px' }}>Edit Tenant</h3>
        {error && (
          <div style={{ background: 'rgba(255,59,48,0.08)', border: '1px solid rgba(255,59,48,0.2)', borderRadius: 8, padding: '8px 12px', fontSize: 13, color: 'var(--mac-red)', marginBottom: 12 }}>
            {error}
          </div>
        )}
        <form onSubmit={handleSubmit}>
          <div style={{ marginBottom: 14 }}>
            <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 4, color: 'var(--fg-secondary)' }}>Tenant Name *</label>
            <input className="mac-input" value={name} onChange={e => setName(e.target.value)} required />
          </div>
          <div style={{ marginBottom: 24 }}>
            <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 4, color: 'var(--fg-secondary)' }}>Company URL</label>
            <input className="mac-input" placeholder="https://example.com" type="url" value={companyUrl} onChange={e => setCompanyUrl(e.target.value)} />
          </div>
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
            <button type="button" className="mac-btn" onClick={onClose} disabled={submitting}>Cancel</button>
            <button type="submit" className="mac-btn mac-btn-primary" disabled={submitting || !name}>
              {submitting ? 'Saving…' : 'Save Changes'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}

/* ─── API key management modal ──────────────────────────────────── */
function KeyManagementModal({ tenant, onClose }) {
  const { authFetch } = useAuth();
  const [keys, setKeys] = useState([]);
  const [newKey, setNewKey] = useState(null);
  const [loading, setLoading] = useState(true);

  const loadKeys = () =>
    authFetch(`${API_BASE}/v1/tenants/${tenant.id}/keys`)
      .then(r => r.json())
      .then(data => { setKeys(Array.isArray(data) ? data : []); setLoading(false); })
      .catch(() => setLoading(false));

  useEffect(() => { loadKeys(); }, [tenant.id]);

  const rotate = async (environment) => {
    const res = await authFetch(`${API_BASE}/v1/tenants/${tenant.id}/keys?environment=${environment}`, { method: 'POST' });
    const data = await res.json();
    if (res.ok) {
      setNewKey([{ env: environment, apiKey: data.api_key }]);
      loadKeys();
    }
  };

  const testKey = keys.find(k => k.environment === 'test') || null;
  const liveKey = keys.find(k => k.environment === 'live') || null;

  return (
    <>
      <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.35)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000, backdropFilter: 'blur(4px)' }}>
        <div className="glass-card" style={{ width: 480, padding: 24 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 20 }}>
            <div>
              <h3 style={{ fontSize: 15, fontWeight: 600, margin: 0 }}>API Keys</h3>
              <div style={{ fontSize: 12, color: 'var(--fg-secondary)', marginTop: 2 }}>{tenant.name}</div>
            </div>
            <button onClick={onClose} style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--fg-tertiary)', padding: 4, borderRadius: 4, display: 'flex' }}>
              <Icon.X size={15} />
            </button>
          </div>
          {loading ? (
            <div style={{ padding: '24px 0', textAlign: 'center', color: 'var(--fg-tertiary)', fontSize: 13 }}>Loading…</div>
          ) : (
            <div>
              <KeyRow envKey={testKey} onRotate={rotate} />
              <div style={{ borderTop: '1px solid var(--separator)' }} />
              <KeyRow envKey={liveKey} onRotate={rotate} />
            </div>
          )}
          <div style={{ display: 'flex', justifyContent: 'flex-end', marginTop: 20 }}>
            <button className="mac-btn" onClick={onClose}>Close</button>
          </div>
        </div>
      </div>
      {newKey && <ApiKeyModal keys={newKey} onClose={() => setNewKey(null)} />}
    </>
  );
}

/* ─── Sync strategy badge ────────────────────────────────────────── */
const SYNC_STRATEGY_META = {
  fcfs:        { label: 'FCFS',        color: '#007AFF', bg: 'rgba(0,122,255,0.08)'  },
  round_robin: { label: 'Round Robin', color: '#FF9500', bg: 'rgba(255,149,0,0.08)'  },
};

/* ─── Tenant table ───────────────────────────────────────────────── */
function TenantTable({ tenants, selectedId, onSelect, onEdit, onDelete, onStrategyChange, onManageKeys, allKeys }) {
  return (
    <div style={{ overflowX: 'auto', borderRadius: 10, border: '1px solid var(--separator)' }}>
      <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
        <thead>
          <tr style={{ background: 'var(--surface-secondary)', borderBottom: '1px solid var(--separator)' }}>
            {['Tenant', 'ID', 'Status', 'Sync Strategy', 'API Keys', 'Created', 'Actions'].map(h => (
              <th key={h} style={{ padding: '10px 14px', textAlign: 'left', fontSize: 11, fontWeight: 600, color: 'var(--fg-tertiary)', letterSpacing: '0.04em', textTransform: 'uppercase', whiteSpace: 'nowrap' }}>{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {tenants.map((t, i) => {
            const m = SYNC_STRATEGY_META[t.default_sync_strategy || 'fcfs'] || SYNC_STRATEGY_META.fcfs;
            const isSelected = t.id === selectedId;
            const tKeys = allKeys[t.id] || [];
            const hasTest = tKeys.some(k => k.environment === 'test');
            const hasLive = tKeys.some(k => k.environment === 'live');
            return (
              <tr
                key={t.id}
                onClick={() => onSelect(t.id)}
                style={{
                  background: isSelected ? 'var(--accent-bg)' : i % 2 === 0 ? 'transparent' : 'var(--surface-secondary)',
                  borderBottom: '1px solid var(--separator)',
                  cursor: 'pointer',
                  transition: 'background 0.12s',
                }}
              >
                <td style={{ padding: '11px 14px' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                    <div style={{
                      width: 30, height: 30, borderRadius: 7, flexShrink: 0,
                      background: 'var(--accent-bg)', color: 'var(--accent)',
                      display: 'flex', alignItems: 'center', justifyContent: 'center',
                      fontWeight: 700, fontSize: 14,
                    }}>
                      {t.name.charAt(0).toUpperCase()}
                    </div>
                    <div>
                      <div style={{ fontWeight: 600, color: 'var(--fg)' }}>{t.name}</div>
                      {t.companyUrl && <div style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>{t.companyUrl.replace(/^https?:\/\//, '')}</div>}
                    </div>
                  </div>
                </td>
                <td style={{ padding: '11px 14px' }}>
                  <code style={{ fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--fg-secondary)', background: 'var(--surface)', padding: '2px 6px', borderRadius: 4 }}>
                    {t.id.substring(0, 8)}…
                  </code>
                </td>
                <td style={{ padding: '11px 14px' }}>
                  <StatusIndicator status={t.status === 'active' ? 'success' : 'inactive'} label={t.status} />
                </td>
                <td style={{ padding: '11px 14px' }}>
                  <button
                    onClick={e => { e.stopPropagation(); onStrategyChange(t); }}
                    style={{ padding: '3px 10px', borderRadius: 10, fontSize: 11, fontWeight: 600, border: `1px solid ${m.color}40`, background: m.bg, color: m.color, cursor: 'pointer' }}
                    title="Click to toggle sync strategy"
                  >
                    {m.label}
                  </button>
                </td>
                <td style={{ padding: '11px 14px' }}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 6 }} onClick={e => e.stopPropagation()}>
                    <span style={{ fontSize: 10, fontWeight: 700, padding: '2px 7px', borderRadius: 20, letterSpacing: '0.04em',
                      background: hasTest ? 'var(--warning-bg)' : 'var(--surface-secondary)',
                      color: hasTest ? 'var(--warning-fg)' : 'var(--fg-tertiary)',
                      border: `1px solid ${hasTest ? 'var(--warning-fg)' : 'var(--separator)'}20`,
                    }}>TEST</span>
                    <span style={{ fontSize: 10, fontWeight: 700, padding: '2px 7px', borderRadius: 20, letterSpacing: '0.04em',
                      background: hasLive ? 'var(--success-bg)' : 'var(--surface-secondary)',
                      color: hasLive ? 'var(--success-fg)' : 'var(--fg-tertiary)',
                      border: `1px solid ${hasLive ? 'var(--success-fg)' : 'var(--separator)'}20`,
                    }}>LIVE</span>
                    <button
                      className="mac-btn"
                      style={{ fontSize: 11, height: 24, padding: '0 8px', display: 'inline-flex', alignItems: 'center', gap: 3, marginLeft: 2 }}
                      onClick={() => onManageKeys(t)}
                      title="Manage API keys"
                    >
                      Manage
                    </button>
                  </div>
                </td>
                <td style={{ padding: '11px 14px', fontSize: 12, color: 'var(--fg-tertiary)', whiteSpace: 'nowrap' }}>
                  {t.createdAt ? new Date(t.createdAt).toLocaleDateString() : '—'}
                </td>
                <td style={{ padding: '11px 14px' }}>
                  <div style={{ display: 'flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                    <button
                      className="mac-btn"
                      style={{ fontSize: 11, height: 26, padding: '0 10px', display: 'inline-flex', alignItems: 'center', gap: 4 }}
                      onClick={() => onEdit(t)}
                      title="Edit tenant"
                    >
                      Edit
                    </button>
                    <button
                      className="mac-btn mac-btn-danger"
                      style={{ fontSize: 11, height: 26, padding: '0 10px' }}
                      onClick={() => onDelete(t)}
                      title="Delete tenant"
                    >
                      Delete
                    </button>
                  </div>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/* ─── Page ───────────────────────────────────────────────────────── */
export default function TenantSettings({ tenantId, onTenantCreated, onSelectTenant }) {
  const { authFetch } = useAuth();
  const [showAddModal, setShowAddModal]     = useState(false);
  const [generatedKeys, setGeneratedKeys]   = useState(null);
  const [tenants, setTenants]               = useState([]);
  const [allKeys, setAllKeys]               = useState({});
  const [initialLoading, setInitialLoading] = useState(true);
  const [editingTenant, setEditingTenant]   = useState(null);
  const [keysTenant, setKeysTenant]         = useState(null);

  const loadAllKeys = (tenantList) => {
    Promise.all(
      tenantList.map(t =>
        authFetch(`${API_BASE}/v1/tenants/${t.id}/keys`).then(r => r.json()).then(keys => [t.id, Array.isArray(keys) ? keys : []]).catch(() => [t.id, []])
      )
    ).then(entries => setAllKeys(Object.fromEntries(entries)));
  };

  const loadTenants = (silent = false) => {
    if (!silent) setInitialLoading(true);
    return authFetch(`${API_BASE}/v1/tenants`)
      .then(r => r.json())
      .then(data => {
        const list = Array.isArray(data) ? data : [];
        setTenants(list);
        loadAllKeys(list);
      })
      .catch(() => {})
      .finally(() => setInitialLoading(false));
  };

  useEffect(() => { loadTenants(); }, []);

  const handleTenantCreated = (tenant, keys) => {
    setShowAddModal(false);
    setTenants(prev => prev.find(t => t.id === tenant.id) ? prev : [tenant, ...prev]);
    onTenantCreated?.(tenant);
    setGeneratedKeys(keys);
    onSelectTenant?.(tenant.id);
  };

  const handleStrategyToggle = async (tenant) => {
    const next = (tenant.default_sync_strategy || 'fcfs') === 'fcfs' ? 'round_robin' : 'fcfs';
    await authFetch(`${API_BASE}/v1/tenants/${tenant.id}/sync-strategy`, {
      method: 'PATCH', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ default_sync_strategy: next }),
    });
    setTenants(prev => prev.map(t => t.id === tenant.id ? { ...t, default_sync_strategy: next } : t));
  };

  const handleTenantSaved = (updated) => {
    setTenants(prev => prev.map(t => t.id === updated.id ? { ...t, ...updated } : t));
    setEditingTenant(null);
  };

  const handleTenantDelete = async (tenant) => {
    if (!confirm(`Delete tenant "${tenant.name}"? This action cannot be undone and will remove all associated accounts, keys, and configurations.`)) return;
    const res = await authFetch(`${API_BASE}/v1/tenants/${tenant.id}`, { method: 'DELETE' });
    if (res.ok || res.status === 204) {
      setTenants(prev => prev.filter(t => t.id !== tenant.id));
      if (tenantId === tenant.id) onSelectTenant?.(null);
    } else {
      const d = await res.json().catch(() => ({}));
      alert(`Failed to delete tenant: ${d.error || res.statusText}`);
    }
  };

  if (initialLoading) return <div className="initial-loading"><div className="spinner" />Loading…</div>;

  return (
    <div style={{ padding: '0 8px 48px' }}>
      <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', marginBottom: 28 }}>
        <div>
          <h2 style={{ fontSize: 22, fontWeight: 700, color: 'var(--fg)', margin: 0, letterSpacing: -0.3 }}>Tenants</h2>
          <p style={{ fontSize: 14, color: 'var(--fg-secondary)', margin: '4px 0 0' }}>Manage tenants and API keys</p>
        </div>
        <button className="mac-btn mac-btn-primary" onClick={() => setShowAddModal(true)} style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
          <Icon.Plus size={13} /> Add Tenant
        </button>
      </div>

      <div style={{ marginBottom: 8, display: 'flex', alignItems: 'baseline', justifyContent: 'space-between' }}>
        <div style={{ fontSize: 13, fontWeight: 600, color: 'var(--fg)', letterSpacing: -0.1 }}>Registered Tenants</div>
        <span className="badge badge-neutral">{tenants.length}</span>
      </div>

      {tenants.length === 0 ? (
        <div className="card-surface" style={{ marginBottom: 32 }}>
          <div className="empty-state">
            <svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" style={{ opacity: 0.4 }}>
              <rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>
            </svg>
            <div style={{ fontSize: 13, fontWeight: 600, color: 'var(--fg)' }}>No tenants yet</div>
            <div style={{ fontSize: 12, color: 'var(--fg-tertiary)' }}>Click "+ Add Tenant" to register the first one.</div>
          </div>
        </div>
      ) : (
        <TenantTable
          tenants={tenants}
          selectedId={tenantId}
          onSelect={id => onSelectTenant?.(id)}
          onEdit={t => setEditingTenant(t)}
          onDelete={handleTenantDelete}
          onStrategyChange={handleStrategyToggle}
          onManageKeys={t => setKeysTenant(t)}
          allKeys={allKeys}
        />
      )}

      {showAddModal && <AddTenantModal onClose={() => setShowAddModal(false)} onCreated={handleTenantCreated} />}
      {generatedKeys && <ApiKeyModal keys={generatedKeys} onClose={() => setGeneratedKeys(null)} />}
      {editingTenant && (
        <EditTenantModal
          tenant={editingTenant}
          onClose={() => setEditingTenant(null)}
          onSaved={handleTenantSaved}
        />
      )}
      {keysTenant && (
        <KeyManagementModal
          tenant={keysTenant}
          onClose={() => setKeysTenant(null)}
        />
      )}
    </div>
  );
}
