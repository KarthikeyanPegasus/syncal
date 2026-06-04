import React, { useState, useEffect, useCallback } from 'react';
import { PieChart, Pie, Cell, Tooltip, Legend, ResponsiveContainer } from 'recharts';
import { useAuth } from '../auth/AuthContext';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const PROVIDER_COLOR = {
  google:  '#4285F4',
  outlook: '#0078D4',
  caldav:  '#34A853',
  ical:    '#FF9500',
};

const STATUS_COLORS = {
  success:      '#34C759',
  failed:       '#FF3B30',
  rate_limited: '#FF9500',
};

const STATUS_LABELS = {
  success:      'Success',
  failed:       'Failed',
  rate_limited: 'Rate Limited',
};

const WINDOWS = [
  { label: 'Last 1h',  value: '1h' },
  { label: 'Last 24h', value: '24h' },
  { label: 'Last 7d',  value: '7d' },
];

function ProviderPie({ data, providerColor }) {
  const { provider, success, failed, rate_limited } = data;
  const total = success + failed + rate_limited;

  const slices = [
    { name: STATUS_LABELS.success,      value: success,      key: 'success' },
    { name: STATUS_LABELS.failed,       value: failed,       key: 'failed' },
    { name: STATUS_LABELS.rate_limited, value: rate_limited, key: 'rate_limited' },
  ].filter(s => s.value > 0);

  const successPct = total > 0 ? ((success / total) * 100).toFixed(1) : '—';

  return (
    <div style={{
      border: '1px solid var(--separator)',
      borderRadius: 14,
      background: 'var(--surface)',
      boxShadow: 'var(--shadow-sm)',
      padding: '16px 18px 12px',
      display: 'flex',
      flexDirection: 'column',
      gap: 4,
      minWidth: 0,
    }}>
      {/* Provider header */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 4 }}>
        <span style={{
          display: 'inline-block',
          width: 10, height: 10,
          borderRadius: '50%',
          background: providerColor,
          flexShrink: 0,
        }} />
        <span style={{ fontSize: 14, fontWeight: 600, color: 'var(--fg)', textTransform: 'capitalize' }}>
          {provider}
        </span>
        <span style={{ marginLeft: 'auto', fontSize: 11, color: 'var(--fg-tertiary)', fontVariantNumeric: 'tabular-nums' }}>
          {total.toLocaleString()} syncs
        </span>
      </div>

      {total === 0 ? (
        <div style={{ padding: '32px 0', textAlign: 'center', color: 'var(--fg-tertiary)', fontSize: 12 }}>
          No data in window
        </div>
      ) : (
        <>
          {/* Pie */}
          <div style={{ height: 160 }}>
            <ResponsiveContainer width="100%" height="100%">
              <PieChart>
                <Pie
                  data={slices}
                  cx="50%"
                  cy="50%"
                  innerRadius={40}
                  outerRadius={68}
                  paddingAngle={slices.length > 1 ? 2 : 0}
                  dataKey="value"
                  strokeWidth={0}
                >
                  {slices.map(s => (
                    <Cell key={s.key} fill={STATUS_COLORS[s.key]} />
                  ))}
                </Pie>
                <Tooltip
                  formatter={(value, name) => [value.toLocaleString(), name]}
                  contentStyle={{
                    fontSize: 12,
                    borderRadius: 8,
                    border: '1px solid var(--separator)',
                    background: 'var(--surface)',
                    color: 'var(--fg)',
                  }}
                />
              </PieChart>
            </ResponsiveContainer>
          </div>

          {/* Success rate */}
          <div style={{ textAlign: 'center', marginTop: -4 }}>
            <span style={{
              fontSize: 18,
              fontWeight: 600,
              color: success / total >= 0.99 ? 'var(--success-fg)' : success / total >= 0.95 ? 'var(--warning-fg)' : 'var(--danger-fg)',
              fontVariantNumeric: 'tabular-nums',
            }}>
              {successPct}%
            </span>
            <span style={{ fontSize: 11, color: 'var(--fg-tertiary)', marginLeft: 4 }}>success rate</span>
          </div>

          {/* Legend */}
          <div style={{ display: 'flex', flexDirection: 'column', gap: 4, marginTop: 8 }}>
            {slices.map(s => (
              <div key={s.key} style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: 12 }}>
                <span style={{
                  width: 8, height: 8, borderRadius: 2, flexShrink: 0,
                  background: STATUS_COLORS[s.key],
                }} />
                <span style={{ color: 'var(--fg-secondary)', flex: 1 }}>{s.name}</span>
                <span style={{ color: 'var(--fg)', fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>
                  {s.value.toLocaleString()}
                </span>
                <span style={{ color: 'var(--fg-tertiary)', minWidth: 36, textAlign: 'right', fontVariantNumeric: 'tabular-nums' }}>
                  {((s.value / total) * 100).toFixed(1)}%
                </span>
              </div>
            ))}
          </div>
        </>
      )}
    </div>
  );
}

export default function ProviderStatusCharts({ tenantId }) {
  const [data, setData]       = useState([]);
  const [loading, setLoading] = useState(true);
  const [window_, setWindow]  = useState('24h');
  const { authFetch } = useAuth();

  const load = useCallback(() => {
    if (!tenantId) { setData([]); setLoading(false); return; }
    const url = `${API_BASE}/v1/system/metrics/provider-status?tenant_id=${tenantId}&window=${window_}`;
    setLoading(true);
    authFetch(url)
      .then(r => r.json())
      .then(d => { setData(Array.isArray(d) ? d : []); setLoading(false); })
      .catch(() => setLoading(false));
  }, [tenantId, window_, authFetch]);

  useEffect(() => { load(); }, [load]);

  return (
    <div className="card-surface" style={{ padding: '16px 18px' }}>
      {/* Header row */}
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 16, flexWrap: 'wrap' }}>
        <div>
          <span style={{ fontSize: 14, fontWeight: 600, color: 'var(--fg)' }}>Status by Provider</span>
          <span style={{ marginLeft: 8, fontSize: 12, color: 'var(--fg-tertiary)' }}>success vs failures per provider</span>
        </div>
        <div style={{ marginLeft: 'auto', display: 'flex', gap: 4 }}>
          {WINDOWS.map(w => (
            <button
              key={w.value}
              onClick={() => setWindow(w.value)}
              style={{
                fontSize: 11, fontWeight: 600,
                padding: '3px 10px', borderRadius: 6,
                border: '1px solid var(--border)',
                background: window_ === w.value ? 'var(--accent)' : 'var(--surface)',
                color: window_ === w.value ? '#fff' : 'var(--fg-secondary)',
                cursor: 'pointer',
              }}
            >
              {w.label}
            </button>
          ))}
        </div>
      </div>

      {/* Charts grid */}
      {loading ? (
        <div style={{ padding: 24, textAlign: 'center', color: 'var(--fg-tertiary)', fontSize: 13 }}>Loading…</div>
      ) : data.length === 0 ? (
        <div style={{ padding: 24, textAlign: 'center', color: 'var(--fg-tertiary)', fontSize: 13 }}>
          No sync data found for this tenant and time window.
        </div>
      ) : (
        <div style={{
          display: 'grid',
          gridTemplateColumns: `repeat(${Math.min(data.length, 4)}, 1fr)`,
          gap: 12,
        }}>
          {data.map(d => (
            <ProviderPie
              key={d.provider}
              data={d}
              providerColor={PROVIDER_COLOR[d.provider] || '#888'}
            />
          ))}
        </div>
      )}
    </div>
  );
}
