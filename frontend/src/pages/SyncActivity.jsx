import { useAuth } from '../auth/AuthContext';
import React, { useState, useEffect, useCallback } from 'react';
import ProviderStatusCharts from '../components/ProviderStatusCharts';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const PROVIDER_COLOR = {
  google:  '#4285F4',
  outlook: '#0078D4',
  caldav:  '#34A853',
  ical:    '#FF9500',
};

const DIRECTION_META = {
  outbound:        { label: 'Outbound', color: '#34C759', bg: 'rgba(52,199,89,0.10)'  },
  webhook:         { label: 'Webhook',  color: '#007AFF', bg: 'rgba(0,122,255,0.10)'  },
  safety_polling:  { label: 'Polling',  color: '#FF9500', bg: 'rgba(255,149,0,0.10)'  },
  full_sync:       { label: 'Full sync',color: '#AF52DE', bg: 'rgba(175,82,222,0.10)' },
};

function directionMeta(syncType) {
  return DIRECTION_META[syncType] || { label: syncType, color: '#8E8E93', bg: 'rgba(142,142,147,0.10)' };
}

function fmtDuration(ms) {
  if (!ms || ms <= 0) return '—';
  if (ms < 1000) return `${ms} ms`;
  return `${(ms / 1000).toFixed(1)} s`;
}

