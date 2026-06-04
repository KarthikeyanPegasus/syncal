import React, { useState, useEffect, useCallback } from 'react';
import Card from '../components/Card';
import StatusIndicator from '../components/StatusIndicator';
import { Icon } from '../components/Icons';

const API_BASE = import.meta.env.VITE_API_BASE || '';

function CreateLinkModal({ tenantId, accounts, onClose, onCreated }) {
  const [form, setForm] = useState({
    account_id: accounts[0]?.id || '',
    title: '',
    description: '',
    duration_minutes: 30,
    buffer_before_minutes: 0,
    buffer_after_minutes: 0,
    min_notice_hours: 1,
    max_days_ahead: 30,
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
  });
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  const set = (k, v) => setForm(f => ({ ...f, [k]: v }));

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!form.title.trim() || !form.account_id) { setError('Title and account are required.'); return; }
    setSubmitting(true); setError('');
    const res = await fetch(`${API_BASE}/v1/scheduling/links`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ...form, tenant_id: tenantId }),
    });
    const data = await res.json();
    if (res.ok) { onCreated(data); }
    else { setError(data.error || 'Failed to create link'); setSubmitting(false); }
  };

  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.3)', backdropFilter: 'blur(4px)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000 }}>
      <div className="glass-card" style={{ width: 500, padding: 24, maxHeight: '90vh', overflowY: 'auto' }}>
        <h3 style={{ fontSize: 15, fontWeight: 600, marginBottom: 20 }}>New Scheduling Link</h3>
        {error && <div style={{ background: 'rgba(255,59,48,0.08)', border: '1px solid rgba(255,59,48,0.2)', borderRadius: 8, padding: '8px 12px', fontSize: 13, color: 'var(--mac-red)', marginBottom: 12 }}>{error}</div>}
        <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          <Field label="Event Type Name *">
            <input className="mac-input" placeholder="e.g. 30 Minute Meeting" value={form.title} onChange={e => set('title', e.target.value)} required />
          </Field>
          <Field label="Description">
            <textarea className="mac-input" rows={2} placeholder="Brief description shown to invitees" value={form.description} onChange={e => set('description', e.target.value)} style={{ resize: 'vertical' }} />
          </Field>
          <Field label="Host Account">
            <select className="mac-input" value={form.account_id} onChange={e => set('account_id', e.target.value)}>
              {accounts.map(a => <option key={a.id} value={a.id}>{a.email} ({a.provider})</option>)}
            </select>
          </Field>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
            <Field label="Duration (minutes)">
              <input type="number" className="mac-input" min={5} max={480} value={form.duration_minutes} onChange={e => set('duration_minutes', +e.target.value)} />
            </Field>
            <Field label="Timezone">
              <select className="mac-input" value={form.timezone} onChange={e => set('timezone', e.target.value)}>
                {['UTC','America/New_York','America/Chicago','America/Los_Angeles','Europe/London','Europe/Paris','Asia/Tokyo','Asia/Singapore','Asia/Kolkata'].map(tz =>
                  <option key={tz} value={tz}>{tz}</option>
                )}
              </select>
            </Field>
            <Field label="Buffer before (min)">
              <input type="number" className="mac-input" min={0} max={120} value={form.buffer_before_minutes} onChange={e => set('buffer_before_minutes', +e.target.value)} />
            </Field>
            <Field label="Buffer after (min)">
              <input type="number" className="mac-input" min={0} max={120} value={form.buffer_after_minutes} onChange={e => set('buffer_after_minutes', +e.target.value)} />
            </Field>
            <Field label="Min notice (hours)">
              <input type="number" className="mac-input" min={0} max={168} value={form.min_notice_hours} onChange={e => set('min_notice_hours', +e.target.value)} />
            </Field>
            <Field label="Max days ahead">
              <input type="number" className="mac-input" min={1} max={365} value={form.max_days_ahead} onChange={e => set('max_days_ahead', +e.target.value)} />
            </Field>
          </div>
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end', marginTop: 4 }}>
            <button type="button" className="mac-btn" onClick={onClose} disabled={submitting}>Cancel</button>
            <button type="submit" className="mac-btn mac-btn-primary" disabled={submitting}>{submitting ? 'Creating…' : 'Create Link'}</button>
          </div>
        </form>
      </div>
    </div>
  );
}

