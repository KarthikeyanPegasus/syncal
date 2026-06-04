import React, { useState, useEffect, useCallback } from 'react';
import Card from '../components/Card';
import StatusIndicator from '../components/StatusIndicator';
import { Icon } from '../components/Icons';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const providerColor = { google: '#4285F4', outlook: '#0078D4', caldav: '#34A853', ical: '#FF9500' };

const syncStateStyle = {
  synced:           { bg: 'rgba(52,168,83,0.12)',  color: '#34A853', label: 'synced' },
  conflict:         { bg: 'rgba(234,67,53,0.12)',  color: '#EA4335', label: 'conflict' },
  pending_inbound:  { bg: 'rgba(66,133,244,0.12)', color: '#4285F4', label: 'pending ↓' },
  pending_outbound: { bg: 'rgba(251,188,5,0.12)',  color: '#FBBC05', label: 'pending ↑' },
};

function SyncStateBadge({ state }) {
  const s = syncStateStyle[state] || { bg: 'rgba(128,128,128,0.12)', color: '#888', label: state || 'unknown' };
  return (
    <span style={{
      display: 'inline-flex', alignItems: 'center', gap: 4,
      padding: '2px 8px', borderRadius: 12, fontSize: 11, fontWeight: 600,
      background: s.bg, color: s.color, whiteSpace: 'nowrap',
    }}>
      {state === 'conflict' && <span style={{ fontSize: 10 }}>⚠</span>}
      {s.label}
    </span>
  );
}

function ConflictBadge({ syncState }) {
  if (syncState !== 'conflict') return <span style={{ color: 'var(--fg-tertiary)', fontSize: 12 }}>—</span>;
  return (
    <span style={{
      display: 'inline-flex', alignItems: 'center', gap: 4,
      padding: '2px 8px', borderRadius: 12, fontSize: 11, fontWeight: 700,
      background: 'rgba(234,67,53,0.15)', color: '#EA4335',
    }}>
      ⚠ conflict
    </span>
  );
}

