import { useAuth } from '../auth/AuthContext';
import React, { useState, useEffect, useMemo } from 'react';
import '../components/SlaMetricGraph.css';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const STATUS_LABEL = {
  compliant: 'Compliant',
  at_risk: 'At risk',
  breached: 'Breached',
  unavailable: 'Pending data',
  informational: 'Informational',
};

const SECTION_META = {
  reliability: {
    label: 'Reliability',
    desc: 'Sync success, failure rate, and platform uptime.',
  },
  latency: {
    label: 'Latency',
    desc: 'P50, P95, and P99 sync duration over the last 24 hours.',
  },
  capacity: {
    label: 'Capacity',
    desc: 'Request volume, active accounts, and calendar coverage.',
  },
};

function statusClass(status) {
  if (status === 'compliant') return 'ok';
  if (status === 'at_risk') return 'warn';
  if (status === 'breached') return 'bad';
  if (status === 'unavailable') return 'pending';
  return 'neutral';
}

function statusForHigher(value, target, warnBelow) {
  if (value == null) return 'unavailable';
  if (value >= target) return 'compliant';
  if (value >= warnBelow) return 'at_risk';
  return 'breached';
}

function statusForLower(value, target, warnAbove) {
  if (value == null) return 'unavailable';
  if (value <= target) return 'compliant';
  if (value <= warnAbove) return 'at_risk';
  return 'breached';
}

function StatusPill({ status }) {
  return (
    <span className={`sla-pill sla-pill--${statusClass(status)}`}>
      {STATUS_LABEL[status]}
    </span>
  );
}

function MetricValue({ metric, className = 'sla-metric-tile-val' }) {
  return (
    <div className="sla-metric-value">
      <span className={className}>{metric.display_value}</span>
      {metric.sub_display && <span className="sla-metric-sub">{metric.sub_display}</span>}
    </div>
  );
}

function DetailPanel({ metric }) {
  if (!metric) {
    return (
      <div className="sla-detail sla-detail--empty">
        <p>Select any metric to view definition, formula, target, and data source.</p>
      </div>
    );
  }

  return (
    <div className="sla-detail">
      <p className="sla-detail-eyebrow">
        {SECTION_META[metric.section].label}
        {metric.primary && ' · Primary SLA'}
      </p>
      <h3 className="sla-detail-title">{metric.name}</h3>
      <MetricValue metric={metric} className="sla-detail-value" />
      <p className="sla-detail-text">{metric.definition}</p>
      <dl className="sla-detail-dl">
        <div>
          <dt>Target</dt>
          <dd>{metric.target_display || 'Observed only'}</dd>
        </div>
        <div>
          <dt>Status</dt>
          <dd><StatusPill status={metric.status} /></dd>
        </div>
        <div>
          <dt>Source</dt>
          <dd>Syncal metrics and rates API</dd>
        </div>
      </dl>
      <div className="sla-detail-formula">
        <span>Formula</span>
        <code>{metric.formula}</code>
      </div>
      {metric.notes && <p className="sla-detail-notes">{metric.notes}</p>}
    </div>
  );
}

function MetricTile({ metric, selected, onSelect }) {
  return (
    <button
      type="button"
      className={`sla-metric-tile sla-metric-tile--${statusClass(metric.status)}${selected ? ' is-on' : ''}${metric.primary ? ' is-primary' : ''}`}
      onClick={() => onSelect(metric)}
    >
      <span className="sla-metric-tile-name">{metric.name}</span>
      <MetricValue metric={metric} />
      <StatusPill status={metric.status} />
    </button>
  );
}