function Field({ label, children }) {
  return (
    <div>
      <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 5, color: 'var(--fg-secondary)' }}>{label}</label>
      {children}
    </div>
  );
}

function BookingsPanel({ slug, onClose }) {
  const [bookings, setBookings] = useState([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    fetch(`${API_BASE}/v1/scheduling/links/${slug}/bookings`)
      .then(r => r.json())
      .then(data => { setBookings(Array.isArray(data) ? data : []); setLoading(false); })
      .catch(() => setLoading(false));
  }, [slug]);

  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.3)', backdropFilter: 'blur(4px)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000 }}>
      <div className="glass-card" style={{ width: 600, padding: 24, maxHeight: '80vh', display: 'flex', flexDirection: 'column' }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16 }}>
          <h3 style={{ fontSize: 15, fontWeight: 600, margin: 0 }}>Bookings — /{slug}</h3>
          <button className="mac-btn" style={{ padding: '4px', display: 'inline-flex', alignItems: 'center' }} onClick={onClose}><Icon.X size={14} /></button>
        </div>
        {loading ? <div style={{ textAlign: 'center', padding: 24 }}><div className="spinner" /></div> : (
          <div className="table-container" style={{ overflowY: 'auto' }}>
            <table className="data-table">
              <thead><tr><th>Invitee</th><th>Start</th><th>Status</th></tr></thead>
              <tbody>
                {bookings.map(b => (
                  <tr key={b.id}>
                    <td>
                      <div style={{ fontWeight: 500 }}>{b.invitee_name}</div>
                      <div style={{ fontSize: 11, color: 'var(--fg-secondary)' }}>{b.invitee_email}</div>
                    </td>
                    <td style={{ fontSize: 12 }}>{new Date(b.start).toLocaleString()}</td>
                    <td><StatusIndicator status={b.status === 'confirmed' ? 'success' : 'error'} label={b.status} /></td>
                  </tr>
                ))}
                {bookings.length === 0 && (
                  <tr><td colSpan="3" style={{ textAlign: 'center', padding: 24, color: 'var(--fg-secondary)' }}>No bookings yet</td></tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}

export default function SchedulingLinks({ tenantId }) {
  const [links, setLinks] = useState([]);
  const [accounts, setAccounts] = useState([]);
  const [loading, setLoading] = useState(true);
  const [showCreate, setShowCreate] = useState(false);
  const [viewBookings, setViewBookings] = useState(null);
  const [copied, setCopied] = useState('');

  const load = useCallback(() => {
    if (!tenantId) return;
    setLoading(true);
    Promise.all([
      fetch(`${API_BASE}/v1/scheduling/links?tenant_id=${tenantId}`).then(r => r.json()),
      fetch(`${API_BASE}/v1/tenants/${tenantId}/accounts`).then(r => r.json()),
    ]).then(([linksData, accts]) => {
      setLinks(Array.isArray(linksData) ? linksData : []);
      setAccounts(Array.isArray(accts) ? accts : []);
      setLoading(false);
    }).catch(() => setLoading(false));
  }, [tenantId]);

  useEffect(() => { load(); }, [load]);

  const toggleActive = async (slug, current) => {
    await fetch(`${API_BASE}/v1/scheduling/links/${slug}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ active: !current }),
    });
    load();
  };

  const deleteLink = async (slug) => {
    if (!confirm('Delete this scheduling link?')) return;
    await fetch(`${API_BASE}/v1/scheduling/links/${slug}`, { method: 'DELETE' });
    load();
  };

  const copyLink = (slug) => {
    const url = `${window.location.origin}/book/${slug}`;
    navigator.clipboard.writeText(url);
    setCopied(slug);
    setTimeout(() => setCopied(''), 2000);
  };

  if (loading) return <div className="initial-loading"><div className="spinner" />Loading Scheduling Links…</div>;

  return (
    <div>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: 20 }}>
        <div>
          <div className="section-title" style={{ marginBottom: 2 }}>Scheduling Links</div>
          <div className="section-subtitle">Share booking pages with invitees — slots are calculated from live calendar data</div>
        </div>
        <button className="mac-btn mac-btn-primary" onClick={() => setShowCreate(true)} disabled={accounts.length === 0}>
          + New Link
        </button>
      </div>

      {accounts.length === 0 && (
        <Card title="No accounts connected">
          <p style={{ fontSize: 13, color: 'var(--fg-secondary)', margin: 0 }}>
            Connect a calendar account before creating scheduling links.
          </p>
        </Card>
      )}

      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        {links.map(link => (
          <div key={link.id} className="card-surface" style={{ padding: '16px 20px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12 }}>
              <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 4 }}>
                  <span style={{ fontSize: 15, fontWeight: 600 }}>{link.title}</span>
                  <StatusIndicator status={link.active ? 'success' : 'inactive'} label={link.active ? 'active' : 'inactive'} />
                </div>
                <div style={{ fontSize: 12, color: 'var(--fg-secondary)', display: 'flex', gap: 16, flexWrap: 'wrap' }}>
                  <span>{link.duration_minutes} min</span>
                  <span>{link.host_email}</span>
                  <span>{link.timezone}</span>
                  <span>{link.booking_count} booking{link.booking_count !== 1 ? 's' : ''}</span>
                </div>
                {link.description && (
                  <div style={{ fontSize: 12, color: 'var(--fg-tertiary)', marginTop: 4 }}>{link.description}</div>
                )}
                <div style={{ marginTop: 8, fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--accent0)', background: 'rgba(0,122,255,0.06)', padding: '3px 8px', borderRadius: 5, display: 'inline-block' }}>
                  /book/{link.slug}
                </div>
              </div>
              <div style={{ display: 'flex', gap: 6, flexShrink: 0, flexWrap: 'wrap', justifyContent: 'flex-end' }}>
                <button className="mac-btn" style={{ fontSize: 12, display: 'inline-flex', alignItems: 'center', gap: 5 }} onClick={() => copyLink(link.slug)}>
                  {copied === link.slug ? <><Icon.Check size={13} /> Copied</> : <><Icon.Copy size={13} /> Copy Link</>}
                </button>
                <button className="mac-btn" style={{ fontSize: 12 }} onClick={() => setViewBookings(link.slug)}>
                  Bookings ({link.booking_count})
                </button>
                <button className="mac-btn" style={{ fontSize: 12 }} onClick={() => window.open(`/book/${link.slug}`, '_blank')}>
                  Preview
                </button>
                <button className="mac-btn" style={{ fontSize: 12 }} onClick={() => toggleActive(link.slug, link.active)}>
                  {link.active ? 'Deactivate' : 'Activate'}
                </button>
                <button className="mac-btn mac-btn-danger" style={{ fontSize: 12 }} onClick={() => deleteLink(link.slug)}>Delete</button>
              </div>
            </div>
          </div>
        ))}
        {links.length === 0 && accounts.length > 0 && (
          <Card title="No scheduling links yet">
            <p style={{ fontSize: 13, color: 'var(--fg-secondary)', margin: 0 }}>
              Create your first scheduling link to start accepting bookings.
            </p>
          </Card>
        )}
      </div>

      {showCreate && (
        <CreateLinkModal
          tenantId={tenantId}
          accounts={accounts}
          onClose={() => setShowCreate(false)}
          onCreated={() => { setShowCreate(false); load(); }}
        />
      )}
      {viewBookings && <BookingsPanel slug={viewBookings} onClose={() => setViewBookings(null)} />}
    </div>
  );
}
