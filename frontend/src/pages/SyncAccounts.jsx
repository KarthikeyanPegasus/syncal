import { useAuth } from '../auth/AuthContext';
import React, { useState, useEffect, useCallback } from 'react';
import StatusIndicator from '../components/StatusIndicator';
import { Icon } from '../components/Icons';
import { ProviderLogo } from '../components/ProviderLogos';

const API_BASE = import.meta.env.VITE_API_BASE || '';

/* ─── Direction pills ──────────────────────────────────────────── */
const DIRECTIONS = [
  { id: 'inbound',  label: 'Inbound',  icon: '↙', color: '#007AFF', bg: 'rgba(0,122,255,0.10)'   },
  { id: 'outbound', label: 'Outbound', icon: '↗', color: '#34C759', bg: 'rgba(52,199,89,0.10)'   },
  { id: 'both',     label: 'Both',     icon: '↕', color: '#AF52DE', bg: 'rgba(175,82,222,0.10)'  },
  { id: 'none',     label: 'None',     icon: '—', color: '#8E8E93', bg: 'rgba(142,142,147,0.10)' },
];

function DirectionPills({ calendarId, current, onSaved }) {
  const { authFetch } = useAuth();
  const [saving, setSaving] = useState(null);
  const pick = async (dir) => {
    if (dir === current || saving) return;
    setSaving(dir);
    try {
      await authFetch(`${API_BASE}/v1/calendars/${calendarId}/direction`, {
        method: 'PATCH', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ sync_direction: dir }),
      });
      onSaved(calendarId, dir);
    } finally { setSaving(null); }
  };
  return (
    <div style={{ display: 'flex', gap: 3, marginTop: 4 }}>
      {DIRECTIONS.map(({ id, label, icon, color, bg }) => {
        const active = current === id;
        return (
          <button key={id} onClick={() => pick(id)} disabled={!!saving} title={label}
            style={{
              padding: '1px 7px', borderRadius: 9, fontSize: 10, fontWeight: active ? 600 : 400,
              border: active ? `1px solid ${color}50` : '1px solid var(--border)',
              background: active ? bg : 'transparent',
              color: active ? color : 'var(--fg-tertiary)',
              cursor: saving ? 'wait' : 'pointer', transition: 'all 0.1s',
            }}>
            {saving === id ? '…' : `${icon} ${label}`}
          </button>
        );
      })}
    </div>
  );
}

/* ─── Strategy badge (clickable) ──────────────────────────────── */
const STRATEGY_META = {
  fcfs:        { label: 'FCFS',         long: 'First Come First Serve', color: '#007AFF', bg: 'rgba(0,122,255,0.09)'  },
  round_robin: { label: 'Round Robin',  long: 'Round Robin',            color: '#FF9500', bg: 'rgba(255,149,0,0.09)'  },
};

function StrategyBadge({ accountId, current, onChange }) {
  const { authFetch } = useAuth();
  const [saving, setSaving] = useState(false);
  const next = current === 'fcfs' ? 'round_robin' : 'fcfs';
  const m = STRATEGY_META[current] || STRATEGY_META.fcfs;
  const toggle = async () => {
    if (saving) return;
    setSaving(true);
    try {
      await authFetch(`${API_BASE}/v1/accounts/${accountId}/sync-strategy`, {
        method: 'PATCH', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ sync_strategy: next }),
      });
      onChange(accountId, next);
    } finally { setSaving(false); }
  };
  return (
    <button onClick={toggle} disabled={saving} title={`Strategy: ${m.long}. Click to switch to ${STRATEGY_META[next].long}`}
      style={{
        padding: '2px 8px', borderRadius: 10, fontSize: 11, fontWeight: 600,
        border: `1px solid ${m.color}40`, background: m.bg, color: m.color,
        cursor: saving ? 'wait' : 'pointer', transition: 'all 0.12s',
      }}>
      {saving ? '…' : m.label}
    </button>
  );
}

/* ─── Events modal ─────────────────────────────────────────────── */
const PAGE_SIZES = [25, 50, 100];

const SYNC_STATE_STYLE = {
  synced:           { bg: 'rgba(52,199,89,0.10)',   color: '#34C759', label: 'Synced'    },
  conflict:         { bg: 'rgba(255,59,48,0.10)',   color: '#FF3B30', label: 'Conflict'  },
  pending_inbound:  { bg: 'rgba(0,122,255,0.10)',   color: '#007AFF', label: 'Pending ↓' },
  pending_outbound: { bg: 'rgba(255,149,0,0.10)',   color: '#FF9500', label: 'Pending ↑' },
};

function SyncStateBadge({ state }) {
  const s = SYNC_STATE_STYLE[state] || { bg: 'rgba(142,142,147,0.10)', color: '#8E8E93', label: state || '—' };
  return (
    <span style={{
      display: 'inline-flex', alignItems: 'center',
      padding: '2px 7px', borderRadius: 10, fontSize: 10, fontWeight: 600,
      background: s.bg, color: s.color, whiteSpace: 'nowrap',
    }}>{s.label}</span>
  );
}

const SYNC_STATE_FILTERS = [
  { value: '',                 label: 'All'       },
  { value: 'synced',           label: 'Synced'    },
  { value: 'pending_inbound',  label: 'Pending ↓' },
  { value: 'pending_outbound', label: 'Pending ↑' },
  { value: 'conflict',         label: 'Conflict'  },
];

const EVENT_WINDOWS = [
  { label: 'Today',
    from: () => { const d = new Date(); d.setHours(0,0,0,0); return d.toISOString(); },
    to:   () => { const d = new Date(); d.setHours(23,59,59,999); return d.toISOString(); } },
  { label: 'This week',
    from: () => { const d = new Date(); d.setDate(d.getDate() - d.getDay()); d.setHours(0,0,0,0); return d.toISOString(); },
    to:   () => { const d = new Date(); d.setDate(d.getDate() + (6 - d.getDay())); d.setHours(23,59,59,999); return d.toISOString(); } },
  { label: 'This month',
    from: () => { const d = new Date(); d.setDate(1); d.setHours(0,0,0,0); return d.toISOString(); },
    to:   () => { const d = new Date(); d.setMonth(d.getMonth()+1,0); d.setHours(23,59,59,999); return d.toISOString(); } },
  { label: 'All synced', from: () => null, to: () => null },
  { label: 'Custom', from: () => null, to: () => null },
];

const thS = {
  padding: '8px 12px', textAlign: 'left', fontSize: 10, fontWeight: 700,
  letterSpacing: '0.05em', textTransform: 'uppercase', color: 'var(--fg-tertiary)',
  borderBottom: '1px solid var(--separator)', whiteSpace: 'nowrap',
  position: 'sticky', top: 0, background: 'var(--surface-secondary)', zIndex: 1,
};
const tdS = { padding: '8px 12px', fontSize: 11, verticalAlign: 'middle' };

const SYNC_STATUS_META = {
  in_sync:         { label: 'In sync',        color: '#34C759', bg: 'rgba(52,199,89,0.10)'    },
  conflict:        { label: 'Conflict',        color: '#FF3B30', bg: 'rgba(255,59,48,0.10)'    },
  not_in_provider: { label: 'Not at provider', color: '#FF9500', bg: 'rgba(255,149,0,0.10)'   },
  local_only:      { label: 'Pending push',    color: '#007AFF', bg: 'rgba(0,122,255,0.10)'   },
  '':              { label: '—',               color: 'var(--fg-tertiary)', bg: 'transparent' },
};