function EventDetailModal({ event, onClose }) {
  if (!event) return null;
  return (
    <div style={{
      position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.3)',
      backdropFilter: 'blur(4px)', display: 'flex', alignItems: 'center',
      justifyContent: 'center', zIndex: 1000,
    }} onClick={onClose}>
      <div className="glass-card" style={{ width: 520, padding: 24, maxHeight: '85vh', overflowY: 'auto' }}
        onClick={e => e.stopPropagation()}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: 16 }}>
          <h3 style={{ fontSize: 16, fontWeight: 600, margin: 0 }}>{event.title}</h3>
          <button className="mac-btn" style={{ padding: '4px', display: 'inline-flex', alignItems: 'center' }} onClick={onClose}>
            <Icon.X size={14} />
          </button>
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: 10, fontSize: 13 }}>
          {/* Sync state */}
          <div style={{ display: 'flex', gap: 12, alignItems: 'center' }}>
            <span style={{ width: 110, flexShrink: 0, color: 'var(--fg-secondary)', fontWeight: 500 }}>Sync State</span>
            <SyncStateBadge state={event.sync_state} />
          </div>

          {/* Inbound times */}
          <div style={{
            background: 'rgba(66,133,244,0.06)', borderRadius: 8, padding: '10px 12px',
            border: '1px solid rgba(66,133,244,0.15)',
          }}>
            <div style={{ fontSize: 11, fontWeight: 700, color: '#4285F4', marginBottom: 6, textTransform: 'uppercase', letterSpacing: '0.05em' }}>
              Inbound (from provider)
            </div>
            <Row label="Start" value={fmt(event.inbound_start)} />
            <Row label="End"   value={fmt(event.inbound_end)} />
            {event.last_inbound_at && <Row label="Last synced" value={fmt(event.last_inbound_at)} />}
          </div>

          {/* Outbound times */}
          <div style={{
            background: 'rgba(251,188,5,0.06)', borderRadius: 8, padding: '10px 12px',
            border: '1px solid rgba(251,188,5,0.2)',
          }}>
            <div style={{ fontSize: 11, fontWeight: 700, color: '#FBBC05', marginBottom: 6, textTransform: 'uppercase', letterSpacing: '0.05em' }}>
              Outbound (to provider)
            </div>
            <Row label="Start" value={fmt(event.outbound_start)} />
            <Row label="End"   value={fmt(event.outbound_end)} />
            {event.last_outbound_at && <Row label="Last pushed" value={fmt(event.last_outbound_at)} />}
          </div>

          {event.timezone    && <Row label="Timezone"   value={event.timezone} />}
          {event.location    && <Row label="Location"   value={event.location} />}
          {event.description && <Row label="Description" value={event.description} />}
          {event.recurrence_rule && <Row label="Recurrence" value={event.recurrence_rule} mono />}
          <Row label="Provider" value={event.provider} />
          <Row label="Calendar" value={event.account_email} />

          {event.attendees?.length > 0 && (
            <div>
              <div style={{ fontWeight: 500, marginBottom: 6, color: 'var(--fg-secondary)' }}>Attendees</div>
              {event.attendees.map((a, i) => (
                <div key={i} style={{ display: 'flex', gap: 8, alignItems: 'center', padding: '4px 0', borderBottom: '1px solid var(--separator)' }}>
                  <span>{a.name || a.email}</span>
                  {a.is_organizer && <span style={{ fontSize: 11, color: 'var(--accent0)', background: 'rgba(0,122,255,0.1)', padding: '1px 6px', borderRadius: 8 }}>organizer</span>}
                  <span style={{ marginLeft: 'auto', fontSize: 11, color: 'var(--fg-tertiary)' }}>{a.response_status}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function fmt(iso) {
  if (!iso) return '—';
  try { return new Date(iso).toLocaleString(); } catch { return iso; }
}

function Row({ label, value, mono }) {
  return (
    <div style={{ display: 'flex', gap: 12, marginBottom: 2 }}>
      <span style={{ width: 110, flexShrink: 0, color: 'var(--fg-secondary)', fontWeight: 500 }}>{label}</span>
      <span style={{ fontFamily: mono ? 'var(--font-mono)' : undefined, fontSize: mono ? 11 : 13 }}>{value}</span>
    </div>
  );
}

function FilterLabel({ children }) {
  return (
    <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 4, color: 'var(--fg-secondary)' }}>
      {children}
    </label>
  );
}

function SectionLabel({ color, children }) {
  return (
    <div style={{
      fontSize: 10, fontWeight: 700, color, textTransform: 'uppercase',
      letterSpacing: '0.07em', marginBottom: 6,
    }}>
      {children}
    </div>
  );
}

export default function Events({ tenantId }) {
  const [accounts, setAccounts]             = useState([]);
  const [selectedAccount, setSelectedAccount] = useState('');
  const [events, setEvents]                 = useState([]);
  const [loading, setLoading]               = useState(false);
  const [selectedEvent, setSelectedEvent]   = useState(null);

  // Tenant / inbound start-time filter.
  // Default: yesterday → today+90 days so events near timezone boundaries and
  // slightly-past events are always visible without manual adjustment.
  const [from, setFrom] = useState(() => {
    const d = new Date(); d.setDate(d.getDate() - 1);
    return d.toISOString().split('T')[0];
  });
  const [to, setTo] = useState(() => {
    const d = new Date(); d.setDate(d.getDate() + 90);
    return d.toISOString().split('T')[0];
  });

  // Provider / outbound start-time filter (separate range)
  const [provFrom, setProvFrom] = useState('');
  const [provTo, setProvTo]     = useState('');

  // Title search
  const [titleSearch, setTitleSearch] = useState('');

  // Sync state filter
  const [syncStateFilter, setSyncStateFilter] = useState('');

  useEffect(() => {
    if (!tenantId) return;
    fetch(`${API_BASE}/v1/tenants/${tenantId}/accounts`)
      .then(r => r.json())
      .then(data => {
        const list = Array.isArray(data) ? data : [];
        setAccounts(list);
        if (list.length > 0) setSelectedAccount(list[0].id);
      })
      .catch(() => {});
  }, [tenantId]);

  const loadEvents = useCallback(() => {
    if (!selectedAccount) return;
    setLoading(true);

    const params = new URLSearchParams({ account_id: selectedAccount });
    if (from)        params.set('from',      new Date(from).toISOString());
    if (to)          params.set('to',        new Date(to + 'T23:59:59').toISOString());
    if (provFrom)    params.set('prov_from', new Date(provFrom).toISOString());
    if (provTo)      params.set('prov_to',   new Date(provTo + 'T23:59:59').toISOString());
    if (titleSearch)      params.set('title',      titleSearch.trim());
    if (syncStateFilter)  params.set('sync_state', syncStateFilter);

    fetch(`${API_BASE}/v1/events?${params}`)
      .then(r => r.json())
      .then(data => { setEvents(Array.isArray(data) ? data : []); setLoading(false); })
      .catch(() => setLoading(false));
  }, [selectedAccount, from, to, provFrom, provTo, titleSearch, syncStateFilter]);

  useEffect(() => { loadEvents(); }, [loadEvents]);

  const fetchEventDetail = async (id) => {
    const res = await fetch(`${API_BASE}/v1/events/${id}`);
    const data = await res.json();
    setSelectedEvent(data);
  };

  const conflictCount = events.filter(e => e.sync_state === 'conflict').length;

  return (
    <div>
      <div className="section-title">Calendar Events</div>
      <div className="section-subtitle">Synced events across all connected calendars for this tenant</div>

      {/* ── Filters ─────────────────────────────────────────────────── */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 12, marginBottom: 20 }}>

        {/* Row 1: account + title */}
        <div style={{ display: 'flex', gap: 12, alignItems: 'flex-end', flexWrap: 'wrap' }}>
          <div>
            <FilterLabel>Account</FilterLabel>
            <select className="mac-input" style={{ minWidth: 220 }} value={selectedAccount} onChange={e => setSelectedAccount(e.target.value)}>
              {accounts.map(a => <option key={a.id} value={a.id}>{a.email} ({a.provider})</option>)}
            </select>
          </div>
          <div style={{ flexGrow: 1, minWidth: 200 }}>
            <FilterLabel>Event Title</FilterLabel>
            <input
              type="text"
              className="mac-input"
              style={{ width: '100%' }}
              placeholder="Search by title…"
              value={titleSearch}
              onChange={e => setTitleSearch(e.target.value)}
              onKeyDown={e => e.key === 'Enter' && loadEvents()}
            />
          </div>
        </div>

        {/* Row 2: sync state filter */}
        <div style={{ display: 'flex', gap: 6, alignItems: 'center', flexWrap: 'wrap' }}>
          <span style={{ fontSize: 11, fontWeight: 600, color: 'var(--fg-tertiary)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>Sync State</span>
          {[
            { value: '',                 label: 'All' },
            { value: 'synced',           label: 'Synced' },
            { value: 'pending_inbound',  label: 'Pending ↓' },
            { value: 'pending_outbound', label: 'Pending ↑' },
            { value: 'conflict',         label: 'Conflict' },
          ].map(opt => (
            <button key={opt.value} onClick={() => setSyncStateFilter(opt.value)} style={{
              fontSize: 11, fontWeight: syncStateFilter === opt.value ? 600 : 400,
              padding: '3px 10px', borderRadius: 7,
              border: syncStateFilter === opt.value ? '1px solid var(--accent)' : '1px solid var(--border)',
              background: syncStateFilter === opt.value ? 'var(--accent-bg)' : 'transparent',
              color: syncStateFilter === opt.value ? 'var(--accent)' : 'var(--fg-secondary)',
              cursor: 'pointer',
            }}>{opt.label}</button>
          ))}
        </div>

        {/* Row 3: tenant start-time range */}
        <div style={{
          display: 'flex', gap: 10, alignItems: 'flex-end', flexWrap: 'wrap',
          background: 'rgba(66,133,244,0.05)', borderRadius: 8, padding: '10px 12px',
          border: '1px solid rgba(66,133,244,0.15)',
        }}>
          <SectionLabel color="#4285F4">Tenant Start Time</SectionLabel>
          <div style={{ display: 'flex', gap: 10, alignItems: 'flex-end', flexWrap: 'wrap', width: '100%' }}>
            <div>
              <FilterLabel>From</FilterLabel>
              <input type="date" className="mac-input" value={from} onChange={e => setFrom(e.target.value)} />
            </div>
            <div>
              <FilterLabel>To</FilterLabel>
              <input type="date" className="mac-input" value={to} onChange={e => setTo(e.target.value)} />
            </div>
          </div>
        </div>

        {/* Row 3: provider start-time range */}
        <div style={{
          display: 'flex', gap: 10, alignItems: 'flex-end', flexWrap: 'wrap',
          background: 'rgba(251,188,5,0.05)', borderRadius: 8, padding: '10px 12px',
          border: '1px solid rgba(251,188,5,0.2)',
        }}>
          <SectionLabel color="#FBBC05">Provider Start Time</SectionLabel>
          <div style={{ display: 'flex', gap: 10, alignItems: 'flex-end', flexWrap: 'wrap', width: '100%' }}>
            <div>
              <FilterLabel>From</FilterLabel>
              <input type="date" className="mac-input" value={provFrom} onChange={e => setProvFrom(e.target.value)} />
            </div>
            <div>
              <FilterLabel>To</FilterLabel>
              <input type="date" className="mac-input" value={provTo} onChange={e => setProvTo(e.target.value)} />
            </div>
            {(provFrom || provTo) && (
              <button className="mac-btn" style={{ height: 32, fontSize: 12 }} onClick={() => { setProvFrom(''); setProvTo(''); }}>
                Clear
              </button>
            )}
          </div>
        </div>

        <div style={{ display: 'flex', gap: 8 }}>
          <button className="mac-btn mac-btn-primary" onClick={loadEvents} disabled={loading} style={{ height: 32 }}>
            {loading ? 'Loading…' : 'Search'}
          </button>
          <button
            className="mac-btn"
            style={{ height: 32, fontSize: 12 }}
            onClick={() => { setFrom(''); setTo(''); setProvFrom(''); setProvTo(''); setTitleSearch(''); setSyncStateFilter(''); }}
            title="Remove all date filters and show every synced event"
          >
            Show all
          </button>
        </div>
      </div>

      {/* ── Table ───────────────────────────────────────────────────── */}
      <Card title={
        <span>
          {events.length} Events
          {conflictCount > 0 && (
            <span style={{
              marginLeft: 10, padding: '1px 8px', borderRadius: 10, fontSize: 11,
              fontWeight: 700, background: 'rgba(234,67,53,0.15)', color: '#EA4335',
            }}>
              {conflictCount} conflict{conflictCount !== 1 ? 's' : ''}
            </span>
          )}
        </span>
      }>
        {loading ? (
          <div style={{ padding: 32, textAlign: 'center' }}><div className="spinner" /></div>
        ) : (
          <div className="table-container">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Title</th>
                  {/* Inbound columns */}
                  <th style={{ background: 'rgba(66,133,244,0.06)', borderTop: '2px solid rgba(66,133,244,0.3)' }}>
                    <span style={{ color: '#4285F4', fontSize: 11 }}>↓ Inbound</span><br />
                    <span style={{ fontWeight: 400, fontSize: 11 }}>Start</span>
                  </th>
                  <th style={{ background: 'rgba(66,133,244,0.06)', borderTop: '2px solid rgba(66,133,244,0.3)' }}>
                    <span style={{ color: '#4285F4', fontSize: 11 }}>↓ Inbound</span><br />
                    <span style={{ fontWeight: 400, fontSize: 11 }}>End</span>
                  </th>
                  {/* Outbound columns */}
                  <th style={{ background: 'rgba(251,188,5,0.06)', borderTop: '2px solid rgba(251,188,5,0.35)' }}>
                    <span style={{ color: '#FBBC05', fontSize: 11 }}>↑ Outbound</span><br />
                    <span style={{ fontWeight: 400, fontSize: 11 }}>Start</span>
                  </th>
                  <th style={{ background: 'rgba(251,188,5,0.06)', borderTop: '2px solid rgba(251,188,5,0.35)' }}>
                    <span style={{ color: '#FBBC05', fontSize: 11 }}>↑ Outbound</span><br />
                    <span style={{ fontWeight: 400, fontSize: 11 }}>End</span>
                  </th>
                  <th>Provider</th>
                  <th>Sync State</th>
                  <th>Conflict</th>
                </tr>
              </thead>
              <tbody>
                {events.map(ev => (
                  <tr
                    key={ev.id}
                    style={{
                      cursor: 'pointer',
                      background: ev.sync_state === 'conflict' ? 'rgba(234,67,53,0.04)' : undefined,
                    }}
                    onClick={() => fetchEventDetail(ev.id)}
                  >
                    <td style={{ fontWeight: 500, maxWidth: 200, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {ev.title || <span style={{ color: 'var(--fg-tertiary)' }}>(no title)</span>}
                    </td>

                    {/* Inbound start/end */}
                    <td style={{ fontSize: 12, background: 'rgba(66,133,244,0.04)', whiteSpace: 'nowrap' }}>
                      {fmt(ev.inbound_start)}
                    </td>
                    <td style={{ fontSize: 12, background: 'rgba(66,133,244,0.04)', whiteSpace: 'nowrap' }}>
                      {fmt(ev.inbound_end)}
                    </td>

                    {/* Outbound start/end */}
                    <td style={{ fontSize: 12, background: 'rgba(251,188,5,0.04)', whiteSpace: 'nowrap' }}>
                      {fmt(ev.outbound_start)}
                    </td>
                    <td style={{ fontSize: 12, background: 'rgba(251,188,5,0.04)', whiteSpace: 'nowrap' }}>
                      {fmt(ev.outbound_end)}
                    </td>

                    <td>
                      <span style={{
                        padding: '2px 8px', borderRadius: 12, fontSize: 11, fontWeight: 500,
                        background: `${providerColor[ev.provider] || '#888'}22`,
                        color: providerColor[ev.provider] || '#888',
                      }}>
                        {ev.provider}
                      </span>
                    </td>

                    <td><SyncStateBadge state={ev.sync_state} /></td>
                    <td><ConflictBadge syncState={ev.sync_state} /></td>
                  </tr>
                ))}
                {events.length === 0 && (
                  <tr>
                    <td colSpan="8" style={{ textAlign: 'center', padding: 32, color: 'var(--fg-secondary)' }}>
                      No events found. Adjust filters or connect a calendar to start syncing.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      {selectedEvent && <EventDetailModal event={selectedEvent} onClose={() => setSelectedEvent(null)} />}
    </div>
  );
}
