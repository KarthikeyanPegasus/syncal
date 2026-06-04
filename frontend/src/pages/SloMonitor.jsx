import { useAuth } from '../auth/AuthContext';
import React, { useState, useEffect, useCallback, useRef } from 'react';
import SummaryCards from '../components/SummaryCards';

/* ─── Active Rate-Limit Buckets ─────────────────────────────────────────────── */

function ActiveBuckets({ tenantId }) {
  const { authFetch } = useAuth();
  const [buckets, setBuckets] = useState(null);

  const load = useCallback(() => {
    if (!tenantId) { setBuckets([]); return; }
    authFetch(`${API_BASE}/v1/system/rate-buckets?tenant_id=${tenantId}`)
      .then(r => r.json())
      .then(d => setBuckets(Array.isArray(d) ? d : []))
      .catch(() => {});
  }, [tenantId]);

  useEffect(() => { load(); }, [load]);
  useEffect(() => { const t = setInterval(load, 10000); return () => clearInterval(t); }, [load]);

  const S = {
    table: { width: '100%', borderCollapse: 'collapse', tableLayout: 'fixed', fontSize: 12 },
    th: {
      padding: '8px 12px', textAlign: 'left', fontSize: 11, fontWeight: 600,
      letterSpacing: '0.04em', textTransform: 'uppercase', color: 'var(--fg-tertiary)',
      background: 'var(--surface-secondary)', borderBottom: '1px solid var(--separator)',
      whiteSpace: 'nowrap', overflow: 'hidden',
    },
    td: {
      padding: '8px 12px', borderBottom: '1px solid var(--separator)',
      verticalAlign: 'middle', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
    },
  };

  if (!buckets) return <div style={{ padding: 24, textAlign: 'center', color: 'var(--fg-tertiary)', fontSize: 13 }}>Loading…</div>;
  if (buckets.length === 0) return <div style={{ padding: 24, textAlign: 'center', color: 'var(--fg-tertiary)', fontSize: 13 }}>No active rate-limit buckets. Buckets appear once traffic flows.</div>;

  return (
    <div style={{ overflowX: 'auto' }}>
      <table style={S.table}>
        <colgroup>
          <col style={{ width: '8%' }} />
          <col style={{ width: '20%' }} />
          <col style={{ width: '18%' }} />
          <col style={{ width: '11%' }} />
          <col style={{ width: '7%' }} />
          <col style={{ width: '7%' }} />
          <col style={{ width: '7%' }} />
          <col style={{ width: '11%' }} />
          <col style={{ width: '11%' }} />
        </colgroup>
        <thead>
          <tr>
            <th style={S.th}>Status</th>
            <th style={S.th}>Dimension</th>
            <th style={S.th}>Resolved Key</th>
            <th style={S.th}>Algorithm</th>
            <th style={{ ...S.th, textAlign: 'right' }}>Limit</th>
            <th style={S.th}>Window</th>
            <th style={{ ...S.th, textAlign: 'right' }}>Used</th>
            <th style={{ ...S.th, textAlign: 'right' }}>Remaining</th>
            <th style={S.th}>Resets At</th>
          </tr>
        </thead>
        <tbody>
          {buckets.map((b, i) => {
            const isActive = b.status === 'active';
            const usedPct  = b.limit > 0 ? Math.min(100, (b.used / b.limit) * 100) : 0;
            const danger   = usedPct >= 90;
            const warn     = usedPct >= 70;
            return (
              <tr key={i}>
                <td style={S.td}>
                  <span style={{
                    display: 'inline-block', padding: '2px 8px', borderRadius: 6, fontSize: 11, fontWeight: 600,
                    background: isActive ? 'rgba(255,149,0,0.12)' : 'rgba(52,199,89,0.10)',
                    color: isActive ? 'var(--warning-fg)' : 'var(--success-fg)',
                  }}>{b.status}</span>
                </td>
                <td style={{ ...S.td, fontFamily: 'monospace', fontSize: 11 }} title={b.dimension}>{b.dimension}</td>
                <td style={{ ...S.td, fontFamily: 'monospace', fontSize: 11, color: 'var(--fg-secondary)' }} title={b.resolved_key}>{b.resolved_key}</td>
                <td style={{ ...S.td, fontSize: 11 }}>{b.algorithm}</td>
                <td style={{ ...S.td, textAlign: 'right', fontWeight: 600 }}>{b.limit > 0 ? b.limit.toLocaleString() : '—'}</td>
                <td style={{ ...S.td, color: 'var(--fg-secondary)' }}>{b.window}</td>
                <td style={{ ...S.td, textAlign: 'right' }}>
                  <span style={{ color: danger ? 'var(--danger-fg)' : warn ? 'var(--warning-fg)' : 'var(--fg)' }}>
                    {b.used} / {b.limit > 0 ? b.limit.toLocaleString() : '∞'}
                  </span>
                </td>
                <td style={{ ...S.td, textAlign: 'right', color: danger ? 'var(--danger-fg)' : 'var(--fg)' }}>
                  {b.limit > 0 ? b.remaining.toLocaleString() : '∞'}
                </td>
                <td style={{ ...S.td, fontSize: 11, color: 'var(--fg-tertiary)' }}>{b.resets_at || '—'}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

const API_BASE = import.meta.env.VITE_API_BASE || '';

const PROVIDER_COLOR = {
  google:  '#4285F4',
  outlook: '#0078D4',
  caldav:  '#34A853',
  ical:    '#FF9500',
};
const PROVIDER_ORDER = ['google', 'outlook', 'caldav', 'ical'];

/* ─── tiny helpers ─────────────────────────────────────────────────────────── */

function fmt(n = 0) { return Number(n).toLocaleString(); }

function pctColor(pct) {
  if (pct >= 99) return 'var(--success-fg)';
  if (pct >= 95) return 'var(--warning-fg)';
  return 'var(--danger-fg)';
}

function ProviderChip({ provider }) {
  const color = PROVIDER_COLOR[provider?.toLowerCase()] || '#888';
  return (
    <span style={{
      display: 'inline-flex', alignItems: 'center',
      padding: '2px 9px', borderRadius: 10, fontSize: 12, fontWeight: 600,
      background: `${color}22`, color,
    }}>
      {provider}
    </span>
  );
}

/* ─── Aggregate sync rate by window, broken out per provider ───────────────── */

function ProviderWindowTable({ data, loading }) {
  // Only show a loading placeholder on the very first load (no data yet).
  // On subsequent refreshes keep the stale table visible so the page height
  // stays stable and the user's scroll position is preserved.
  if (loading && !data) {
    return <div style={{ padding: '32px', textAlign: 'center', color: 'var(--fg-tertiary)', fontSize: 13 }}>Loading…</div>;
  }

  const providers = (data?.providers || []).slice().sort((a, b) => {
    const ia = PROVIDER_ORDER.indexOf(a), ib = PROVIDER_ORDER.indexOf(b);
    return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib);
  });
  const windows = data?.windows || [];

  if (!providers.length || !windows.length) {
    return <div style={{ padding: '32px', textAlign: 'center', color: 'var(--fg-tertiary)', fontSize: 13 }}>No sync activity in the last 24 hours.</div>;
  }

  return (
    <div className="table-container">
      <table className="data-table">
        <thead>
          <tr>
            <th style={{ minWidth: 110 }}>Window</th>
            <th style={{ textAlign: 'center', borderLeft: '1px solid var(--separator)' }}>Total</th>
            {providers.map(p => (
              <th key={p} colSpan={3} style={{ textAlign: 'center', borderLeft: '2px solid var(--separator)', paddingBottom: 6 }}>
                <ProviderChip provider={p} />
              </th>
            ))}
          </tr>
          <tr>
            <th />
            <th style={{ borderLeft: '1px solid var(--separator)' }} />
            {providers.map(p => (
              <React.Fragment key={p}>
                <th style={{ borderLeft: '2px solid var(--separator)', textAlign: 'center', color: 'var(--success-fg)' }}>Synced</th>
                <th style={{ textAlign: 'center', color: 'var(--danger-fg)' }}>Errors</th>
                <th style={{ textAlign: 'center', color: 'var(--warning-fg)' }}>Throttled</th>
              </React.Fragment>
            ))}
          </tr>
        </thead>
        <tbody>
          {windows.map(win => {
            const byProv = win.by_provider || {};
            const totalOk  = providers.reduce((s, p) => s + (byProv[p]?.completed || 0), 0);
            const totalAll = win.total || 0;
            const pct = totalAll > 0 ? totalOk / totalAll * 100 : null;

            return (
              <tr key={win.label}>
                <td>
                  <strong style={{ display: 'block', fontSize: 13 }}>{win.label}</strong>
                  <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>{win.seconds}s</span>
                </td>
                <td style={{ borderLeft: '1px solid var(--separator)', textAlign: 'center' }}>
                  <span style={{ display: 'block', fontWeight: 600 }}>{fmt(totalAll)}</span>
                  {pct !== null && (
                    <span style={{ fontSize: 11, color: pctColor(pct) }}>{pct.toFixed(1)}%</span>
                  )}
                </td>
                {providers.map(p => {
                  const ps = byProv[p] || {};
                  const has = (ps.completed || 0) + (ps.failed || 0) + (ps.timed_out || 0) > 0;
                  return (
                    <React.Fragment key={p}>
                      <td style={{ borderLeft: '2px solid var(--separator)', textAlign: 'center', color: has ? 'var(--success-fg)' : 'var(--fg-tertiary)', fontWeight: has ? 600 : 400 }}>
                        {has ? fmt(ps.completed) : <span style={{ opacity: .3 }}>—</span>}
                      </td>
                      <td style={{ textAlign: 'center', color: ps.failed > 0 ? 'var(--danger-fg)' : 'var(--fg-tertiary)' }}>
                        {has ? fmt(ps.failed) : <span style={{ opacity: .3 }}>—</span>}
                      </td>
                      <td style={{ textAlign: 'center', color: ps.timed_out > 0 ? 'var(--warning-fg)' : 'var(--fg-tertiary)' }}>
                        {has ? fmt(ps.timed_out) : <span style={{ opacity: .3 }}>—</span>}
                      </td>
                    </React.Fragment>
                  );
                })}
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

/* ─── main page ─────────────────────────────────────────────────────────────── */

/**
 * Props:
 *   tenantId      – selected tenant UUID
 *   autoRefresh   – boolean, driven by SloRoute in App.jsx
 *   intervalMs    – polling interval in ms (default 10000)
 *   onRefreshing  – (bool) → void, called on fetch start/end
 *   onLastUpdated – (timeString) → void, called after successful fetch
 *   refreshRef    – mutable ref; this component writes the refresh fn into it
 */
export default function SloMonitor({ tenantId, autoRefresh, intervalMs = 10_000, onRefreshing, onLastUpdated, refreshRef }) {
  const { authFetch } = useAuth();
  /* ── data state ── */
  const [metrics,           setMetrics]           = useState(null);
  const [rates,             setRates]             = useState(null);
  const [providerWindows,   setProviderWindows]   = useState(null);
  const [providerBreakdown, setProviderBreakdown] = useState([]);
  const [dlqItems,          setDlqItems]          = useState([]);

  /* ── UI state ── */
  const [loading,   setLoading]   = useState(true);
  const [pwLoading, setPwLoading] = useState(true);
  const [error,     setError]     = useState(null);

  // Track whether we've completed the first successful load.
  // Using a ref so fetchAll's useCallback deps don't need to include it,
  // preventing the interval from restarting on every data update.
  const hasLoadedRef = useRef(false);

  const qs = tenantId ? `?tenant_id=${tenantId}` : '';

  /* ── clear stale data whenever tenant changes ── */
  useEffect(() => {
    setMetrics(null);
    setRates(null);
    setProviderWindows(null);
    setProviderBreakdown([]);
    setDlqItems([]);
    setLoading(true);
    setPwLoading(true);
    hasLoadedRef.current = false;
  }, [tenantId]);

  /* ── fetch ── */
  const fetchAll = useCallback(() => {
    // Only show the full-page loading state on the very first load.
    // Background auto-refreshes only signal the topbar spinner so the
    // page layout (and scroll position) stays stable.
    if (!hasLoadedRef.current) setLoading(true);
    onRefreshing?.(true);
    setError(null);
    Promise.all([
      authFetch(`${API_BASE}/v1/system/metrics${qs}`).then(r => { if (!r.ok) throw new Error(`HTTP ${r.status}`); return r.json(); }),
      authFetch(`${API_BASE}/v1/system/metrics/rates${qs}`).then(r => r.json()),
      authFetch(`${API_BASE}/v1/system/metrics/provider-breakdown${qs}`).then(r => r.json()),
      authFetch(`${API_BASE}/v1/system/dlq${qs}`).then(r => r.json()),
    ])
      .then(([m, r, pb, dlq]) => {
        hasLoadedRef.current = true;
        setMetrics(m);
        setRates(r);
        setProviderBreakdown(Array.isArray(pb) ? pb : []);
        setDlqItems(Array.isArray(dlq) ? dlq : []);
        setLoading(false);
        onRefreshing?.(false);
        onLastUpdated?.(new Date().toLocaleTimeString());
      })
      .catch(err => {
        setError(err.message);
        setLoading(false);
        onRefreshing?.(false);
      });
  }, [qs, onRefreshing, onLastUpdated]);

  const fetchProviderWindows = useCallback(() => {
    // Same principle: only show the loading placeholder before we have any data.
    // Once providerWindows is populated, refresh silently in the background.
    if (!hasLoadedRef.current) setPwLoading(true);
    authFetch(`${API_BASE}/v1/system/metrics/provider-windows${qs}`)
      .then(r => r.json())
      .then(d => { setProviderWindows(d); setPwLoading(false); })
      .catch(() => setPwLoading(false));
  }, [qs]);

  /* ── wire up the refresh ref so parent can trigger a refresh ── */
  useEffect(() => {
    if (refreshRef) {
      refreshRef.current = () => { fetchAll(); fetchProviderWindows(); };
    }
  }, [fetchAll, fetchProviderWindows, refreshRef]);

  /* ── initial load ── */
  useEffect(() => { fetchAll(); fetchProviderWindows(); }, [fetchAll, fetchProviderWindows]);

  /* ── auto-refresh interval (driven by parent prop) ── */
  useEffect(() => {
    if (!autoRefresh) return;
    const t = setInterval(() => { fetchAll(); fetchProviderWindows(); }, intervalMs);
    return () => clearInterval(t);
  }, [autoRefresh, intervalMs, fetchAll, fetchProviderWindows]);

  /* ── derived values ── */
  const dlqCount = dlqItems.length;

  const toCard = r => r ? {
    total:           r.total       || 0,
    success:         r.success     || 0,
    failure:         r.failure     || 0,
    success_pct:     Number((r.success_pct || 0).toFixed(2)),
    failure_pct:     Number((r.failure_pct || 0).toFixed(4)),
    p100_latency_ms: r.p99_latency_ms || 0,
  } : { total: 0, success: 0, failure: 0, success_pct: 0, failure_pct: 0, p100_latency_ms: 0 };

  const rates1d = toCard(rates?.rates_24h);

  if (loading && !metrics) {
    return <div className="initial-loading"><div className="spinner" />Loading SLO Data…</div>;
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>

      {/* ── Error banner ── */}
      {error && (
        <div className="error-banner">
          <span className="error-icon">!</span>
          Connection error: {error}. Auto-refresh will continue.
        </div>
      )}

      {/* Health strip — system vitals at a glance */}
      <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>
        <HealthTile label="DLQ Pending"              value={dlqCount}                                                                                                     color={dlqCount > 0 ? 'var(--danger-fg)' : undefined} />
        <HealthTile label="Inbound Queue Depth"      value={metrics?.totalInboundQueueDepth ?? '—'}                                                                  color={metrics?.totalInboundQueueDepth > 500 ? 'var(--danger-fg)' : metrics?.totalInboundQueueDepth > 100 ? 'var(--warning-fg)' : undefined} />
        <HealthTile label="Outbound Queue Depth"     value={metrics?.totalOutboundQueueDepth ?? '—'}                                                                 color={metrics?.totalOutboundQueueDepth > 500 ? 'var(--danger-fg)' : metrics?.totalOutboundQueueDepth > 100 ? 'var(--warning-fg)' : undefined} />
        <HealthTile label="Outbound Kafka Lag"       value={metrics?.outboundLag >= 0 ? metrics.outboundLag : '—'}                                                   color={metrics?.outboundLag > 200 ? 'var(--danger-fg)' : metrics?.outboundLag > 50 ? 'var(--warning-fg)' : undefined} />
        <HealthTile label="Webhook Consumer Lag"     value={metrics?.kafkaLag >= 0 ? metrics.kafkaLag : '—'}                                                         color={metrics?.kafkaLag > 100 ? 'var(--danger-fg)' : undefined} />
        <HealthTile label="Successful Syncs (24h)"   value={fmt(metrics?.totalSuccessfulSyncs ?? 0)}                                             color={'var(--success-fg)'} />
        <HealthTile label="Failed Syncs (24h)"       value={fmt(metrics?.totalFailedSyncs ?? 0)}                                                 color={metrics?.totalFailedSyncs > 0 ? 'var(--danger-fg)' : undefined} />
        <HealthTile label="Uptime (24h)"             value={`${Number(metrics?.uptime ?? 0).toFixed(2)}%`}                                       color={pctColor(metrics?.uptime ?? 0)} />
        <HealthTile label="P99 Sync Latency"         value={metrics?.webhookP99 ? `${Math.round(metrics.webhookP99)}ms` : '—'} />
        <HealthTile label="Total Calendars"          value={fmt(metrics?.totalCalendars)} />
        <HealthTile label="Active Accounts"          value={fmt(metrics?.activeCalendars)} />
      </div>

      {/* Provider breakdown 24h — summary-window-card style */}
      {providerBreakdown.length > 0 ? (
        <div className="summary-window-strip" style={{ gridTemplateColumns: `repeat(${providerBreakdown.length}, minmax(0, 1fr))` }}>
          {providerBreakdown.map((row, idx) => {
            const color = PROVIDER_COLOR[row.provider?.toLowerCase()] || '#888';
            const rate = parseFloat(row.successRate);
            const failPct = Math.max(0, 100 - rate);
            return (
              <article key={idx} className="summary-window-card" style={{ borderTop: `3px solid ${color}` }}>
                <div className="summary-window-topline">
                  <span className="summary-window-badge" style={{ background: `${color}22`, color }}>{row.provider}</span>
                  <span className="summary-window-total">{Number(row.syncs).toLocaleString()} syncs</span>
                </div>
                <h3>Last 24 hours</h3>
                <div className="summary-window-stats">
                  <div>
                    <span className="summary-window-stat-label">Success</span>
                    <strong style={{ color: rate >= 99 ? 'var(--success-fg)' : rate >= 95 ? 'var(--warning-fg)' : 'var(--danger-fg)' }}>{row.successRate}</strong>
                  </div>
                  <div>
                    <span className="summary-window-stat-label">Throttled</span>
                    <strong style={{ color: row.rateLimits > 0 ? 'var(--danger-fg)' : 'var(--fg)' }}>
                      {row.rateLimits > 0 ? row.rateLimits : '—'}
                    </strong>
                  </div>
                </div>
                <div className="summary-window-bar">
                  <span className="summary-window-bar-success" style={{ width: `${rate}%` }} />
                  <span className="summary-window-bar-failure" style={{ width: `${failPct}%` }} />
                </div>
                <p className="summary-window-latency">P95 {row.p95}</p>
              </article>
            );
          })}
        </div>
      ) : null}

      {/* Summary cards */}
      <SummaryCards
        rates30min={toCard(rates?.rates_30min)}
        rates1hr={toCard(rates?.rates_1hr)}
        rates1d={rates1d}
        rates7d={toCard(rates?.rates_7d)}
        rates30d={toCard(rates?.rates_30d)}
      />

      {/* Aggregate sync rate by window — per provider */}
      <section className="card-surface">
        <div className="section-header">
          <div>
            <p className="section-title">Aggregate Sync Rate by Window — per Provider</p>
            <p className="section-subtitle">Rolling-window sync counts per connected provider.</p>
          </div>
        </div>
        <ProviderWindowTable data={providerWindows} loading={pwLoading} />
      </section>

      {/* Active rate-limit buckets */}
      <section className="card-surface">
        <div className="section-header">
          <div>
            <p className="section-title">Active Rate-Limit Buckets</p>
            <p className="section-subtitle">Live provider quota usage per tenant. Refreshes every 10 s. Buckets appear once traffic flows through a key.</p>
          </div>
        </div>
        <ActiveBuckets tenantId={tenantId} />
      </section>

    </div>
  );
}


function HealthTile({ label, value, color }) {
  return (
    <div className="card-surface" style={{ flex: '1 1 140px', padding: '16px 20px', minWidth: 130 }}>
      <div style={{ fontSize: 12, color: 'var(--fg-secondary)', marginBottom: 4 }}>{label}</div>
      <div style={{ fontSize: 26, fontWeight: 700, letterSpacing: '-0.02em', color: color || 'var(--fg)' }}>{value}</div>
    </div>
  );
}