function MiniBarChart({ metrics, target }) {
  const maxValue = useMemo(() => {
    const values = metrics.map((m) => m.value ?? 0);
    return Math.max(target ?? 0, ...values, 1);
  }, [metrics, target]);

  if (!metrics.length) {
    return <p className="sla-chart-empty">No live data for this chart.</p>;
  }

  return (
    <div className="sla-chart" style={{ '--chart-h': '180px' }}>
      <div className="sla-chart-y">
        {[1, 0.75, 0.5, 0.25, 0].map((tick) => (
          <span key={tick}>{Math.round(maxValue * tick)}</span>
        ))}
      </div>
      <div className="sla-chart-main">
        <div className="sla-chart-grid-lines" aria-hidden="true">
          {[0, 1, 2, 3, 4].map((tick) => <div key={tick} />)}
        </div>
        <div className="sla-chart-bars-row">
          <div className="sla-chart-group">
            <div className="sla-chart-bars">
              {metrics.map((metric) => {
                const heightPct = Math.min(100, ((metric.value ?? 0) / maxValue) * 100);
                return (
                  <div key={metric.id} className="sla-bar-cell">
                    <div className="sla-bar-track">
                      {heightPct > 12 && <span className="sla-bar-val">{metric.display_value}</span>}
                      <div
                        className={`sla-bar sla-bar--${statusClass(metric.status)}`}
                        style={{ height: `${Math.max(heightPct, 3)}%` }}
                      />
                    </div>
                    <span className="sla-bar-lbl">
                      {metric.name.replace('Sync ', '').replace('Platform ', '').replace(' (24h)', '')}
                    </span>
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}

function MetricsTable({ rows, selectedId, onSelect }) {
  return (
    <div className="sla-table-scroll">
      <table className="sla-table">
        <thead>
          <tr>
            <th>Metric</th>
            <th>Current</th>
            <th>Target</th>
            <th>Source</th>
            <th>Status</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((metric) => (
            <tr
              key={metric.id}
              className={selectedId === metric.id ? 'is-on' : ''}
              onClick={() => onSelect(metric)}
            >
              <td>
                <span className="sla-table-name">{metric.name}</span>
                <span className="sla-table-sub">{metric.formula}</span>
                {metric.notes && <span className="sla-table-note">{metric.notes}</span>}
              </td>
              <td className="sla-table-num"><MetricValue metric={metric} className="sla-table-num-val" /></td>
              <td>{metric.target_display || '—'}</td>
              <td><span className="sla-src sla-src--es">Live</span></td>
              <td><StatusPill status={metric.status} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export default function SlaMonitor({ tenantId }) {
  const { authFetch } = useAuth();
  const [metrics, setMetrics] = useState(null);
  const [rates, setRates] = useState(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    const qs = tenantId ? `?tenant_id=${tenantId}` : '';
    Promise.all([
      authFetch(`${API_BASE}/v1/system/metrics`).then((r) => r.json()),
      authFetch(`${API_BASE}/v1/system/metrics/rates${qs}`).then((r) => r.json()),
    ])
      .then(([m, r]) => { setMetrics(m); setRates(r); setLoading(false); })
      .catch(() => setLoading(false));
  }, [tenantId]);

  const slaMetrics = useMemo(() => {
    if (!metrics || !rates) return [];

    const uptime = Number(metrics.uptime ?? 0);
    const r24 = rates?.rates_24h || {};
    const total24 = r24.total || 0;
    const success24 = r24.success || 0;
    const failed24 = r24.failure || 0;
    const p50 = Math.round(r24.p50_latency_ms || 0);
    const p95 = Math.round(r24.p95_latency_ms || 0);
    const p99 = Math.round(r24.p99_latency_ms || 0);

    const successPct = total24 > 0 ? (success24 / total24) * 100 : null;
    const failedPct = total24 > 0 ? (failed24 / total24) * 100 : null;

    const fmt = (n) => n == null ? '—' : `${n.toFixed(2)}%`;
    const fmtMs = (n) => n > 0 ? `${n} ms` : '—';
    const fmtN = (n) => n?.toLocaleString() ?? '—';

    return [
      {
        id: 'sync-success',
        name: 'Sync success rate',
        section: 'reliability',
        value: successPct,
        display_value: fmt(successPct),
        sub_display: `${fmtN(success24)} succeeded`,
        unit: 'percent',
        target_display: '≥ 99.9%',
        status: statusForHigher(successPct, 99.9, 99),
        primary: true,
        definition: 'Percentage of sync operations that completed successfully in the last 24 hours.',
        formula: 'success ÷ total syncs × 100',
        notes: 'Primary SLA for sync reliability.',
      },
      {
        id: 'sync-failure',
        name: 'Sync failure rate',
        section: 'reliability',
        value: failedPct,
        display_value: fmt(failedPct),
        sub_display: `${fmtN(failed24)} failed`,
        unit: 'percent',
        target_display: '≤ 0.1%',
        status: statusForLower(failedPct, 0.1, 1),
        definition: 'Share of sync operations ending in failure in the last 24 hours.',
        formula: 'failed ÷ total syncs × 100',
      },
      {
        id: 'platform-uptime',
        name: 'Platform uptime',
        section: 'reliability',
        value: uptime,
        display_value: `${uptime.toFixed(2)}%`,
        unit: 'percent',
        target_display: '≥ 99.9%',
        status: statusForHigher(uptime, 99.9, 99),
        definition: 'Reported uptime percentage for the Syncal platform.',
        formula: 'system uptime metric',
      },
      {
        id: 'p50-latency',
        name: 'P50 sync latency',
        section: 'latency',
        value: p50,
        display_value: fmtMs(p50),
        unit: 'ms',
        target_display: 'Informational',
        status: p50 > 0 ? 'informational' : 'unavailable',
        definition: 'Median (50th percentile) sync operation duration over the last 24 hours.',
        formula: 'p50(sync_duration_ms)',
      },
      {
        id: 'p95-latency',
        name: 'P95 sync latency',
        section: 'latency',
        value: p95,
        display_value: fmtMs(p95),
        unit: 'ms',
        target_display: 'Informational',
        status: p95 > 0 ? 'informational' : 'unavailable',
        definition: '95th percentile sync operation duration over the last 24 hours.',
        formula: 'p95(sync_duration_ms)',
      },
      {
        id: 'p99-latency',
        name: 'P99 sync latency',
        section: 'latency',
        value: p99,
        display_value: fmtMs(p99),
        unit: 'ms',
        target_display: '< 3 000 ms',
        status: p99 === 0 ? 'unavailable' : statusForLower(p99, 3000, 5000),
        definition: '99th percentile sync operation duration. High values indicate tail latency pressure.',
        formula: 'p99(sync_duration_ms)',
        notes: 'Values above 5 000 ms indicate SLA breach.',
      },
      {
        id: 'total-syncs-24h',
        name: 'Syncs (24h)',
        section: 'capacity',
        value: total24,
        display_value: fmtN(total24),
        unit: 'count',
        target_display: 'Informational',
        status: 'informational',
        definition: 'Total sync operations triggered in the 24-hour reporting window.',
        formula: 'count(sync_operations)',
      },
      {
        id: 'active-accounts',
        name: 'Active accounts',
        section: 'capacity',
        value: metrics.activeCalendars ?? null,
        display_value: fmtN(metrics.activeCalendars),
        unit: 'count',
        target_display: 'Informational',
        status: 'informational',
        definition: 'Calendar accounts with at least one sync in the reporting period.',
        formula: 'count(distinct active_account_id)',
      },
      {
        id: 'total-calendars',
        name: 'Total calendars',
        section: 'capacity',
        value: metrics.totalCalendars ?? null,
        display_value: fmtN(metrics.totalCalendars),
        unit: 'count',
        target_display: 'Informational',
        status: 'informational',
        definition: 'Total number of calendars registered in the system.',
        formula: 'count(calendars)',
      },
    ];
  }, [metrics, rates]);

  const primary = slaMetrics[0] ?? null;
  const [selectedId, setSelectedId] = useState(null);

  const selected = useMemo(
    () => slaMetrics.find((m) => m.id === selectedId) ?? primary,
    [slaMetrics, selectedId, primary],
  );

  const tracked = slaMetrics.filter((m) => m.status !== 'informational');
  const summary = {
    compliant: tracked.filter((m) => m.status === 'compliant').length,
    atRisk: tracked.filter((m) => m.status === 'at_risk').length,
    breached: tracked.filter((m) => m.status === 'breached').length,
    pending: tracked.filter((m) => m.status === 'unavailable').length,
    live: slaMetrics.filter((m) => m.status !== 'unavailable').length,
  };

  const sections = ['reliability', 'latency', 'capacity'].map((sectionId) => ({
    id: sectionId,
    metrics: slaMetrics.filter((m) => m.section === sectionId),
  }));

  const updatedLabel = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

  const refetchAll = () => window.location.reload();

  if (loading || !metrics) {
    return (
      <div className="initial-loading">
        <div className="spinner" />
        Loading SLA metrics…
      </div>
    );
  }

  return (
    <div className="sla-unified">
      <header className="sla-unified-header">
        <div>
          <p className="sla-unified-eyebrow">Service Level Agreements</p>
          <h2 className="sla-unified-title">Executive SLA Dashboard</h2>
          <p className="sla-unified-meta">
            Syncal sync pipeline
            <span className="sla-unified-dot">·</span>
            Last 24 hours
            <span className="sla-unified-dot">·</span>
            Updated {updatedLabel}
          </p>
        </div>
        <button type="button" className="sla-btn sla-btn--primary" onClick={refetchAll}>
          Refresh
        </button>
      </header>

      <div className="sla-summary-row">
        <div className="sla-stat sla-stat--ok">
          <span className="sla-stat-n">{summary.compliant}</span>
          <span className="sla-stat-l">Compliant</span>
        </div>
        <div className="sla-stat sla-stat--warn">
          <span className="sla-stat-n">{summary.atRisk}</span>
          <span className="sla-stat-l">At risk</span>
        </div>
        <div className="sla-stat sla-stat--bad">
          <span className="sla-stat-n">{summary.breached}</span>
          <span className="sla-stat-l">Breached</span>
        </div>
        <div className="sla-stat sla-stat--neutral">
          <span className="sla-stat-n">{summary.pending}</span>
          <span className="sla-stat-l">Pending data</span>
        </div>
        <div className="sla-stat sla-stat--neutral">
          <span className="sla-stat-n">{summary.live}</span>
          <span className="sla-stat-l">Live metrics</span>
        </div>
      </div>

      {primary && (
        <div className="sla-hero-row">
          <section
            className={`sla-hero sla-hero--${statusClass(primary.status)}`}
            onClick={() => setSelectedId(primary.id)}
            role="button"
            tabIndex={0}
          >
            <div className="sla-hero-badge">Primary SLA</div>
            <h3>{primary.name}</h3>
            <p className="sla-hero-value">{primary.display_value}</p>
            <p className="sla-hero-target">Target: {primary.target_display}</p>
            <StatusPill status={primary.status} />
            {primary.notes && <p className="sla-hero-note">{primary.notes}</p>}
          </section>
          <section className="sla-panel">
            <DetailPanel metric={selected} />
          </section>
        </div>
      )}

      <section className="sla-charts-grid">
        <article className="sla-panel">
          <header className="sla-panel-head"><h3>Reliability</h3><p>Success, failure rate, and platform uptime</p></header>
          <MiniBarChart metrics={sections[0].metrics} target={100} />
        </article>
        <article className="sla-panel">
          <header className="sla-panel-head"><h3>Latency</h3><p>P50 / P95 / P99 sync duration (ms)</p></header>
          <MiniBarChart metrics={sections[1].metrics} />
        </article>
        <article className="sla-panel">
          <header className="sla-panel-head"><h3>Capacity</h3><p>Syncs, accounts, and calendar coverage</p></header>
          <MiniBarChart metrics={sections[2].metrics} />
        </article>
        <article className="sla-panel">
          <header className="sla-panel-head"><h3>Production SLA targets</h3><p>Recommended production-grade commitments</p></header>
          <ul className="sla-prod-list">
            {slaMetrics.slice(0, 5).map((metric) => (
              <li
                key={metric.id}
                className={selectedId === metric.id ? 'is-on' : ''}
                onClick={() => setSelectedId(metric.id)}
              >
                <span className="sla-prod-name">{metric.name}</span>
                <span className="sla-prod-target">{metric.target_display || '—'}</span>
                <span className="sla-prod-val"><MetricValue metric={metric} className="sla-prod-val-main" /></span>
                <StatusPill status={metric.status} />
              </li>
            ))}
          </ul>
        </article>
      </section>

      {sections.map((section) => {
        const meta = SECTION_META[section.id];
        return (
          <section key={section.id} className="sla-section sla-panel">
            <header className="sla-section-head">
              <div><h3>{meta.label}</h3><p>{meta.desc}</p></div>
              <span className="sla-section-count">{section.metrics.length} metrics</span>
            </header>
            <div className="sla-tiles">
              {section.metrics.map((metric) => (
                <MetricTile
                  key={metric.id}
                  metric={metric}
                  selected={selectedId === metric.id}
                  onSelect={(next) => setSelectedId(next.id)}
                />
              ))}
            </div>
            <MetricsTable
              rows={section.metrics}
              selectedId={selectedId}
              onSelect={(next) => setSelectedId(next.id)}
            />
          </section>
        );
      })}

      <footer className="sla-method sla-panel">
        <h3>Measurement methodology</h3>
        <ul>
          <li>Period: last 24 hours, scoped by the tenant selected in the global header.</li>
          <li><strong>Sync success rate</strong> treats all completed sync operations as successful outcomes.</li>
          <li><strong>Failure rate</strong> uses failed syncs divided by total sync operations.</li>
          <li><strong>P99 latency</strong> is the primary tail-latency SLA; values above 5 000 ms indicate a breach.</li>
        </ul>
        <div className="sla-legend">
          <span><i className="sla-swatch sla-swatch--ok" /> Compliant</span>
          <span><i className="sla-swatch sla-swatch--warn" /> At risk</span>
          <span><i className="sla-swatch sla-swatch--bad" /> Breached</span>
          <span><i className="sla-swatch sla-swatch--pending" /> Pending data</span>
        </div>
      </footer>
    </div>
  );
}