export default function SyncActivity({ tenantId }) {
  const { authFetch } = useAuth();
  const [feed,    setFeed]    = useState(null);
  const [loading, setLoading] = useState(true);
  const [provider, setProvider] = useState('');
  const [direction, setDirection] = useState('');
  const [limit, setLimit]       = useState(100);

  const load = useCallback(() => {
    if (!tenantId) { setFeed([]); setLoading(false); return; }
    let url = `${API_BASE}/v1/system/sync-feed?tenant_id=${tenantId}&limit=${limit}`;
    if (provider)   url += `&provider=${encodeURIComponent(provider)}`;
    if (direction)  url += `&sync_type=${encodeURIComponent(direction)}`;
    authFetch(url)
      .then(r => r.json())
      .then(d => { setFeed(Array.isArray(d) ? d : []); setLoading(false); })
      .catch(() => setLoading(false));
  }, [tenantId, provider, direction, limit]);

  useEffect(() => { setLoading(true); load(); }, [load]);
  useEffect(() => {
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  }, [load]);

  const S = {
    table: { width: '100%', borderCollapse: 'collapse', tableLayout: 'fixed', fontSize: 12 },
    th: {
      padding: '9px 14px', textAlign: 'left', fontSize: 11, fontWeight: 600,
      letterSpacing: '0.04em', textTransform: 'uppercase', color: 'var(--fg-tertiary)',
      background: 'var(--surface-secondary)', borderBottom: '1px solid var(--separator)',
      whiteSpace: 'nowrap', overflow: 'hidden',
    },
    td: {
      padding: '9px 14px', borderBottom: '1px solid var(--separator)',
      verticalAlign: 'middle', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
    },
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* Per-provider pie charts */}
      <ProviderStatusCharts tenantId={tenantId} />

      {/* Filters */}
      <div className="card-surface" style={{ padding: '14px 18px', display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
        <span style={{ fontSize: 13, fontWeight: 600, color: 'var(--fg)' }}>Filters</span>
        <select
          value={provider}
          onChange={e => setProvider(e.target.value)}
          style={{ fontSize: 12, padding: '4px 8px', borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--fg)', cursor: 'pointer' }}
        >
          <option value="">All providers</option>
          <option value="google">Google</option>
          <option value="outlook">Outlook</option>
          <option value="caldav">CalDAV</option>
          <option value="ical">iCal</option>
        </select>
        <select
          value={direction}
          onChange={e => setDirection(e.target.value)}
          style={{ fontSize: 12, padding: '4px 8px', borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--fg)', cursor: 'pointer' }}
        >
          <option value="">All directions</option>
          <option value="outbound">Outbound</option>
          <option value="webhook">Webhook</option>
          <option value="safety_polling">Polling</option>
          <option value="full_sync">Full sync</option>
        </select>
        <select
          value={limit}
          onChange={e => setLimit(Number(e.target.value))}
          style={{ fontSize: 12, padding: '4px 8px', borderRadius: 6, border: '1px solid var(--border)', background: 'var(--surface)', color: 'var(--fg)', cursor: 'pointer' }}
        >
          <option value={50}>Last 50</option>
          <option value={100}>Last 100</option>
          <option value={200}>Last 200</option>
        </select>
        <span style={{ marginLeft: 'auto', fontSize: 11, color: 'var(--fg-tertiary)' }}>
          Auto-refreshes every 5 s
        </span>
      </div>

      {/* Table */}
      <div className="card-surface" style={{ overflow: 'clip' }}>
        <div style={{ overflowX: 'auto' }}>
          <table style={S.table}>
            <colgroup>
              <col style={{ width: '8%' }} />
              <col style={{ width: '9%' }} />
              <col style={{ width: '11%' }} />
              <col style={{ width: '18%' }} />
              <col style={{ width: '18%' }} />
              <col style={{ width: '9%' }} />
              <col style={{ width: '8%' }} />
              <col />
            </colgroup>
            <thead>
              <tr>
                <th style={S.th}>Time</th>
                <th style={S.th}>Provider</th>
                <th style={S.th}>Direction</th>
                <th style={S.th}>Calendar</th>
                <th style={S.th}>Account</th>
                <th style={{ ...S.th, textAlign: 'center' }}>Status</th>
                <th style={{ ...S.th, textAlign: 'right' }}>Duration</th>
                <th style={S.th}>Error</th>
              </tr>
            </thead>
            <tbody>
              {loading && !feed ? (
                <tr><td colSpan={8} style={{ padding: 32, textAlign: 'center', color: 'var(--fg-tertiary)' }}>Loading…</td></tr>
              ) : !feed || feed.length === 0 ? (
                <tr><td colSpan={8} style={{ padding: 32, textAlign: 'center', color: 'var(--fg-tertiary)' }}>No sync activity yet.</td></tr>
              ) : feed.map(row => {
                const color  = PROVIDER_COLOR[row.provider?.toLowerCase()] || '#888';
                const dm     = directionMeta(row.sync_type);
                const ts     = new Date(row.ts);
                const isOk   = row.status === 'success';
                return (
                  <tr key={row.id}>
                    <td style={{ ...S.td, color: 'var(--fg-tertiary)', fontSize: 11 }}>
                      {ts.toLocaleTimeString()}
                    </td>
                    <td style={S.td}>
                      <span style={{ display: 'inline-block', padding: '2px 8px', borderRadius: 8, fontSize: 11, fontWeight: 600, background: `${color}22`, color }}>
                        {row.provider}
                      </span>
                    </td>
                    <td style={S.td}>
                      <span style={{ display: 'inline-block', padding: '2px 8px', borderRadius: 8, fontSize: 11, fontWeight: 500, background: dm.bg, color: dm.color }}>
                        {dm.label}
                      </span>
                    </td>
                    <td style={S.td} title={row.calendar_name}>
                      {row.calendar_name || row.calendar_id?.slice(0, 8)}
                    </td>
                    <td style={{ ...S.td, color: 'var(--fg-secondary)', fontSize: 11 }} title={row.email}>
                      {row.email}
                    </td>
                    <td style={{ ...S.td, textAlign: 'center' }}>
                      <span style={{
                        display: 'inline-block', padding: '1px 8px', borderRadius: 6, fontSize: 11, fontWeight: 600,
                        background: isOk ? 'rgba(52,199,89,0.12)' : 'rgba(255,69,58,0.12)',
                        color: isOk ? 'var(--success-fg)' : 'var(--danger-fg)',
                      }}>
                        {row.status}
                      </span>
                    </td>
                    <td style={{ ...S.td, textAlign: 'right', color: 'var(--fg-secondary)', fontSize: 11 }}>
                      {fmtDuration(row.duration_ms)}
                    </td>
                    <td style={{ ...S.td, color: row.error ? 'var(--danger-fg)' : 'var(--fg-tertiary)', fontSize: 11 }}
                        title={row.error}>
                      {row.error || '—'}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