function fmtTs(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  return d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

const CUSTOM_IDX  = EVENT_WINDOWS.length - 1; // index of "Custom"
const ALL_IDX     = EVENT_WINDOWS.length - 2; // index of "All synced"

function isoDateToLocal(iso) {
  // Convert an ISO 8601 string to YYYY-MM-DD for <input type="date">
  if (!iso) return '';
  return iso.slice(0, 10);
}

function EventsModal({ calendar, tenantId, onClose }) {
  const { authFetch } = useAuth();
  const [events,       setEvents]       = useState([]);
  const [total,        setTotal]        = useState(0);
  const [pages,        setPages]        = useState(1);
  const [loading,      setLoading]      = useState(true);
  const [compareOn,    setCompareOn]    = useState(false);
  const [comparing,    setComparing]    = useState(false);
  const [compareError, setCompareError] = useState('');
  const [detail,       setDetail]       = useState(null);
  const [windowIdx,       setWindowIdx]       = useState(ALL_IDX);
  const [page,            setPage]            = useState(0);
  const [pageSize,        setPageSize]        = useState(50);
  const [syncStateFilter, setSyncStateFilter] = useState('');
  // Custom date range (YYYY-MM-DD strings for <input type="date">)
  const today = new Date().toISOString().slice(0, 10);
  const [customFrom, setCustomFrom] = useState(today);
  const [customTo,   setCustomTo]   = useState(today);

  // Derive from/to for the current window selection
  const resolveWindow = () => {
    if (windowIdx === CUSTOM_IDX) {
      return {
        from: customFrom ? `${customFrom}T00:00:00Z` : null,
        to:   customTo   ? `${customTo}T23:59:59Z`   : null,
      };
    }
    const w = EVENT_WINDOWS[windowIdx];
    return { from: w.from(), to: w.to() };
  };

  const hasTimeWindow = () => {
    const { from, to } = resolveWindow();
    return !!(from || to);
  };

  useEffect(() => {
    setLoading(true);
    setCompareError('');
    const { from, to } = resolveWindow();
    const params = new URLSearchParams();
    if (from) params.set('from', from);
    if (to)   params.set('to',   to);
    params.set('page',      String(page));
    params.set('page_size', String(pageSize));
    if (syncStateFilter) params.set('sync_state', syncStateFilter);
    if (compareOn && tenantId && hasTimeWindow()) {
      params.set('compare',   'true');
      params.set('tenant_id', tenantId);
      setComparing(true);
    }
    const url = `${API_BASE}/v1/system/calendars/${calendar.id}/events?` + params.toString();
    authFetch(url)
      .then(r => r.json())
      .then(data => {
        setEvents(Array.isArray(data) ? data : (data.events || []));
        setTotal(data.total    ?? 0);
        setPages(data.pages    ?? 1);
        if (data.compare_error) setCompareError(data.compare_error);
        setLoading(false);
        setComparing(false);
      })
      .catch(() => { setLoading(false); setComparing(false); });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [calendar.id, tenantId, windowIdx, customFrom, customTo, page, pageSize, compareOn, syncStateFilter]);

  const conflictCount = events.filter(e => e.sync_status === 'conflict').length;
  const canCompare    = hasTimeWindow();
  const totalPages    = pages || 1;

  // Reset page when any filter changes (window / dates / page-size)
  const changeWindow = (i) => { setWindowIdx(i); setPage(0); };
  const changePageSize = (ps) => { setPageSize(ps); setPage(0); };
  const changeSyncState = (v) => { setSyncStateFilter(v); setPage(0); };

  return (
    /* Full-screen overlay */
    <div style={{ position: 'fixed', inset: 0, zIndex: 1000, display: 'flex', flexDirection: 'column', background: 'var(--surface)' }}>

      {/* ── Row 1: title + close ── */}
      <div style={{
        display: 'flex', alignItems: 'center', justifyContent: 'space-between',
        padding: '10px 20px', borderBottom: '1px solid var(--separator)',
        background: 'var(--surface-secondary)', flexShrink: 0,
      }}>
        <div>
          <span style={{ fontSize: 14, fontWeight: 600, color: 'var(--fg)' }}>{calendar.name}</span>
          <span style={{ marginLeft: 8, fontSize: 12, color: 'var(--fg-tertiary)' }}>synced events</span>
        </div>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          {/* conflict badge — always visible */}
          {conflictCount > 0 && (
            <span style={{ fontSize: 11, fontWeight: 700, padding: '2px 9px', borderRadius: 8,
              background: 'rgba(255,59,48,0.10)', color: '#FF3B30', border: '1px solid rgba(255,59,48,0.2)' }}>
              {conflictCount} conflict{conflictCount !== 1 ? 's' : ''}
            </span>
          )}
          <span style={{ fontSize: 11, color: 'var(--fg-tertiary)', whiteSpace: 'nowrap' }}>
            {total.toLocaleString()} total
          </span>
          <button onClick={onClose} style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--fg-secondary)', padding: 4 }}>
            <Icon.X size={16} />
          </button>
        </div>
      </div>

      {/* ── Row 2: filters + pagination ── */}
      <div style={{
        display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap',
        padding: '8px 20px', borderBottom: '1px solid var(--separator)',
        background: 'var(--surface-secondary)', flexShrink: 0,
      }}>
        {/* window presets */}
        <div style={{ display: 'flex', gap: 3, alignItems: 'center' }}>
          <span style={{ fontSize: 10, fontWeight: 600, color: 'var(--fg-tertiary)', textTransform: 'uppercase', letterSpacing: '0.05em', marginRight: 4 }}>Window</span>
          {EVENT_WINDOWS.map((w, i) => (
            <button key={i} onClick={() => changeWindow(i)} style={{
              fontSize: 11, fontWeight: windowIdx === i ? 600 : 400,
              padding: '3px 9px', borderRadius: 7,
              border: windowIdx === i ? '1px solid var(--accent)' : '1px solid var(--border)',
              background: windowIdx === i ? 'var(--accent-bg)' : 'transparent',
              color: windowIdx === i ? 'var(--accent)' : 'var(--fg-secondary)',
              cursor: 'pointer',
            }}>{w.label}</button>
          ))}
        </div>

        {/* custom date range inputs */}
        {windowIdx === CUSTOM_IDX && (
          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>From</span>
            <input type="date" value={customFrom} onChange={e => { setCustomFrom(e.target.value); setPage(0); }}
              style={{ fontSize: 11, padding: '3px 7px', borderRadius: 7, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--fg)', cursor: 'pointer' }} />
            <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>To</span>
            <input type="date" value={customTo} onChange={e => { setCustomTo(e.target.value); setPage(0); }}
              min={customFrom}
              style={{ fontSize: 11, padding: '3px 7px', borderRadius: 7, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--fg)', cursor: 'pointer' }} />
          </div>
        )}

        <div style={{ width: 1, height: 20, background: 'var(--separator)', margin: '0 2px' }} />

        {/* sync state filter */}
        <div style={{ display: 'flex', gap: 3, alignItems: 'center' }}>
          <span style={{ fontSize: 10, fontWeight: 600, color: 'var(--fg-tertiary)', textTransform: 'uppercase', letterSpacing: '0.05em', marginRight: 4 }}>State</span>
          {SYNC_STATE_FILTERS.map(opt => (
            <button key={opt.value} onClick={() => changeSyncState(opt.value)} style={{
              fontSize: 11, fontWeight: syncStateFilter === opt.value ? 600 : 400,
              padding: '3px 9px', borderRadius: 7,
              border: syncStateFilter === opt.value ? '1px solid var(--accent)' : '1px solid var(--border)',
              background: syncStateFilter === opt.value ? 'var(--accent-bg)' : 'transparent',
              color: syncStateFilter === opt.value ? 'var(--accent)' : 'var(--fg-secondary)',
              cursor: 'pointer',
            }}>{opt.label}</button>
          ))}
        </div>

        <div style={{ width: 1, height: 20, background: 'var(--separator)', margin: '0 2px' }} />

        {/* compare toggle */}
        <button
          onClick={() => { setCompareOn(v => !v); setPage(0); }}
          title={!canCompare ? 'Select a time window to enable provider comparison' : ''}
          disabled={!canCompare}
          style={{
            fontSize: 11, fontWeight: 600, padding: '3px 11px', borderRadius: 7,
            border: compareOn ? '1px solid #34C759' : '1px solid var(--border)',
            background: compareOn ? 'rgba(52,199,89,0.10)' : 'transparent',
            color: compareOn ? '#34C759' : 'var(--fg-secondary)',
            cursor: canCompare ? 'pointer' : 'not-allowed',
            opacity: canCompare ? 1 : 0.45,
            display: 'inline-flex', alignItems: 'center', gap: 5,
          }}>
          {comparing
            ? <><div className="spinner" style={{ width: 9, height: 9, borderWidth: 1.5 }} /> Fetching inbound…</>
            : <>{compareOn ? '✓ Showing Inbound' : '↓ Show Inbound Times'}</>}
        </button>

        {compareError && <span style={{ fontSize: 11, color: '#FF9500' }}>⚠ {compareError}</span>}

        <div style={{ flex: 1 }} />

        {/* page size */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 5 }}>
          <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>Show</span>
          {PAGE_SIZES.map(ps => (
            <button key={ps} onClick={() => changePageSize(ps)} style={{
              fontSize: 11, fontWeight: pageSize === ps ? 600 : 400,
              padding: '2px 8px', borderRadius: 6,
              border: pageSize === ps ? '1px solid var(--accent)' : '1px solid var(--border)',
              background: pageSize === ps ? 'var(--accent-bg)' : 'transparent',
              color: pageSize === ps ? 'var(--accent)' : 'var(--fg-secondary)',
              cursor: 'pointer',
            }}>{ps}</button>
          ))}
        </div>

        {/* pagination */}
        <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
          <button
            onClick={() => setPage(p => Math.max(0, p - 1))}
            disabled={page === 0}
            style={{ fontSize: 11, padding: '2px 8px', borderRadius: 6, border: '1px solid var(--border)', background: 'transparent', color: page === 0 ? 'var(--fg-tertiary)' : 'var(--fg-secondary)', cursor: page === 0 ? 'default' : 'pointer', opacity: page === 0 ? 0.4 : 1 }}>
            ‹ Prev
          </button>
          <span style={{ fontSize: 11, color: 'var(--fg-secondary)', minWidth: 72, textAlign: 'center', fontVariantNumeric: 'tabular-nums' }}>
            {total === 0 ? '0' : `${page * pageSize + 1}–${Math.min((page + 1) * pageSize, total)}`} of {total.toLocaleString()}
          </span>
          <button
            onClick={() => setPage(p => Math.min(totalPages - 1, p + 1))}
            disabled={page >= totalPages - 1}
            style={{ fontSize: 11, padding: '2px 8px', borderRadius: 6, border: '1px solid var(--border)', background: 'transparent', color: page >= totalPages - 1 ? 'var(--fg-tertiary)' : 'var(--fg-secondary)', cursor: page >= totalPages - 1 ? 'default' : 'pointer', opacity: page >= totalPages - 1 ? 0.4 : 1 }}>
            Next ›
          </button>
        </div>
      </div>

      {/* ── Table ── */}
      <div style={{ flex: 1, overflow: 'auto' }}>
        {loading ? (
          <div style={{ padding: 60, textAlign: 'center' }}><div className="spinner" style={{ margin: '0 auto' }} /></div>
        ) : events.length === 0 ? (
          <div style={{ padding: 60, textAlign: 'center' }}>
            <p style={{ fontSize: 14, color: 'var(--fg-secondary)', margin: '0 0 8px', fontWeight: 500 }}>No events in the local DB for this calendar</p>
            <p style={{ fontSize: 12, color: 'var(--fg-tertiary)', margin: 0 }}>
              Events appear after a successful inbound sync or once an outbound job completes.
            </p>
          </div>
        ) : (
          <table style={{ width: '100%', borderCollapse: 'collapse', tableLayout: 'fixed', fontSize: 12 }}>
            <colgroup>
              <col style={{ width: '18%' }} />
              <col style={{ width: 90 }} />
              <col style={{ width: '11%' }} />
              <col style={{ width: '11%' }} />
              <col style={{ width: '11%' }} />
              <col style={{ width: '11%' }} />
              <col style={{ width: 76 }} />
              <col style={{ width: 100 }} />
            </colgroup>
            <thead>
              <tr style={{ background: 'var(--surface-secondary)' }}>
                <th style={thS}>Title</th>
                <th style={{ ...thS, textAlign: 'center' }}>Sync State</th>
                <th style={{ ...thS, borderLeft: '2px solid rgba(142,142,147,0.25)' }}>SynCal Start</th>
                <th style={{ ...thS, borderLeft: '1px solid var(--separator)' }}>SynCal End</th>
                <th style={{ ...thS, borderLeft: '2px solid rgba(0,122,255,0.25)' }}>
                  <span style={{ color: '#007AFF' }}>↓</span> Provider Start
                </th>
                <th style={{ ...thS, borderLeft: '1px solid var(--separator)' }}>
                  <span style={{ color: '#007AFF' }}>↓</span> Provider End
                </th>
                <th style={{ ...thS, textAlign: 'center' }}>Status</th>
                <th style={{ ...thS, textAlign: 'center' }}>Conflict</th>
              </tr>
            </thead>
            <tbody>
              {events.map(ev => {
                const isConflict = ev.sync_status === 'conflict';
                const sm = SYNC_STATUS_META[ev.sync_status] || SYNC_STATUS_META[''];
                return (
                  <tr key={ev.id}
                    onClick={() => setDetail(ev)}
                    style={{
                      cursor: 'pointer',
                      background: isConflict ? 'rgba(255,59,48,0.04)' : 'transparent',
                      borderBottom: '1px solid var(--separator)',
                    }}
                    onMouseEnter={e => e.currentTarget.style.background = isConflict ? 'rgba(255,59,48,0.08)' : 'var(--surface-secondary)'}
                    onMouseLeave={e => e.currentTarget.style.background = isConflict ? 'rgba(255,59,48,0.04)' : 'transparent'}
                  >
                    {/* title */}
                    <td style={{ ...tdS, fontWeight: 500 }}>
                      <div style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        {ev.title || <span style={{ color: 'var(--fg-tertiary)' }}>(No title)</span>}
                      </div>
                      {ev.location && <div style={{ fontSize: 10, color: 'var(--fg-tertiary)', marginTop: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>📍 {ev.location}</div>}
                    </td>

                    {/* sync state */}
                    <td style={{ ...tdS, textAlign: 'center' }}>
                      <SyncStateBadge state={ev.sync_state} />
                    </td>

                    {/* SynCal local DB value — only set for events the tenant originated */}
                    <td style={{ ...tdS, borderLeft: '2px solid rgba(142,142,147,0.25)', color: isConflict ? '#FF3B30' : 'var(--fg-secondary)', fontVariantNumeric: 'tabular-nums' }}>
                      {ev.tenant_start ? fmtTs(ev.tenant_start) : <span style={{ color: 'var(--fg-tertiary)' }}>—</span>}
                    </td>
                    <td style={{ ...tdS, borderLeft: '1px solid var(--separator)', color: isConflict ? '#FF3B30' : 'var(--fg-secondary)', fontVariantNumeric: 'tabular-nums' }}>
                      {ev.tenant_end ? fmtTs(ev.tenant_end) : <span style={{ color: 'var(--fg-tertiary)' }}>—</span>}
                    </td>

                    {/* Live provider value — populated only when compare fetch ran */}
                    <td style={{ ...tdS, borderLeft: '2px solid rgba(0,122,255,0.25)', color: isConflict ? '#FF9500' : 'var(--fg-secondary)', fontVariantNumeric: 'tabular-nums' }}>
                      {ev.provider_start ? fmtTs(ev.provider_start) : <span style={{ color: 'var(--fg-tertiary)' }}>—</span>}
                    </td>
                    <td style={{ ...tdS, borderLeft: '1px solid var(--separator)', color: isConflict ? '#FF9500' : 'var(--fg-secondary)', fontVariantNumeric: 'tabular-nums' }}>
                      {ev.provider_end ? fmtTs(ev.provider_end) : <span style={{ color: 'var(--fg-tertiary)' }}>—</span>}
                    </td>

                    {/* event status */}
                    <td style={{ ...tdS, textAlign: 'center' }}>
                      <span style={{
                        fontSize: 10, fontWeight: 600, padding: '1px 6px', borderRadius: 5,
                        background: ev.status === 'confirmed' ? 'rgba(52,199,89,0.10)' : ev.status === 'cancelled' ? 'rgba(255,59,48,0.10)' : 'rgba(255,149,0,0.10)',
                        color:      ev.status === 'confirmed' ? '#34C759' : ev.status === 'cancelled' ? '#FF3B30' : '#FF9500',
                      }}>{ev.status || 'confirmed'}</span>
                    </td>

                    {/* conflict — always visible, enriched with sync detail when comparing */}
                    <td style={{ ...tdS, textAlign: 'center' }}>
                      {isConflict || ev.sync_status ? (
                        <span style={{ fontSize: 10, fontWeight: 700, padding: '1px 7px', borderRadius: 5, background: sm.bg, color: sm.color }}>
                          {compareOn ? sm.label : (isConflict ? '⚠ conflict' : '—')}
                        </span>
                      ) : (
                        <span style={{ color: 'var(--fg-tertiary)', fontSize: 11 }}>—</span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>

      {/* ── Event detail side-panel ── */}
      {detail && (
        <div style={{ position: 'fixed', inset: 0, zIndex: 1010, display: 'flex', justifyContent: 'flex-end' }}
             onClick={() => setDetail(null)}>
          <div style={{ width: 380, height: '100%', background: 'var(--surface)', borderLeft: '1px solid var(--separator)',
                        overflowY: 'auto', padding: 24, display: 'flex', flexDirection: 'column', gap: 14 }}
               onClick={e => e.stopPropagation()}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start' }}>
              <span style={{ fontSize: 15, fontWeight: 600, lineHeight: 1.3, flex: 1 }}>{detail.title || '(No title)'}</span>
              <button style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--fg-secondary)', padding: 2, marginLeft: 8 }} onClick={() => setDetail(null)}><Icon.X size={15} /></button>
            </div>

            {/* SynCal local DB value */}
            <div style={{ background: 'var(--surface-secondary)', border: '1px solid var(--separator)', borderRadius: 10, padding: '12px 14px' }}>
              <div style={{ fontSize: 10, fontWeight: 700, color: 'var(--fg-secondary)', textTransform: 'uppercase', letterSpacing: '0.05em', marginBottom: 8 }}>SynCal (local DB)</div>
              {[['Start', detail.tenant_start || detail.start], ['End', detail.tenant_end || detail.end]].map(([l, v]) => (
                <div key={l} style={{ display: 'flex', gap: 10, fontSize: 12, marginBottom: 4 }}>
                  <span style={{ width: 38, color: 'var(--fg-tertiary)', fontWeight: 500 }}>{l}</span>
                  <span style={{ fontVariantNumeric: 'tabular-nums' }}>{v ? new Date(v).toLocaleString() : '—'}</span>
                </div>
              ))}
            </div>

            {/* Conflict state — always shown when present */}
            {detail.sync_status && detail.sync_status !== '' && (() => {
              const sm = SYNC_STATUS_META[detail.sync_status] || SYNC_STATUS_META[''];
              return (
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span style={{ fontSize: 11, fontWeight: 700, padding: '2px 8px', borderRadius: 6, background: sm.bg, color: sm.color }}>{sm.label}</span>
                  {detail.sync_status === 'conflict' && (
                    <span style={{ fontSize: 11, color: '#FF3B30' }}>Times differ from provider</span>
                  )}
                </div>
              );
            })()}

            {/* Provider live times — only shown when compare is active */}
            {compareOn && (
              <div style={{ background: 'rgba(0,122,255,0.06)', border: '1px solid rgba(0,122,255,0.15)', borderRadius: 10, padding: '12px 14px' }}>
                <div style={{ fontSize: 10, fontWeight: 700, color: '#007AFF', textTransform: 'uppercase', letterSpacing: '0.05em', marginBottom: 8 }}>↓ Provider (live)</div>
                {detail.provider_start || detail.provider_end ? (
                  [['Start', detail.provider_start], ['End', detail.provider_end]].map(([l, v]) => (
                    <div key={l} style={{ display: 'flex', gap: 10, fontSize: 12, marginBottom: 4 }}>
                      <span style={{ width: 38, color: 'var(--fg-tertiary)', fontWeight: 500 }}>{l}</span>
                      <span style={{ fontVariantNumeric: 'tabular-nums' }}>{v ? new Date(v).toLocaleString() : '—'}</span>
                    </div>
                  ))
                ) : (
                  <div style={{ fontSize: 11, color: 'var(--fg-tertiary)', fontStyle: 'italic' }}>
                    Not found in provider for this time window.
                  </div>
                )}
              </div>
            )}

            {/* Extra fields */}
            {[
              ['Timezone',    detail.timezone],
              ['Location',    detail.location],
              ['Description', detail.description],
              ['Recurrence',  detail.recurrence_rule],
              ['Provider ID', detail.provider_event_id],
              ['Updated',     detail.updated_at ? new Date(detail.updated_at).toLocaleString() : null],
            ].filter(([, v]) => v).map(([label, value]) => (
              <div key={label} style={{ display: 'flex', gap: 12, fontSize: 12 }}>
                <span style={{ width: 80, flexShrink: 0, color: 'var(--fg-tertiary)', fontWeight: 500 }}>{label}</span>
                <span style={{ wordBreak: 'break-all' }}>{value}</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

/* ─── Add Calendar modal ───────────────────────────────────────── */
function AddCalendarModal({ account, onClose, onAdded }) {
  const { authFetch } = useAuth();
  const [cals, setCals] = useState([]);
  const [loading, setLoading] = useState(true);
  const [adding, setAdding] = useState(null);
  const [error, setError] = useState('');
  const [pickedDir, setPickedDir] = useState({});

  useEffect(() => {
    authFetch(`${API_BASE}/v1/accounts/${account.id}/calendars/available`)
      .then(async r => {
        const data = await r.json();
        if (!r.ok) throw new Error(data.error || 'Failed to load calendars');
        return data;
      })
      .then(data => { setCals(Array.isArray(data) ? data : []); setLoading(false); })
      .catch(err => { setError(err.message || 'Failed to load calendars'); setLoading(false); });
  }, [account.id]);

  const add = async (cal) => {
    setAdding(cal.id);
    const dir = pickedDir[cal.id] || 'inbound';
    try {
      const res = await authFetch(`${API_BASE}/v1/accounts/${account.id}/calendars`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ provider_calendar_id: cal.id, name: cal.name, sync_direction: dir }),
      });
      const data = await res.json();
      if (res.ok) {
        setCals(prev => prev.map(c => c.id === cal.id ? { ...c, tracked: true } : c));
        onAdded(account.id, { id: data.calendar_id, name: cal.name, sync_direction: dir, is_primary: false, is_read_only: !cal.can_edit, queue_depth: 0 });
      } else { setError(data.error || 'Failed'); }
    } finally { setAdding(null); }
  };

  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.4)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000, backdropFilter: 'blur(4px)' }}>
      <div className="glass-card" style={{ width: 500, maxHeight: '78vh', display: 'flex', flexDirection: 'column', padding: 0, overflow: 'hidden' }}>
        <div style={{ padding: '16px 20px 12px', borderBottom: '1px solid var(--separator)', display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
          <div>
            <h3 style={{ fontSize: 14, fontWeight: 600, margin: 0 }}>Add Calendar</h3>
            <p style={{ fontSize: 11, color: 'var(--fg-tertiary)', margin: '2px 0 0' }}>{account.email}</p>
          </div>
          <button onClick={onClose} style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--fg-secondary)' }}><Icon.X size={15} /></button>
        </div>
        {error && <div style={{ margin: '8px 20px 0', padding: '7px 12px', borderRadius: 7, background: 'rgba(255,59,48,0.08)', border: '1px solid rgba(255,59,48,0.2)', fontSize: 12, color: '#ff3b30' }}>{error}</div>}
        <div style={{ overflowY: 'auto', flex: 1 }}>
          {loading ? (
            <div style={{ padding: 40, textAlign: 'center' }}><div className="spinner" style={{ margin: '0 auto 10px' }} /><span style={{ fontSize: 12, color: 'var(--fg-secondary)' }}>Fetching from provider…</span></div>
          ) : cals.length === 0 ? (
            <div style={{ padding: 40, textAlign: 'center', fontSize: 13, color: 'var(--fg-secondary)' }}>No calendars found.</div>
          ) : cals.map(cal => (
            <div key={cal.id} style={{ padding: '10px 20px', borderBottom: '1px solid var(--separator)', display: 'flex', alignItems: 'flex-start', gap: 12, background: cal.tracked ? 'rgba(52,199,89,0.04)' : 'transparent' }}>
              <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 4 }}>
                  <span style={{ fontSize: 13, fontWeight: 500 }}>{cal.name}</span>
                  {cal.primary && <span style={{ fontSize: 10, padding: '1px 5px', borderRadius: 4, background: 'var(--accent-bg)', color: 'var(--accent)' }}>primary</span>}
                  {!cal.can_edit && <span style={{ fontSize: 10, padding: '1px 5px', borderRadius: 4, background: 'rgba(142,142,147,0.1)', color: 'var(--fg-tertiary)' }}>read-only</span>}
                </div>
                {!cal.tracked && (
                  <div style={{ display: 'flex', gap: 3 }}>
                    {DIRECTIONS.map(({ id, label, icon, color, bg }) => {
                      const active = (pickedDir[cal.id] || 'inbound') === id;
                      return (
                        <button key={id} onClick={() => setPickedDir(d => ({ ...d, [cal.id]: id }))}
                          style={{ padding: '1px 7px', borderRadius: 9, fontSize: 10, fontWeight: active ? 600 : 400, border: active ? `1px solid ${color}50` : '1px solid var(--border)', background: active ? bg : 'transparent', color: active ? color : 'var(--fg-tertiary)', cursor: 'pointer' }}>
                          {icon} {label}
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
              {cal.tracked ? (
                <span style={{ fontSize: 12, color: '#34C759', fontWeight: 500, display: 'flex', alignItems: 'center', gap: 4, flexShrink: 0 }}>
                  <svg width="12" height="12" viewBox="0 0 12 12" fill="none"><path d="M2 6l3 3 5-5" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round"/></svg> Syncing
                </span>
              ) : (
                <button className="mac-btn mac-btn-primary" style={{ fontSize: 11, padding: '3px 12px', height: 24, flexShrink: 0 }} disabled={adding === cal.id} onClick={() => add(cal)}>
                  {adding === cal.id ? 'Adding…' : '+ Add'}
                </button>
              )}
            </div>
          ))}
        </div>
        <div style={{ padding: '10px 20px', borderTop: '1px solid var(--separator)', display: 'flex', justifyContent: 'flex-end' }}>
          <button className="mac-btn" onClick={onClose}>Done</button>
        </div>
      </div>
    </div>
  );
}

/* ─── Copyable Calendar ID chip ───────────────────────────────── */
function CalIdChip({ id }) {
  const [copied, setCopied] = useState(false);
  const copy = (e) => {
    e.stopPropagation();
    navigator.clipboard.writeText(id).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    });
  };
  // show first 8 chars of UUID (before first dash)
  const short = id.split('-')[0];
  return (
    <button
      onClick={copy}
      title={`Calendar ID: ${id}\nClick to copy`}
      style={{
        display: 'inline-flex', alignItems: 'center', gap: 4,
        padding: '1px 6px', borderRadius: 5, cursor: 'pointer',
        border: '1px solid var(--separator)',
        background: copied ? 'rgba(52,199,89,0.10)' : 'var(--surface-secondary)',
        color: copied ? '#34C759' : 'var(--fg-tertiary)',
        fontFamily: 'var(--font-mono)', fontSize: 10, fontWeight: 500,
        transition: 'all 0.15s', flexShrink: 0,
        lineHeight: 1.4,
      }}
    >
      {copied ? (
        <>
          <svg width="9" height="9" viewBox="0 0 9 9" fill="none">
            <path d="M1.5 4.5l2 2 4-4" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round"/>
          </svg>
          copied
        </>
      ) : (
        <>
          <svg width="9" height="9" viewBox="0 0 9 9" fill="none">
            <rect x="3" y="1" width="5" height="6" rx="1" stroke="currentColor" strokeWidth="1"/>
            <rect x="1" y="2.5" width="5" height="6" rx="1" stroke="currentColor" strokeWidth="1" fill="var(--surface-secondary)"/>
          </svg>
          {short}
        </>
      )}
    </button>
  );
}

/* ─── Sync time helpers ────────────────────────────────────────── */
function fmtSyncTime(iso) {
  if (!iso) return null;
  const d = new Date(iso);
  const diffMs = Date.now() - d.getTime();
  const diffMin = Math.floor(diffMs / 60000);
  if (diffMin < 1)  return 'just now';
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24)  return `${diffHr}h ago`;
  const diffDay = Math.floor(diffHr / 24);
  if (diffDay < 7)  return `${diffDay}d ago`;
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

function SyncTimePair({ inbound, outbound }) {
  const inFmt  = fmtSyncTime(inbound);
  const outFmt = fmtSyncTime(outbound);
  if (!inFmt && !outFmt) return <span style={{ color: 'var(--fg-tertiary)', fontSize: 11 }}>—</span>;
  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 5, fontSize: 11 }}>
        <span style={{
          display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
          width: 14, height: 14, borderRadius: 3, fontSize: 9, fontWeight: 700, flexShrink: 0,
          background: inFmt ? 'rgba(0,122,255,0.10)' : 'var(--surface-secondary)',
          color: inFmt ? '#007AFF' : 'var(--fg-tertiary)',
        }}>↙</span>
        <span style={{ color: inFmt ? 'var(--fg)' : 'var(--fg-tertiary)' }}>
          {inFmt || 'never'}
        </span>
        {inbound && (
          <span style={{ color: 'var(--fg-tertiary)', fontSize: 10 }}
                title={new Date(inbound).toLocaleString()}>
            {new Date(inbound).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}
          </span>
        )}
      </div>
      <div style={{ display: 'flex', alignItems: 'center', gap: 5, fontSize: 11 }}>
        <span style={{
          display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
          width: 14, height: 14, borderRadius: 3, fontSize: 9, fontWeight: 700, flexShrink: 0,
          background: outFmt ? 'rgba(52,199,89,0.10)' : 'var(--surface-secondary)',
          color: outFmt ? '#34C759' : 'var(--fg-tertiary)',
        }}>↗</span>
        <span style={{ color: outFmt ? 'var(--fg)' : 'var(--fg-tertiary)' }}>
          {outFmt || 'never'}
        </span>
        {outbound && (
          <span style={{ color: 'var(--fg-tertiary)', fontSize: 10 }}
                title={new Date(outbound).toLocaleString()}>
            {new Date(outbound).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}
          </span>
        )}
      </div>
    </div>
  );
}

/* ─── Search + filter toolbar ──────────────────────────────────── */
const PROVIDER_COLORS = { google: '#4285F4', outlook: '#0078D4', caldav: '#34A853', ical: '#FF9500' };
const PROVIDER_LABELS = { google: 'Google', outlook: 'Outlook', caldav: 'CalDAV', ical: 'iCal' };
const PAGE_SIZE_OPTIONS = [5, 10, 20, 50];

/* ─── Per-account rate-limit mini panel ────────────────────────── */
function AccountRateMini({ buckets }) {
  if (!buckets || buckets.length === 0) return null;

  const concurrency = buckets.find(b => b.algorithm === 'concurrency');
  const rateLimits  = buckets.filter(b => b.algorithm !== 'concurrency');

  return (
    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, marginTop: 5 }}>
      {concurrency && (() => {
        const idle     = concurrency.status === 'idle';
        const used     = concurrency.used ?? 0;
        const limit    = concurrency.limit ?? 0;
        const usedPct  = limit > 0 ? (used / limit) * 100 : 0;
        const danger   = usedPct >= 90;
        const limitStr = limit > 0 ? limit : '∞';
        return (
          <span title={`Concurrency — ${concurrency.dimension}\n${concurrency.resolved_key}\n${used} of ${limitStr} slots in use\nResets: ${concurrency.resets_at || '—'}`}
            style={{
              display: 'inline-flex', alignItems: 'center', gap: 4,
              padding: '1px 7px', borderRadius: 8, fontSize: 10, fontWeight: 600,
              background: idle ? 'rgba(52,199,89,0.10)' : danger ? 'rgba(255,59,48,0.10)' : 'rgba(255,149,0,0.10)',
              color:      idle ? '#34C759'              : danger ? '#FF3B30'              : '#FF9500',
              border:     `1px solid ${idle ? 'rgba(52,199,89,0.25)' : danger ? 'rgba(255,59,48,0.25)' : 'rgba(255,149,0,0.25)'}`,
              whiteSpace: 'nowrap',
            }}>
            {used}/{limitStr} slots
            <span style={{ opacity: 0.65, fontWeight: 400 }}>
              {idle ? `· ${limitStr} free` : '· active'}
            </span>
          </span>
        );
      })()}

      {rateLimits.map((b, i) => {
        const used     = b.used ?? 0;
        const limit    = b.limit ?? 0;
        const usedPct  = limit > 0 ? (used / limit) * 100 : 0;
        const danger   = usedPct >= 90;
        const warn     = usedPct >= 70;
        const idle     = b.status === 'idle';
        const color    = danger ? '#FF3B30' : warn ? '#FF9500' : '#34C759';
        const bg       = danger ? 'rgba(255,59,48,0.10)' : warn ? 'rgba(255,149,0,0.10)' : 'rgba(52,199,89,0.10)';
        const border   = danger ? 'rgba(255,59,48,0.25)' : warn ? 'rgba(255,149,0,0.25)' : 'rgba(52,199,89,0.25)';
        const limitStr = limit > 0 ? limit.toLocaleString() : '∞';
        return (
          <span key={i}
            title={`Rate limit — ${b.dimension}\n${b.resolved_key}\n${used} of ${limitStr} req/min used\nWindow: ${b.window || '—'}\nResets: ${b.resets_at || '—'}`}
            style={{
              display: 'inline-flex', alignItems: 'center', gap: 3,
              padding: '1px 7px', borderRadius: 8, fontSize: 10, fontWeight: 600,
              background: bg, color, border: `1px solid ${border}`, whiteSpace: 'nowrap',
            }}>
            {used}/{limitStr} req/min
            {idle && <span style={{ opacity: 0.6, fontWeight: 400 }}>· free</span>}
          </span>
        );
      })}
    </div>
  );
}

function bucketsForAccount(rateBuckets, email, provider) {
  const localPart = email.split('@')[0].toLowerCase();
  return rateBuckets.filter(b => {
    if (!b.resolved_key || !b.dimension) return false;
    // Only show buckets for this account's provider.
    if (!b.dimension.toLowerCase().startsWith(provider.toLowerCase())) return false;
    // Backend truncates userID to 8 chars in resolved_key (min8 helper).
    // Check prefix overlap in both directions to handle emails longer than 8 chars.
    const m = b.resolved_key.toLowerCase().match(/\|user:([^|]+)/);
    if (!m) return false;
    const slug = m[1];
    return localPart.startsWith(slug) || slug.startsWith(localPart.slice(0, 8));
  });
}

/* ─── Main page ────────────────────────────────────────────────── */
export default function SyncAccounts({
  tenantId,
  live = false,
  liveIntervalMs = 3_000,
  onRefreshing,
  onLastUpdated,
  refreshRef,
}) {
  const { authFetch } = useAuth();
  const [accounts, setAccounts] = useState([]);
  const [loading, setLoading] = useState(true);
  const [syncingId, setSyncingId] = useState(null);
  const [disconnectingId, setDisconnectingId] = useState(null);
  const [confirmDisconnect, setConfirmDisconnect] = useState(null);
  const [collapsed, setCollapsed] = useState(new Set());
  const [addCalModal, setAddCalModal] = useState(null);
  const [eventsModal, setEventsModal] = useState(null);
  const [rateBuckets, setRateBuckets] = useState([]);

  // search / filter / pagination
  const [search, setSearch] = useState('');
  const [providerFilter, setProviderFilter] = useState(new Set());
  const [pageSize, setPageSize] = useState(10);
  const [page, setPage] = useState(0);

  const loadRateBuckets = useCallback(() => {
    if (!tenantId) return;
    authFetch(`${API_BASE}/v1/system/rate-buckets?tenant_id=${tenantId}`)
      .then(r => r.json())
      .then(d => setRateBuckets(Array.isArray(d) ? d : []))
      .catch(() => {});
  }, [tenantId]);

  const load = useCallback(() => {
    if (!tenantId) return;
    setLoading(true);
    onRefreshing?.(true);
    authFetch(`${API_BASE}/v1/tenants/${tenantId}/accounts`)
      .then(r => r.json())
      .then(data => {
        setAccounts(Array.isArray(data) ? data : []);
        setLoading(false);
        onRefreshing?.(false);
        onLastUpdated?.(new Date().toLocaleTimeString());
      })
      .catch(() => { setLoading(false); onRefreshing?.(false); });
  }, [tenantId, onRefreshing, onLastUpdated]);

  const refreshAll = useCallback(() => {
    loadRateBuckets();
    load();
  }, [load, loadRateBuckets]);

  // Wire manual refresh into parent's ref
  useEffect(() => {
    if (refreshRef) refreshRef.current = refreshAll;
  }, [refreshRef, refreshAll]);

  // Initial load
  useEffect(() => { load(); loadRateBuckets(); }, [load, loadRateBuckets]);

  // Live polling — paused while the add-calendar or events modal is open so
  // background refreshes don't interrupt the user or trigger re-renders.
  useEffect(() => {
    if (!live || eventsModal || addCalModal) return;
    // Rate-buckets are cached server-side for 5 s; poll at the same cadence
    // as the accounts list — no need to hit the backend more frequently.
    const t1 = setInterval(loadRateBuckets, liveIntervalMs * 5);
    const t2 = setInterval(load, liveIntervalMs * 5);
    return () => { clearInterval(t1); clearInterval(t2); };
  }, [live, liveIntervalMs, load, loadRateBuckets, eventsModal, addCalModal]);

  // reset page when search or filter changes
  useEffect(() => { setPage(0); }, [search, providerFilter]);

  const forceSync = async (calId) => {
    if (!calId) return;
    setSyncingId(calId);
    await authFetch(`${API_BASE}/v1/calendars/${calId}/force-sync`, { method: 'POST' });
    // Sync is async (Kafka-backed). Wait briefly for the worker to complete
    // before reloading so the "Last Synced" column reflects the new run.
    setTimeout(() => { setSyncingId(null); load(); }, 4000);
  };

  const deleteCalendar = async (calId, accountId) => {
    await authFetch(`${API_BASE}/v1/calendars/${calId}`, { method: 'DELETE' });
    setAccounts(prev => prev.map(a =>
      a.id === accountId ? { ...a, calendars: a.calendars.filter(c => c.id !== calId) } : a
    ));
  };

  const disconnect = async (acct) => {
    setDisconnectingId(acct.id);
    try {
      await authFetch(`${API_BASE}/v1/tenants/${tenantId}/accounts/${acct.id}`, { method: 'DELETE' });
      setAccounts(prev => prev.filter(a => a.id !== acct.id));
    } finally { setDisconnectingId(null); setConfirmDisconnect(null); }
  };

  const handleDirectionSaved = (calId, dir) =>
    setAccounts(prev => prev.map(a => ({
      ...a, calendars: (a.calendars || []).map(c => c.id === calId ? { ...c, sync_direction: dir } : c),
    })));

  const handleStrategyChanged = (accountId, strategy) =>
    setAccounts(prev => prev.map(a => a.id === accountId ? { ...a, sync_strategy: strategy } : a));

  const handleCalendarAdded = (accountId, newCal) =>
    setAccounts(prev => prev.map(a =>
      a.id === accountId ? { ...a, calendars: [...(a.calendars || []), newCal] } : a
    ));

  const toggleCollapse = (id) => setCollapsed(s => {
    const n = new Set(s); n.has(id) ? n.delete(id) : n.add(id); return n;
  });

  const toggleProvider = (p) => setProviderFilter(prev => {
    const next = new Set(prev);
    next.has(p) ? next.delete(p) : next.add(p);
    return next;
  });

  // derived: unique providers present in data
  const availableProviders = [...new Set(accounts.map(a => a.provider))].sort();

  // filtered accounts
  const filtered = accounts.filter(a => {
    const matchSearch = !search || a.email.toLowerCase().includes(search.toLowerCase());
    const matchProvider = providerFilter.size === 0 || providerFilter.has(a.provider);
    return matchSearch && matchProvider;
  });

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const safePage = Math.min(page, totalPages - 1);
  const pagedAccounts = filtered.slice(safePage * pageSize, (safePage + 1) * pageSize);

  if (loading) return <div className="initial-loading"><div className="spinner" />Loading…</div>;

  return (
    <div style={{ height: '100%', display: 'flex', flexDirection: 'column', gap: 10 }}>
      {/* ── page header ── */}
      <div style={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between' }}>
        <div>
          <div className="section-title" style={{ margin: 0 }}>Connected Integrations</div>
          <div className="section-subtitle" style={{ margin: '2px 0 0' }}>Manage actively syncing calendars · queue depth is per calendar</div>
        </div>
        <span style={{ fontSize: 12, color: 'var(--fg-tertiary)' }}>
          {filtered.length !== accounts.length
            ? `${filtered.length} of ${accounts.length} account${accounts.length !== 1 ? 's' : ''}`
            : `${accounts.length} account${accounts.length !== 1 ? 's' : ''}`}
        </span>
      </div>

      {/* ── toolbar: search · provider chips · rows-per-page · pagination ── */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
        {/* search */}
        <div style={{ position: 'relative', flexShrink: 0 }}>
          <svg width="12" height="12" viewBox="0 0 12 12" fill="none"
            style={{ position: 'absolute', left: 8, top: '50%', transform: 'translateY(-50%)', color: 'var(--fg-tertiary)', pointerEvents: 'none' }}>
            <circle cx="5" cy="5" r="3.5" stroke="currentColor" strokeWidth="1.2"/>
            <line x1="8" y1="8" x2="11" y2="11" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round"/>
          </svg>
          <input
            value={search}
            onChange={e => setSearch(e.target.value)}
            placeholder="Search by email…"
            style={{
              paddingLeft: 26, paddingRight: search ? 26 : 10, paddingTop: 5, paddingBottom: 5,
              fontSize: 12, width: 200, borderRadius: 7,
              border: '1px solid var(--border)', background: 'var(--surface)',
              color: 'var(--fg)', outline: 'none',
            }}
          />
          {search && (
            <button onClick={() => setSearch('')}
              style={{ position: 'absolute', right: 6, top: '50%', transform: 'translateY(-50%)', background: 'none', border: 'none', cursor: 'pointer', color: 'var(--fg-tertiary)', display: 'flex', alignItems: 'center', padding: 2 }}>
              <svg width="9" height="9" viewBox="0 0 9 9" fill="none">
                <line x1="1" y1="1" x2="8" y2="8" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"/>
                <line x1="8" y1="1" x2="1" y2="8" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"/>
              </svg>
            </button>
          )}
        </div>

        {/* provider filter chips */}
        {availableProviders.length > 0 && (
          <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
            <span style={{ fontSize: 11, color: 'var(--fg-tertiary)', marginRight: 2, whiteSpace: 'nowrap' }}>Provider:</span>
            {availableProviders.map(p => {
              const active = providerFilter.has(p);
              const color = PROVIDER_COLORS[p] || '#888';
              return (
                <button key={p} onClick={() => toggleProvider(p)}
                  style={{
                    padding: '3px 9px', borderRadius: 10, fontSize: 11, fontWeight: active ? 600 : 400,
                    border: active ? `1px solid ${color}50` : '1px solid var(--border)',
                    background: active ? `${color}14` : 'var(--surface)',
                    color: active ? color : 'var(--fg-secondary)',
                    cursor: 'pointer', transition: 'all 0.1s', whiteSpace: 'nowrap',
                  }}>
                  {PROVIDER_LABELS[p] || p}
                </button>
              );
            })}
            {providerFilter.size > 0 && (
              <button onClick={() => setProviderFilter(new Set())}
                style={{ fontSize: 11, color: 'var(--fg-tertiary)', background: 'none', border: 'none', cursor: 'pointer', padding: '2px 4px', textDecoration: 'underline' }}>
                Clear
              </button>
            )}
          </div>
        )}

        {/* spacer */}
        <div style={{ flex: 1 }} />

        {/* rows per page */}
        <label style={{ display: 'flex', alignItems: 'center', gap: 5, fontSize: 12, color: 'var(--fg-secondary)', whiteSpace: 'nowrap' }}>
          Show
          <select value={pageSize} onChange={e => { setPageSize(Number(e.target.value)); setPage(0); }}
            style={{ fontSize: 12, borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--fg)', padding: '3px 6px', cursor: 'pointer' }}>
            {PAGE_SIZE_OPTIONS.map(n => <option key={n} value={n}>{n}</option>)}
          </select>
          per page
        </label>

        {/* pagination */}
        {filtered.length > 0 && (
          <div style={{ display: 'flex', alignItems: 'center', gap: 4 }}>
            <button className="mac-btn" disabled={safePage === 0}
              onClick={() => setPage(p => Math.max(0, p - 1))}
              style={{ fontSize: 11, padding: '3px 9px', height: 26, display: 'inline-flex', alignItems: 'center', gap: 4 }}>
              <svg width="9" height="9" viewBox="0 0 9 9" fill="none"><path d="M6 1.5L2.5 4.5L6 7.5" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round"/></svg>
              Prev
            </button>
            <span style={{ fontSize: 12, color: 'var(--fg-secondary)', minWidth: 52, textAlign: 'center' }}>
              {safePage + 1} / {totalPages}
            </span>
            <button className="mac-btn" disabled={safePage >= totalPages - 1}
              onClick={() => setPage(p => Math.min(totalPages - 1, p + 1))}
              style={{ fontSize: 11, padding: '3px 9px', height: 26, display: 'inline-flex', alignItems: 'center', gap: 4 }}>
              Next
              <svg width="9" height="9" viewBox="0 0 9 9" fill="none"><path d="M3 1.5L6.5 4.5L3 7.5" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round"/></svg>
            </button>
          </div>
        )}
      </div>

      {/* ── table ── */}
      <div style={{ flex: 1, overflow: 'auto', border: '1px solid var(--border)', borderRadius: 10, background: 'var(--surface)' }}>
        <table className="data-table" style={{ tableLayout: 'fixed', width: '100%' }}>
          <colgroup>
            <col style={{ width: 28 }} />
            <col style={{ width: '26%' }} /> {/* account / cal name */}
            <col style={{ width: 88 }} />   {/* provider */}
            <col style={{ width: 108 }} />  {/* strategy */}
            <col style={{ width: 200 }} />  {/* rate limits */}
            <col style={{ width: 192 }} />  {/* last sync — wide enough for two rows */}
            <col style={{ width: 178 }} />  {/* actions */}
          </colgroup>
          <thead>
            <tr>
              <th />
              <th>Account / Calendar</th>
              <th>Provider</th>
              <th>Strategy</th>
              <th>Rate Limits</th>
              <th>Last Synced</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {pagedAccounts.map(acct => {
              const isCollapsed = collapsed.has(acct.id);
              const cals = acct.calendars || [];
              const color = PROVIDER_COLORS[acct.provider] || '#888';

              // Aggregate last inbound/outbound across all calendars for the account row.
              const acctLastIn  = cals.reduce((best, cal) => {
                const t = cal.last_inbound_sync;
                return (!best || (t && t > best)) ? t : best;
              }, null);
              const acctLastOut = cals.reduce((best, cal) => {
                const t = cal.last_outbound_sync;
                return (!best || (t && t > best)) ? t : best;
              }, null);

              return (
                <React.Fragment key={acct.id}>
                  {/* ── Account row ── */}
                  <tr style={{ background: 'var(--surface-secondary)', borderTop: '2px solid var(--separator)' }}>
                    <td style={{ textAlign: 'center' }}>
                      {cals.length > 0 && (
                        <button onClick={() => toggleCollapse(acct.id)}
                          style={{ background: 'none', border: 'none', cursor: 'pointer', color: 'var(--fg-secondary)', padding: 2 }}>
                          <svg width="11" height="11" viewBox="0 0 11 11" fill="none">
                            <path d={isCollapsed ? 'M2.5 4L5.5 7L8.5 4' : 'M2.5 7L5.5 4L8.5 7'} stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round"/>
                          </svg>
                        </button>
                      )}
                    </td>

                    {/* email */}
                    <td>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                        <span style={{ width: 28, height: 28, borderRadius: 8, flexShrink: 0, background: `${color}18`, border: `1px solid ${color}25`, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                          <ProviderLogo provider={acct.provider} size={15} />
                        </span>
                        <div style={{ minWidth: 0 }}>
                          <div style={{ fontSize: 12, fontWeight: 500, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{acct.email}</div>
                          <StatusIndicator status={acct.status === 'active' ? 'success' : 'error'} label={acct.status} />
                        </div>
                      </div>
                    </td>

                    {/* provider */}
                    <td>
                      <span style={{ padding: '2px 8px', borderRadius: 12, fontSize: 11, fontWeight: 500, background: `${color}18`, color }}>
                        {acct.provider}
                      </span>
                    </td>

                    {/* strategy */}
                    <td>
                      <StrategyBadge accountId={acct.id} current={acct.sync_strategy || 'fcfs'} onChange={handleStrategyChanged} />
                    </td>

                    {/* rate limits */}
                    <td style={{ paddingTop: 6, paddingBottom: 6 }}>
                      <AccountRateMini buckets={bucketsForAccount(rateBuckets, acct.email, acct.provider)} />
                    </td>

                    {/* last sync — aggregate across all calendars */}
                    <td style={{ paddingTop: 6, paddingBottom: 6 }}>
                      <SyncTimePair inbound={acctLastIn} outbound={acctLastOut} />
                    </td>

                    {/* account actions */}
                    <td>
                      <div style={{ display: 'flex', gap: 4 }}>
                        <button className="mac-btn" style={{ fontSize: 11, padding: '2px 8px', height: 22, display: 'inline-flex', alignItems: 'center', gap: 3 }}
                          onClick={() => setAddCalModal(acct)}>
                          <svg width="10" height="10" viewBox="0 0 10 10" fill="none"><path d="M5 1v8M1 5h8" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"/></svg> Calendar
                        </button>
                        <button className="mac-btn mac-btn-danger" style={{ fontSize: 11, padding: '2px 8px', height: 22, display: 'inline-flex', alignItems: 'center', gap: 3 }}
                          disabled={disconnectingId === acct.id} onClick={() => setConfirmDisconnect(acct)}>
                          <Icon.X size={10} /> Disconnect
                        </button>
                      </div>
                    </td>
                  </tr>

                  {/* ── Calendar sub-rows ── */}
                  {!isCollapsed && cals.map((cal, idx) => (
                    <tr key={cal.id} style={{ background: idx % 2 === 0 ? 'transparent' : 'rgba(0,0,0,0.013)' }}>
                      <td />
                      {/* cal name + direction pills */}
                      <td colSpan={2} style={{ paddingTop: 6, paddingBottom: 6 }}>
                        <div style={{ paddingLeft: 18 }}>
                          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                            <span style={{ color: 'var(--fg-tertiary)', fontSize: 11 }}>└</span>
                            <svg width="12" height="12" viewBox="0 0 12 12" fill="none" style={{ color: 'var(--fg-secondary)', flexShrink: 0 }}>
                              <rect x="1" y="1.5" width="10" height="9" rx="1.5" stroke="currentColor" strokeWidth="1.1"/>
                              <line x1="1" y1="4.5" x2="11" y2="4.5" stroke="currentColor" strokeWidth="1.1"/>
                              <line x1="3.5" y1="0.5" x2="3.5" y2="3" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round"/>
                              <line x1="8.5" y1="0.5" x2="8.5" y2="3" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round"/>
                            </svg>
                            <span style={{ fontSize: 12, fontWeight: 500 }}>{cal.name || 'Unnamed'}</span>
                            {cal.is_primary && <span style={{ fontSize: 10, padding: '1px 5px', borderRadius: 4, background: 'var(--accent-bg)', color: 'var(--accent)', fontWeight: 500 }}>primary</span>}
                            {cal.is_read_only && <span style={{ fontSize: 10, padding: '1px 5px', borderRadius: 4, background: 'rgba(142,142,147,0.1)', color: 'var(--fg-tertiary)', fontWeight: 500 }}>read-only</span>}
                            <CalIdChip id={cal.id} />
                            {/* outbound queue depth */}
                            {cal.queue_depth != null && (
                              <span style={{
                                marginLeft: 4, minWidth: 18, height: 16, padding: '0 5px', borderRadius: 8,
                                fontSize: 10, fontWeight: 700, display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
                                background: cal.queue_depth > 0 ? 'rgba(255,149,0,0.12)' : 'rgba(52,199,89,0.10)',
                                color: cal.queue_depth > 0 ? '#FF9500' : '#34C759',
                              }} title={`↑ Outbound queue: ${cal.queue_depth}`}>
                                ↑ {cal.queue_depth}
                              </span>
                            )}
                            {/* inbound queue depth */}
                            {cal.inbound_queue_depth != null && (
                              <span style={{
                                marginLeft: 3, minWidth: 18, height: 16, padding: '0 5px', borderRadius: 8,
                                fontSize: 10, fontWeight: 700, display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
                                background: cal.inbound_queue_depth > 0 ? 'rgba(0,122,255,0.12)' : 'rgba(52,199,89,0.10)',
                                color: cal.inbound_queue_depth > 0 ? '#007AFF' : '#34C759',
                              }} title={`↓ Inbound queue: ${cal.inbound_queue_depth}`}>
                                ↓ {cal.inbound_queue_depth}
                              </span>
                            )}
                          </div>
                          {/* direction pills */}
                          <DirectionPills calendarId={cal.id} current={cal.sync_direction || 'inbound'} onSaved={handleDirectionSaved} />
                        </div>
                      </td>

                      {/* strategy / rate-limits — blank for calendar rows */}
                      <td /><td />

                      {/* last sync — per-direction for this calendar */}
                      <td style={{ paddingTop: 6, paddingBottom: 6 }}>
                        <SyncTimePair
                          inbound={cal.last_inbound_sync}
                          outbound={cal.last_outbound_sync}
                        />
                      </td>

                      {/* calendar actions */}
                      <td>
                        <div style={{ display: 'flex', gap: 4 }}>
                          <button className="mac-btn" style={{ fontSize: 11, padding: '2px 7px', height: 22, display: 'inline-flex', alignItems: 'center', gap: 3 }}
                            disabled={syncingId === cal.id} onClick={() => forceSync(cal.id)}>
                            <Icon.Refresh size={11} /> {syncingId === cal.id ? 'Syncing…' : 'Sync'}
                          </button>
                          <button className="mac-btn" style={{ fontSize: 11, padding: '2px 7px', height: 22, display: 'inline-flex', alignItems: 'center', gap: 3 }}
                            onClick={() => setEventsModal(cal)}>
                            <svg width="11" height="11" viewBox="0 0 11 11" fill="none">
                              <rect x="1" y="1" width="9" height="9" rx="1.2" stroke="currentColor" strokeWidth="1.1"/>
                              <line x1="1" y1="4" x2="10" y2="4" stroke="currentColor" strokeWidth="1.1"/>
                              <line x1="3" y1="0.2" x2="3" y2="2.5" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round"/>
                              <line x1="8" y1="0.2" x2="8" y2="2.5" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round"/>
                            </svg> Events
                          </button>
                          <button className="mac-btn mac-btn-danger" style={{ fontSize: 11, padding: '2px 6px', height: 22, display: 'inline-flex', alignItems: 'center' }}
                            title="Remove calendar" onClick={() => deleteCalendar(cal.id, acct.id)}>
                            <Icon.Trash size={11} />
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))}
                </React.Fragment>
              );
            })}

            {accounts.length === 0 && (
              <tr><td colSpan="7" style={{ textAlign: 'center', padding: '48px 24px' }}>
                <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 8 }}>
                  <svg width="34" height="34" viewBox="0 0 34 34" fill="none" style={{ color: 'var(--fg-tertiary)' }}>
                    <circle cx="17" cy="17" r="14" stroke="currentColor" strokeWidth="1.4"/>
                    <path d="M11 17h12M17 11v12" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"/>
                  </svg>
                  <span style={{ fontSize: 13, color: 'var(--fg-secondary)', fontWeight: 500 }}>No accounts connected</span>
                  <span style={{ fontSize: 12, color: 'var(--fg-tertiary)' }}>Connect a calendar to start syncing.</span>
                </div>
              </td></tr>
            )}
            {accounts.length > 0 && pagedAccounts.length === 0 && (
              <tr><td colSpan="7" style={{ textAlign: 'center', padding: '40px 24px' }}>
                <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 6 }}>
                  <svg width="28" height="28" viewBox="0 0 28 28" fill="none" style={{ color: 'var(--fg-tertiary)' }}>
                    <circle cx="12" cy="12" r="8" stroke="currentColor" strokeWidth="1.4"/>
                    <line x1="18.5" y1="18.5" x2="25" y2="25" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round"/>
                  </svg>
                  <span style={{ fontSize: 13, color: 'var(--fg-secondary)', fontWeight: 500 }}>No accounts match</span>
                  <span style={{ fontSize: 12, color: 'var(--fg-tertiary)' }}>Try adjusting the search or provider filter.</span>
                </div>
              </td></tr>
            )}
          </tbody>
        </table>
      </div>

      {/* ── Disconnect modal ── */}
      {confirmDisconnect && (
        <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.35)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000, backdropFilter: 'blur(4px)' }}>
          <div className="glass-card" style={{ width: 400, padding: 24 }}>
            <h3 style={{ fontSize: 15, fontWeight: 600, margin: '0 0 8px' }}>Disconnect Account?</h3>
            <p style={{ fontSize: 13, color: 'var(--fg-secondary)', margin: '0 0 20px', lineHeight: 1.6 }}>
              This will remove <strong>{confirmDisconnect.email}</strong> ({confirmDisconnect.provider}) and delete all associated calendars and events. This cannot be undone.
            </p>
            <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
              <button className="mac-btn" onClick={() => setConfirmDisconnect(null)}>Cancel</button>
              <button className="mac-btn mac-btn-danger" disabled={disconnectingId === confirmDisconnect.id}
                onClick={() => disconnect(confirmDisconnect)}
                style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                <Icon.Trash size={13} />
                {disconnectingId === confirmDisconnect.id ? 'Disconnecting…' : 'Disconnect'}
              </button>
            </div>
          </div>
        </div>
      )}

      {addCalModal   && <AddCalendarModal account={addCalModal} onClose={() => setAddCalModal(null)} onAdded={handleCalendarAdded} />}
      {eventsModal   && <EventsModal calendar={eventsModal} tenantId={tenantId} onClose={() => setEventsModal(null)} />}
    </div>
  );
}
