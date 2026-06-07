function Layer1QuotaFlow() {
  return (
    <div style={{ border: '1px solid var(--separator)', borderRadius: 12, background: 'var(--surface)', padding: '24px 20px 16px', marginBottom: 20 }}>
      <svg viewBox="0 0 720 220" width="100%" style={{ display: 'block', overflow: 'visible' }}>
        <defs>
          <marker id="q-ah" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--fg-tertiary)' }} />
          </marker>
          <marker id="q-err" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--danger)' }} />
          </marker>
        </defs>

        {/* Main Pipeline Nodes */}
        {[
          { label: 'Outbound Job', sub: 'from Cadence', x: 60 },
          { label: 'Daily Limit', sub: 'SQL Atomic Update', x: 210 },
          { label: 'Global RPM', sub: 'Tenant Token Bucket', x: 360 },
          { label: 'Account/User Cap', sub: 'Per-User Bucket', x: 510 },
          { label: 'Upstream API', sub: 'Google/Microsoft', x: 660, accent: true },
        ].map(({ label, sub, x, accent }) => (
          <g key={label}>
            <rect x={x - 55} y={60} width={110} height={44} rx={7}
              style={{ fill: accent ? 'var(--accent-bg)' : 'var(--surface-secondary)', stroke: accent ? 'rgba(0,113,227,0.25)' : 'var(--border)', strokeWidth: 1 }} />
            <text x={x} y={78} textAnchor="middle" style={{ fill: accent ? 'var(--accent)' : 'var(--fg)', fontSize: 11.5, fontWeight: 600, fontFamily: SF }}>{label}</text>
            <text x={x} y={93} textAnchor="middle" style={{ fill: accent ? 'var(--accent)' : 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>{sub}</text>
          </g>
        ))}

        {/* Edges */}
        <line x1={115} y1={82} x2={150} y2={82} stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#q-ah)" />
        <line x1={265} y1={82} x2={300} y2={82} stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#q-ah)" />
        <line x1={415} y1={82} x2={450} y2={82} stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#q-ah)" />
        <line x1={565} y1={82} x2={600} y2={82} stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#q-ah)" />

        {/* Tier Bleed Loop */}
        <path d="M 360 40 C 380 40, 380 60, 360 60 C 340 60, 340 40, 360 40" fill="none" stroke="var(--accent)" strokeWidth="1.2" strokeDasharray="3,3" />
        <text x={360} y={30} textAnchor="middle" style={{ fill: 'var(--accent)', fontSize: 9.5, fontFamily: SF }}>Tier Soft Limit & Bleed</text>

        {/* Failures -> Cadence Retry */}
        <path d="M 210 104 L 210 130" stroke="var(--danger)" strokeWidth="1.2" />
        <path d="M 360 104 L 360 130" stroke="var(--danger)" strokeWidth="1.2" />
        <path d="M 510 104 L 510 130" stroke="var(--danger)" strokeWidth="1.2" />
        <line x1={210} y1={130} x2={510} y2={130} stroke="var(--danger)" strokeWidth="1.2" />
        <path d="M 360 130 C 360 170, 60 170, 60 110" fill="none" stroke="var(--danger)" strokeWidth="1.2" markerEnd="url(#q-err)" strokeDasharray="4,2" />
        <text x={210} y={160} textAnchor="middle" style={{ fill: 'var(--danger)', fontSize: 10, fontWeight: 600, fontFamily: SF }}>Backoff & Retry Loop</text>
      </svg>
    </div>
  );
}
function KafkaCadenceIntegrationFlow() {
  return (
    <div style={{ border: '1px solid var(--separator)', borderRadius: 12, background: 'var(--surface)', padding: '24px 20px 16px', marginBottom: 20, marginTop: 16 }}>
      <svg viewBox="0 0 720 180" width="100%" style={{ display: 'block', overflow: 'visible' }}>
        <defs>
          <marker id="kc-ah" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--fg-tertiary)' }} />
          </marker>
          <marker id="kc-err" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--danger)' }} />
          </marker>
          <marker id="kc-accent" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--accent)' }} />
          </marker>
        </defs>

        {/* Nodes */}
        {[
          { label: 'Kafka Partition', sub: 'Messages: [M1, M2...]', x: 100 },
          { label: 'Cadence Worker',  sub: 'Processing M1', x: 360, accent: true },
          { label: 'Redis Limiter',   sub: 'Layer 1 Quota', x: 620 },
        ].map(({ label, sub, x, accent }) => (
          <g key={label}>
            <rect x={x - 65} y={60} width={130} height={44} rx={7}
              style={{ fill: accent ? 'var(--accent-bg)' : 'var(--surface-secondary)', stroke: accent ? 'rgba(0,113,227,0.25)' : 'var(--border)', strokeWidth: 1 }} />
            <text x={x} y={78} textAnchor="middle" style={{ fill: accent ? 'var(--accent)' : 'var(--fg)', fontSize: 11.5, fontWeight: 600, fontFamily: SF }}>{label}</text>
            <text x={x} y={93} textAnchor="middle" style={{ fill: accent ? 'var(--accent)' : 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>{sub}</text>
          </g>
        ))}

        {/* Kafka -> Cadence */}
        <path d="M 165 72 L 295 72" stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#kc-ah)" />
        <text x={230} y={64} textAnchor="middle" style={{ fill: 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>1. Polls M1</text>

        {/* Cadence -> Redis */}
        <path d="M 425 72 L 555 72" stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#kc-ah)" />
        <text x={490} y={64} textAnchor="middle" style={{ fill: 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>2. Acquire Quota</text>

        {/* Redis -> Cadence (Error) */}
        <path d="M 555 92 L 425 92" stroke="var(--danger)" strokeWidth="1.2" markerEnd="url(#kc-err)" />
        <text x={490} y={106} textAnchor="middle" style={{ fill: 'var(--danger)', fontSize: 10, fontWeight: 600, fontFamily: SF }}>3. Bucket Empty</text>

        {/* Cadence Retry Loop */}
        <path d="M 360 40 C 380 15, 410 15, 390 60" fill="none" stroke="var(--accent)" strokeWidth="1.2" markerEnd="url(#kc-accent)" />
        <text x={395} y={30} textAnchor="start" style={{ fill: 'var(--accent)', fontSize: 10, fontWeight: 600, fontFamily: SF }}>4. Cadence Exponential Backoff</text>

        {/* Cadence -> Kafka (No Commit) */}
        <path d="M 295 92 L 165 92" stroke="var(--danger)" strokeWidth="1.2" strokeDasharray="4,3" markerEnd="url(#kc-err)" />
        <text x={230} y={106} textAnchor="middle" style={{ fill: 'var(--danger)', fontSize: 10, fontWeight: 600, fontFamily: SF }}>5. Offset NOT committed</text>

        {/* Bottom explainer text */}
        <text x={100} y={135} textAnchor="middle" style={{ fill: 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>M2 stays blocked in queue</text>
        <text x={360} y={135} textAnchor="middle" style={{ fill: 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>Worker sleeps & retries M1 later</text>
        <text x={620} y={135} textAnchor="middle" style={{ fill: 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>Wait for token replenish</text>
      </svg>
    </div>
  );
}
import React, { useState, useRef, useEffect } from 'react';

/* ─────────────────────────────────────────────────────────────────────────────
   Design tokens re-used throughout — all CSS vars so dark mode works for free.
───────────────────────────────────────────────────────────────────────────── */
const SF = '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Helvetica Neue", Arial, sans-serif';

/* ─── Code block with copy ───────────────────────────────────────────── */
function Code({ children }) {
  const [copied, setCopied] = useState(false);
  return (
    <div style={{ position: 'relative', marginBottom: 16 }}>
      <pre style={{
        background: 'var(--surface-code, #0d1117)', color: '#e6edf3',
        borderRadius: 8, padding: '14px 16px', fontSize: 12.5,
        fontFamily: 'var(--font-mono, "SF Mono", "Fira Code", monospace)', lineHeight: 1.65,
        overflowX: 'auto', margin: 0, border: '1px solid rgba(255,255,255,0.07)',
      }}><code>{children}</code></pre>
      <button onClick={() => { navigator.clipboard.writeText(children.trim()); setCopied(true); setTimeout(() => setCopied(false), 2000); }}
        style={{
          position: 'absolute', top: 8, right: 8,
          background: 'rgba(255,255,255,0.08)', border: '1px solid rgba(255,255,255,0.12)',
          borderRadius: 5, padding: '3px 8px', cursor: 'pointer',
          fontSize: 11, color: '#8b949e',
          fontFamily: 'var(--font-mono, "SF Mono", monospace)',
        }}>
        {copied ? '✓ copied' : 'copy'}
      </button>
    </div>
  );
}

function Mono({ children }) {
  return (
    <code style={{
      fontFamily: 'var(--font-mono, "SF Mono", monospace)', fontSize: 12,
      background: 'var(--surface-secondary)', padding: '1px 5px',
      borderRadius: 4, color: 'var(--accent)', border: '1px solid var(--separator)',
    }}>{children}</code>
  );
}

const METHOD_COLOR = {
  GET:    { bg: 'rgba(0,200,83,0.10)',  color: '#00c853', border: 'rgba(0,200,83,0.25)'  },
  POST:   { bg: 'rgba(0,122,255,0.10)', color: '#007AFF', border: 'rgba(0,122,255,0.25)' },
  PATCH:  { bg: 'rgba(255,149,0,0.10)', color: '#FF9500', border: 'rgba(255,149,0,0.25)' },
  DELETE: { bg: 'rgba(255,59,48,0.10)', color: '#FF3B30', border: 'rgba(255,59,48,0.25)' },
};
function Method({ m }) {
  const s = METHOD_COLOR[m] || METHOD_COLOR.GET;
  return (
    <span style={{ fontSize: 10, fontWeight: 700, padding: '2px 7px', borderRadius: 4, letterSpacing: '0.06em',
      background: s.bg, color: s.color, border: `1px solid ${s.border}`, flexShrink: 0 }}>{m}</span>
  );
}

function Endpoint({ method, path, desc }) {
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '8px 12px',
      background: 'var(--surface-secondary)', borderRadius: 7, marginBottom: 8,
      border: '1px solid var(--separator)', flexWrap: 'wrap' }}>
      <Method m={method} />
      <code style={{ fontFamily: 'var(--font-mono, "SF Mono", monospace)', fontSize: 12.5, color: 'var(--fg)', flex: 1 }}>{path}</code>
      {desc && <span style={{ fontSize: 12, color: 'var(--fg-tertiary)', flexShrink: 0 }}>{desc}</span>}
    </div>
  );
}

function Section({ id, title, children, badge }) {
  return (
    <section id={id} style={{ marginBottom: 56, scrollMarginTop: 72 }}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 4 }}>
        <h2 style={{ fontSize: 18, fontWeight: 700, color: 'var(--fg)', margin: 0, letterSpacing: -0.3 }}>{title}</h2>
        {badge && <span style={{ fontSize: 10, fontWeight: 700, padding: '2px 7px', borderRadius: 20,
          background: 'var(--accent-bg)', color: 'var(--accent)', letterSpacing: '0.04em', textTransform: 'uppercase' }}>{badge}</span>}
      </div>
      <div style={{ height: 1, background: 'var(--separator)', marginBottom: 22 }} />
      {children}
    </section>
  );
}

function Sub({ title, children }) {
  return (
    <div style={{ marginBottom: 28 }}>
      <h3 style={{ fontSize: 13, fontWeight: 600, color: 'var(--fg)', margin: '0 0 10px', letterSpacing: -0.1 }}>{title}</h3>
      {children}
    </div>
  );
}

function P({ children, style }) {
  return <p style={{ fontSize: 13, color: 'var(--fg-secondary)', lineHeight: 1.75, margin: '0 0 12px', ...style }}>{children}</p>;
}

function Callout({ type = 'info', children }) {
  const styles = {
    info:    { bg: 'rgba(0,122,255,0.07)',  border: 'rgba(0,122,255,0.25)',  icon: 'ℹ', color: 'var(--accent)' },
    warning: { bg: 'var(--warning-bg)',      border: 'rgba(255,149,0,0.3)',   icon: '⚠', color: 'var(--warning-fg)' },
    success: { bg: 'var(--success-bg)',      border: 'rgba(0,200,83,0.3)',    icon: '✓', color: 'var(--success-fg)' },
    danger:  { bg: 'var(--danger-bg)',       border: 'rgba(255,59,48,0.3)',   icon: '!', color: 'var(--danger-fg)' },
  };
  const s = styles[type] || styles.info;
  return (
    <div style={{ background: s.bg, border: `1px solid ${s.border}`, borderRadius: 8,
      padding: '10px 14px', marginBottom: 16, display: 'flex', gap: 10, alignItems: 'flex-start' }}>
      <span style={{ fontSize: 13, color: s.color, flexShrink: 0, marginTop: 1 }}>{s.icon}</span>
      <div style={{ fontSize: 13, color: 'var(--fg-secondary)', lineHeight: 1.65 }}>{children}</div>
    </div>
  );
}

function ParamTable({ rows }) {
  return (
    <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 16 }}>
      <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 12.5 }}>
        <thead>
          <tr style={{ background: 'var(--surface-secondary)', borderBottom: '1px solid var(--separator)' }}>
            {['Field', 'Type', 'Required', 'Description'].map(h => (
              <th key={h} style={{ padding: '8px 12px', textAlign: 'left', fontSize: 11, fontWeight: 600,
                color: 'var(--fg-tertiary)', letterSpacing: '0.04em', textTransform: 'uppercase', whiteSpace: 'nowrap' }}>{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map(([field, type, req, desc], i) => (
            <tr key={field} style={{ borderBottom: i < rows.length - 1 ? '1px solid var(--separator)' : 'none',
              background: i % 2 === 0 ? 'transparent' : 'var(--surface-secondary)' }}>
              <td style={{ padding: '8px 12px' }}><Mono>{field}</Mono></td>
              <td style={{ padding: '8px 12px', color: 'var(--accent)', fontFamily: 'var(--font-mono, "SF Mono", monospace)', fontSize: 11.5 }}>{type}</td>
              <td style={{ padding: '8px 12px' }}>
                <span style={{ fontSize: 10, fontWeight: 700, padding: '2px 6px', borderRadius: 4, letterSpacing: '0.05em',
                  background: req === 'yes' ? 'rgba(255,59,48,0.08)' : 'var(--surface-secondary)',
                  color: req === 'yes' ? '#FF3B30' : 'var(--fg-tertiary)',
                  border: req === 'yes' ? '1px solid rgba(255,59,48,0.2)' : '1px solid var(--separator)',
                }}>{req === 'yes' ? 'required' : 'optional'}</span>
              </td>
              <td style={{ padding: '8px 12px', color: 'var(--fg-secondary)', lineHeight: 1.5 }}>{desc}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/* ─────────────────────────────────────────────────────────────────────────────
   INFOGRAPHIC COMPONENTS
   All SVGs use CSS vars via style= for full dark-mode support.
   viewBox + width="100%" ensures no overflow, no breaks.
───────────────────────────────────────────────────────────────────────────── */

/* ── 1. System Architecture Overview ──────────────────────────────────────── */
function ArchDiagram() {
  return (
    <div style={{
      border: '1px solid var(--separator)', borderRadius: 12,
      background: 'var(--surface)', padding: '28px 24px 20px', marginBottom: 24,
    }}>
      <svg viewBox="0 0 720 228" width="100%" style={{ display: 'block', overflow: 'visible' }}
           aria-label="SynCal system architecture diagram">
        <defs>
          <marker id="ah" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--fg-tertiary)' }} />
          </marker>
          <marker id="ah-accent" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--accent)' }} />
          </marker>
        </defs>

        {/* ── Zone labels (one per zone, no duplicates) ─────────────── */}
        <text x={67} y={14} textAnchor="middle"
          style={{ fill: 'var(--fg-tertiary)', fontSize: 9.5, fontWeight: 700,
            letterSpacing: '0.08em', textTransform: 'uppercase', fontFamily: SF }}>
          Calendar Providers
        </text>
        <text x={358} y={14} textAnchor="middle"
          style={{ fill: 'var(--accent)', fontSize: 9.5, fontWeight: 700,
            letterSpacing: '0.08em', textTransform: 'uppercase', fontFamily: SF }}>
          SynCal Platform
        </text>
        <text x={656} y={14} textAnchor="middle"
          style={{ fill: 'var(--fg-tertiary)', fontSize: 9.5, fontWeight: 700,
            letterSpacing: '0.08em', textTransform: 'uppercase', fontFamily: SF }}>
          Your App
        </text>

        {/* ── Provider boxes ────────────────────────────────────────── */}
        {[
          { label: 'Google Calendar',    y: 26 },
          { label: 'Microsoft Outlook',  y: 66 },
          { label: 'CalDAV / iCloud',    y: 106 },
          { label: 'iCal (.ics feed)',   y: 146 },
        ].map(({ label, y }) => (
          <g key={label}>
            <rect x={0} y={y} width={134} height={28} rx={6}
              style={{ fill: 'var(--surface-secondary)', stroke: 'var(--border)', strokeWidth: 1 }} />
            <text x={67} y={y + 17} textAnchor="middle"
              style={{ fill: 'var(--fg-secondary)', fontSize: 11, fontFamily: SF }}>
              {label}
            </text>
          </g>
        ))}

        {/* ── Webhook arrow: providers → platform ───────────────────── */}
        <line x1={136} y1={100} x2={190} y2={100}
          style={{ stroke: 'var(--fg-tertiary)', strokeWidth: 1.2 }} markerEnd="url(#ah)" />
        <text x={163} y={94} textAnchor="middle"
          style={{ fill: 'var(--fg-tertiary)', fontSize: 9, fontFamily: SF }}>webhooks</text>

        {/* ── Dashed delta-sync arrow: platform → Google/Outlook/CalDAV ── */}
        {/* Ends at y≈80, between Google (cy=40) and Outlook (cy=80) — not iCal */}
        <path d="M 195 110 C 162 110, 162 80, 136 80"
          style={{ stroke: 'var(--fg-tertiary)', strokeWidth: 1, fill: 'none', strokeDasharray: '4,3' }}
          markerEnd="url(#ah)" />
        <text x={157} y={100} textAnchor="middle"
          style={{ fill: 'var(--fg-tertiary)', fontSize: 9, fontFamily: SF }}>delta sync</text>

        {/* ── Platform bounding box ─────────────────────────────────── */}
        <rect x={195} y={22} width={325} height={190} rx={10}
          style={{ fill: 'var(--surface-secondary)', stroke: 'var(--accent)', strokeWidth: 1.5 }} />

        {/* ── Platform internal layer rows ──────────────────────────── */}
        {[
          { label: 'Webhook Ingress Service',          y: 42,  accent: false },
          { label: 'Cloud Pub/Sub Buffer Queue',        y: 76,  accent: false },
          { label: 'Cadence Orchestration + Workers',   y: 110, accent: true  },
          { label: 'Redis · Rate Limiter · Locks',      y: 144, accent: false },
          { label: 'PostgreSQL · Event Cache',          y: 178, accent: false },
        ].map(({ label, y, accent }) => (
          <g key={label}>
            <rect x={212} y={y - 11} width={291} height={24} rx={5}
              style={{
                fill: accent ? 'var(--accent-bg)' : 'var(--surface)',
                stroke: accent ? 'rgba(0,113,227,0.25)' : 'var(--separator)',
                strokeWidth: 1,
              }} />
            <text x={357} y={y + 5} textAnchor="middle"
              style={{ fill: accent ? 'var(--accent)' : 'var(--fg-secondary)', fontSize: 11, fontFamily: SF }}>
              {label}
            </text>
          </g>
        ))}

        {/* ── Arrow: platform → tenant ──────────────────────────────── */}
        <line x1={522} y1={95} x2={594} y2={95}
          style={{ stroke: 'var(--accent)', strokeWidth: 1.5 }} markerEnd="url(#ah-accent)" />
        <text x={558} y={88} textAnchor="middle"
          style={{ fill: 'var(--accent)', fontSize: 9, fontFamily: SF }}>push webhooks</text>

        {/* ── Arrow: tenant → platform (outbound) ──────────────────── */}
        <line x1={594} y1={115} x2={522} y2={115}
          style={{ stroke: 'var(--fg-tertiary)', strokeWidth: 1.2 }} markerEnd="url(#ah)" />
        <text x={558} y={130} textAnchor="middle"
          style={{ fill: 'var(--fg-tertiary)', fontSize: 9, fontFamily: SF }}>write events</text>

        {/* ── Tenant box ───────────────────────────────────────────── */}
        <rect x={596} y={60} width={120} height={80} rx={8}
          style={{ fill: 'var(--surface)', stroke: 'var(--border)', strokeWidth: 1 }} />
        <text x={656} y={92} textAnchor="middle"
          style={{ fill: 'var(--fg)', fontSize: 11.5, fontWeight: 600, fontFamily: SF }}>Your Backend</text>
        <text x={656} y={110} textAnchor="middle"
          style={{ fill: 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>Webhooks · API</text>

      </svg>

      {/* ── Legend ──────────────────────────────────────────────────── */}
      <div style={{ display: 'flex', gap: 20, justifyContent: 'center', marginTop: 8 }}>
        {[
          { color: 'var(--accent)',      dash: false, label: 'Push (real-time webhook)' },
          { color: 'var(--fg-tertiary)', dash: false, label: 'Inbound (provider → SynCal)' },
          { color: 'var(--fg-tertiary)', dash: true,  label: 'Delta sync API call' },
        ].map(({ color, dash, label }) => (
          <div key={label} style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <svg width="28" height="10" style={{ flexShrink: 0 }}>
              <line x1="0" y1="5" x2="28" y2="5"
                stroke={color} strokeWidth="1.5"
                strokeDasharray={dash ? '4,3' : 'none'} />
            </svg>
            <span style={{ fontSize: 11, color: 'var(--fg-tertiary)', fontFamily: SF }}>{label}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
/* ── 1.5 Message Queue & Kafka Architecture ──────────────────────────────── */
function RateLimitFlow() {
  return (
    <div style={{ border: '1px solid var(--separator)', borderRadius: 12, background: 'var(--surface)', padding: '24px 20px 16px', marginBottom: 20 }}>
      <svg viewBox="0 0 720 180" width="100%" style={{ display: 'block', overflow: 'visible' }}>
        <defs>
          <marker id="rl-ah" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--fg-tertiary)' }} />
          </marker>
          <marker id="rl-err" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--danger)' }} />
          </marker>
        </defs>
        {/* Node centers: 60, 210, 360, 510, 660 */}
        {[
          { label: 'Ingress API',  sub: 'HTTP POST', x: 60 },
          { label: 'Layer 2 Limit', sub: 'Tenant/Project/User', x: 210 },
          { label: 'User Queue',   sub: 'Kafka Partition', x: 360, accent: true },
          { label: 'Worker Pull',  sub: 'Cadence Worker', x: 510 },
          { label: 'Layer 1 Quota', sub: 'Provider Rate Limit', x: 660 },
        ].map(({ label, sub, x, accent }) => (
          <g key={label}>
            <rect x={x - 55} y={60} width={110} height={44} rx={7}
              style={{
                fill: accent ? 'var(--accent-bg)' : 'var(--surface-secondary)',
                stroke: accent ? 'rgba(0,113,227,0.25)' : 'var(--border)', strokeWidth: 1
              }} />
            <text x={x} y={78} textAnchor="middle" style={{ fill: accent ? 'var(--accent)' : 'var(--fg)', fontSize: 11.5, fontWeight: 600, fontFamily: SF }}>{label}</text>
            <text x={x} y={93} textAnchor="middle" style={{ fill: accent ? 'var(--accent)' : 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>{sub}</text>
          </g>
        ))}
        {/* Edges */}
        <line x1={115} y1={82} x2={150} y2={82} stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#rl-ah)" />
        <line x1={265} y1={82} x2={300} y2={82} stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#rl-ah)" />
        <line x1={415} y1={82} x2={450} y2={82} stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#rl-ah)" />
        <line x1={565} y1={82} x2={600} y2={82} stroke="var(--fg-tertiary)" strokeWidth="1.2" markerEnd="url(#rl-ah)" />
        {/* Reject 429 */}
        <path d="M 210 104 L 210 130" stroke="var(--danger)" strokeWidth="1.2" markerEnd="url(#rl-err)" />
        <text x={210} y={145} textAnchor="middle" style={{ fill: 'var(--danger)', fontSize: 10, fontWeight: 600, fontFamily: SF }}>HTTP 429</text>
        {/* Retry Loop */}
        <path d="M 660 104 C 660 140, 510 140, 510 110" stroke="var(--danger)" strokeWidth="1.2" fill="none" markerEnd="url(#rl-err)" strokeDasharray="3,3" />
        <text x={585} y={145} textAnchor="middle" style={{ fill: 'var(--danger)', fontSize: 10, fontWeight: 600, fontFamily: SF }}>Backoff & Retry</text>
      </svg>
    </div>
  );
}
function QueueArchitecture() {
  return <RateLimitFlow />;
}

/* ── 2. Numbered step pipeline (reusable) ─────────────────────────────────── */
function StepFlow({ steps, color = 'var(--accent)' }) {
  return (
    <div style={{ marginBottom: 20 }}>
      {steps.map((step, i) => (
        <div key={i} style={{ display: 'flex', gap: 14, alignItems: 'flex-start', marginBottom: 0 }}>
          {/* number + connector line */}
          <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', flexShrink: 0 }}>
            <div style={{
              width: 26, height: 26, borderRadius: '50%',
              background: i === 0 ? color : 'var(--surface-secondary)',
              border: `1.5px solid ${i === 0 ? color : 'var(--border)'}`,
              display: 'flex', alignItems: 'center', justifyContent: 'center',
              fontSize: 11, fontWeight: 700,
              color: i === 0 ? '#fff' : 'var(--fg-tertiary)',
              transition: 'background 0.2s',
              fontFamily: SF,
            }}>{i + 1}</div>
            {i < steps.length - 1 && (
              <div style={{ width: 1, height: 22, background: 'var(--separator)', margin: '2px 0' }} />
            )}
          </div>
          {/* content */}
          <div style={{ paddingBottom: i < steps.length - 1 ? 0 : 0, paddingTop: 3, minWidth: 0 }}>
            <div style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--fg)', lineHeight: 1.4, fontFamily: SF }}>{step.title}</div>
            <div style={{ fontSize: 12, color: 'var(--fg-secondary)', lineHeight: 1.65, marginTop: 2, marginBottom: 8 }}>{step.desc}</div>
          </div>
        </div>
      ))}
    </div>
  );
}

/* ── 3. Event state machine diagram ──────────────────────────────────────── */
function StateMachine() {
  /*
   * Layout (viewBox 0 0 720 310):
   *   Box size: 190 × 52, rx=8
   *   synced          cx=360, cy=36  → rect (265, 20) – (455, 72)
   *   pending_inbound  cx=140, cy=178 → rect ( 45,162) – (235,214)
   *   pending_outbound cx=580, cy=178 → rect (485,162) – (675,214)
   *   conflict        cx=360, cy=278 → rect (265,262) – (455,314) [clipped at 310, last row hidden = fine]
   *
   * Arrow endpoints sit exactly on box edges with a 6px lateral offset
   * so bidirectional pairs are visually separated.
   */
  const W = 190, H = 52;
  const states = [
    { id: 'synced',           label: 'synced',           desc: 'Local = Provider',     cx: 360, cy: 36,  accent: true  },
    { id: 'pending_inbound',  label: 'pending_inbound',  desc: 'Inbound awaiting ack', cx: 140, cy: 178, accent: false },
    { id: 'pending_outbound', label: 'pending_outbound', desc: 'Outbound queued',      cx: 580, cy: 178, accent: false },
    { id: 'conflict',         label: 'conflict',         desc: 'Both sides diverged',  cx: 360, cy: 278, accent: false },
  ];

  /*
   * Arrows drawn as straight lines between box edges.
   * Each pair is offset ±6 px laterally so the two directions don't overlap.
   *
   *  synced(bottom-left)  → pending_inbound(top-right):  (354,72)→(229,162)
   *  pending_inbound(top-right) → synced(bottom-left):   (220,162)→(345,72)
   *
   *  synced(bottom-right) → pending_outbound(top-left):  (366,72)→(491,162)
   *  pending_outbound(top-left) → synced(bottom-right):  (500,162)→(375,72)
   *
   *  pending_inbound(bottom)  → conflict(top-left):      (180,214)→(310,262)
   *  pending_outbound(bottom) → conflict(top-right):     (540,214)→(410,262)
   */
  const arrows = [
    { d: 'M 354 72 L 229 162', label: 'provider change', lx: 270, ly: 107 },
    { d: 'M 220 162 L 345 72', label: 'tenant ack',      lx: 258, ly: 126 },
    { d: 'M 366 72 L 491 162', label: 'tenant write',    lx: 450, ly: 107 },
    { d: 'M 500 162 L 375 72', label: 'provider confirms', lx: 461, ly: 126 },
    { d: 'M 180 214 L 310 262', label: 'both changed',   lx: 224, ly: 248 },
    { d: 'M 540 214 L 410 262', label: 'both changed',   lx: 496, ly: 248 },
  ];

  return (
    <div style={{ border: '1px solid var(--separator)', borderRadius: 12, background: 'var(--surface)', padding: '24px 20px 16px', marginBottom: 20 }}>
      <svg viewBox="0 0 720 310" width="100%" style={{ display: 'block', overflow: 'visible' }}>
        <defs>
          <marker id="sm-ah" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--fg-tertiary)' }} />
          </marker>
        </defs>

        {states.map(({ id, label, desc, cx, cy, accent }) => (
          <g key={id}>
            <rect x={cx - W / 2} y={cy - 16} width={W} height={H} rx={8}
              style={{
                fill: accent ? 'var(--accent-bg)' : 'var(--surface-secondary)',
                stroke: accent ? 'var(--accent)' : 'var(--border)',
                strokeWidth: accent ? 1.5 : 1,
              }} />
            <text x={cx} y={cy + 8} textAnchor="middle"
              style={{ fill: accent ? 'var(--accent)' : 'var(--fg)', fontSize: 11.5, fontWeight: 600, fontFamily: SF }}>
              {label}
            </text>
            <text x={cx} y={cy + 26} textAnchor="middle"
              style={{ fill: 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>
              {desc}
            </text>
          </g>
        ))}

        {arrows.map((a, i) => (
          <g key={i}>
            <path d={a.d} style={{ stroke: 'var(--fg-tertiary)', strokeWidth: 1.1, fill: 'none' }} markerEnd="url(#sm-ah)" />
            <text x={a.lx} y={a.ly} textAnchor="middle"
              style={{ fill: 'var(--fg-tertiary)', fontSize: 9.5, fontFamily: SF }}>
              {a.label}
            </text>
          </g>
        ))}
      </svg>
    </div>
  );
}

/* ── 4. Provider capability matrix ───────────────────────────────────────── */
function CapabilityGrid() {
  const providers = ['Google', 'Outlook', 'CalDAV', 'iCal'];
  const features = [
    { label: 'Inbound sync',        vals: [true, true, true, true]   },
    { label: 'Outbound sync',       vals: [true, true, true, false]  },
    { label: 'Push webhooks',       vals: [true, true, false, false] },
    { label: 'Delta sync tokens',   vals: [true, true, true, false]  },
    { label: 'RRULE recurrence',    vals: [true, true, true, true]   },
    { label: 'OAuth 2.0',           vals: [true, true, false, false] },
    { label: 'Basic auth',          vals: [false, false, true, false] },
    { label: 'Full event body',     vals: [true, false, true, true]  },
    { label: 'Attendee sync',       vals: [true, true, true, false]  },
    { label: 'All-day events',      vals: [true, true, true, true]   },
    { label: 'Conference URL',      vals: [true, true, false, false] },
  ];

  return (
    <div style={{ border: '1px solid var(--separator)', borderRadius: 10, overflow: 'hidden', marginBottom: 20 }}>
      {/* Header */}
      <div style={{ display: 'grid', gridTemplateColumns: '1fr repeat(4, 90px)', background: 'var(--surface-secondary)', borderBottom: '1px solid var(--separator)' }}>
        <div style={{ padding: '9px 14px', fontSize: 11, fontWeight: 700, color: 'var(--fg-tertiary)', letterSpacing: '0.05em', textTransform: 'uppercase' }}>Feature</div>
        {providers.map(p => (
          <div key={p} style={{ padding: '9px 8px', textAlign: 'center', fontSize: 11, fontWeight: 700, color: 'var(--fg-secondary)', letterSpacing: '0.02em' }}>{p}</div>
        ))}
      </div>
      {/* Rows */}
      {features.map(({ label, vals }, i) => (
        <div key={label} style={{ display: 'grid', gridTemplateColumns: '1fr repeat(4, 90px)',
          borderBottom: i < features.length - 1 ? '1px solid var(--separator)' : 'none',
          background: i % 2 === 0 ? 'transparent' : 'var(--surface-secondary)' }}>
          <div style={{ padding: '9px 14px', fontSize: 12.5, color: 'var(--fg-secondary)' }}>{label}</div>
          {vals.map((v, j) => (
            <div key={j} style={{ padding: '9px 8px', textAlign: 'center', fontSize: 14,
              color: v ? 'var(--success-fg)' : 'var(--fg-tertiary)' }}>
              {v ? '●' : '○'}
            </div>
          ))}
        </div>
      ))}
      {/* Legend */}
      <div style={{ display: 'flex', gap: 18, padding: '8px 14px', borderTop: '1px solid var(--separator)', background: 'var(--surface-secondary)' }}>
        {[['●', 'var(--success-fg)', 'Supported'], ['○', 'var(--fg-tertiary)', 'Not available']].map(([icon, color, lbl]) => (
          <div key={lbl} style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <span style={{ fontSize: 13, color }}>{icon}</span>
            <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>{lbl}</span>
          </div>
        ))}
      </div>
    </div>
  );
}

/* ── 5. Rate limit tier allocation bar ───────────────────────────────────── */
function TierBar({ bootstrapped = false }) {
  const tiers = bootstrapped
    ? [
        { label: 'Incremental Sync', pct: 50, color: 'var(--accent)' },
        { label: 'User Triggered',   pct: 50, color: 'var(--success)' },
      ]
    : [
        { label: 'Initial Sync',     pct: 30, color: '#FF9500' },
        { label: 'Incremental Sync', pct: 20, color: 'var(--accent)' },
        { label: 'User Triggered',   pct: 50, color: 'var(--success)' },
      ];

  return (
    <div style={{ marginBottom: 20 }}>
      {/* Bar */}
      <div style={{ display: 'flex', height: 32, borderRadius: 8, overflow: 'hidden', border: '1px solid var(--separator)' }}>
        {tiers.map(({ label, pct, color }) => (
          <div key={label} style={{ width: `${pct}%`, background: color, display: 'flex', alignItems: 'center',
            justifyContent: 'center', transition: 'width 0.3s' }}>
            {pct >= 20 && (
              <span style={{ fontSize: 10.5, fontWeight: 700, color: '#fff', letterSpacing: '0.03em', fontFamily: SF }}>
                {pct}%
              </span>
            )}
          </div>
        ))}
      </div>
      {/* Labels */}
      <div style={{ display: 'flex', gap: 16, marginTop: 10, flexWrap: 'wrap' }}>
        {tiers.map(({ label, pct, color }) => (
          <div key={label} style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <div style={{ width: 10, height: 10, borderRadius: 3, background: color, flexShrink: 0 }} />
            <span style={{ fontSize: 12, color: 'var(--fg-secondary)', fontFamily: SF }}>
              <strong style={{ color: 'var(--fg)' }}>{pct}%</strong> {label}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

/* ── 6. Encryption layers visual ─────────────────────────────────────────── */
function EncryptionStack() {
  const layers = [
    {
      what: 'OAuth Refresh Tokens',
      where: 'accounts.encrypted_credentials',
      how: 'AES-256-GCM · envelope encrypted',
      color: 'var(--accent)',
    },
    {
      what: 'Tenant OAuth Client Secrets',
      where: 'tenant_oauth_configs.encrypted_client_secret',
      how: 'AES-256-GCM · per-row nonce',
      color: '#FF9500',
    },
    {
      what: 'Webhook Signing Secrets',
      where: 'tenant_webhooks.encrypted_signing_secret',
      how: 'AES-256-GCM · startup migration',
      color: 'var(--success)',
    },
    {
      what: 'Delivery Log Snapshots',
      where: 'webhook_delivery_log.signing_secret_snapshot',
      how: 'AES-256-GCM · hex-encoded TEXT',
      color: '#5ac8fa',
    },
  ];

  return (
    <div style={{ marginBottom: 20 }}>
      {layers.map(({ what, where, how, color }, i) => (
        <div key={what} style={{
          display: 'grid', gridTemplateColumns: '3px 1fr auto',
          gap: 0, marginBottom: 0,
        }}>
          {/* Color stripe */}
          <div style={{
            background: color, borderRadius: i === 0 ? '4px 4px 0 0' : i === layers.length - 1 ? '0 0 4px 4px' : 0,
            width: 3,
          }} />
          {/* Content */}
          <div style={{
            padding: '11px 16px',
            background: 'var(--surface-secondary)',
            borderTop: i === 0 ? '1px solid var(--separator)' : 'none',
            borderBottom: '1px solid var(--separator)',
            borderRight: '1px solid var(--separator)',
            borderRadius: i === 0 ? '0 8px 0 0' : i === layers.length - 1 ? '0 0 8px 0' : 0,
          }}>
            <div style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--fg)', marginBottom: 2 }}>{what}</div>
            <div style={{ fontSize: 11.5, color: 'var(--fg-tertiary)', fontFamily: 'var(--font-mono, "SF Mono", monospace)' }}>{where}</div>
          </div>
          {/* Method badge */}
          <div style={{
            padding: '11px 14px',
            background: 'var(--surface-secondary)',
            borderTop: i === 0 ? '1px solid var(--separator)' : 'none',
            borderBottom: '1px solid var(--separator)',
            borderRight: '1px solid var(--separator)',
            borderRadius: i === 0 ? '0 8px 0 0' : i === layers.length - 1 ? '0 0 8px 0' : 0,
            display: 'flex', alignItems: 'center',
          }}>
            <span style={{ fontSize: 11, color: 'var(--fg-tertiary)', whiteSpace: 'nowrap' }}>{how}</span>
          </div>
        </div>
      ))}
      <div style={{ marginTop: 10, display: 'flex', alignItems: 'center', gap: 8 }}>
        <div style={{ width: 10, height: 10, borderRadius: '50%', background: 'var(--fg-tertiary)', flexShrink: 0 }} />
        <span style={{ fontSize: 12, color: 'var(--fg-tertiary)' }}>
          Master key loaded from <Mono>SYNCAL_MASTER_KEY</Mono> env var — panics in production if absent.
        </span>
      </div>
    </div>
  );
}

/* ── 7. Webhook delivery reliability flow ───────────────────────────────── */
function WebhookFlow() {
  return (
    <div style={{ border: '1px solid var(--separator)', borderRadius: 12, background: 'var(--surface)', padding: '24px 20px 16px', marginBottom: 20 }}>
      <svg viewBox="0 0 720 140" width="100%" style={{ display: 'block', overflow: 'visible' }}>
        <defs>
          <marker id="wf-ah" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--fg-tertiary)' }} />
          </marker>
          <marker id="wf-ok" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--success)' }} />
          </marker>
          <marker id="wf-err" markerWidth="7" markerHeight="7" refX="6" refY="3.5" orient="auto">
            <path d="M1,1 L6,3.5 L1,6 Z" style={{ fill: 'var(--danger)' }} />
          </marker>
        </defs>

        {/*
         * Node centers: 60, 210, 360, 510, 660
         * Box width 110px → left edges: 5, 155, 305, 455, 605
         *                    right edges: 115, 265, 415, 565, 715
         * Fits cleanly in 720px viewBox with 5px margin each side.
         */}
        {[
          { label: 'Dispatch',     sub: 'DispatchToTenant()', x: 60 },
          { label: 'Deliver',      sub: 'HTTP POST',          x: 210 },
          { label: 'Success',      sub: 'HTTP 2xx',           x: 360, ok: true },
          { label: 'Retry Queue',  sub: 'pending · next_retry_at', x: 510 },
          { label: 'Circuit Open', sub: 'after 10 failures',  x: 660, danger: true },
        ].map(({ label, sub, x, ok, danger }) => (
          <g key={label}>
            <rect x={x - 55} y={44} width={110} height={44} rx={7}
              style={{
                fill: ok ? 'var(--success-bg)' : danger ? 'var(--danger-bg)' : 'var(--surface-secondary)',
                stroke: ok ? 'rgba(40,167,69,0.3)' : danger ? 'rgba(220,53,69,0.3)' : 'var(--border)',
                strokeWidth: 1,
              }} />
            <text x={x} y={63} textAnchor="middle"
              style={{ fill: ok ? 'var(--success-fg)' : danger ? 'var(--danger-fg)' : 'var(--fg)', fontSize: 11.5, fontWeight: 600, fontFamily: SF }}>
              {label}
            </text>
            <text x={x} y={80} textAnchor="middle"
              style={{ fill: 'var(--fg-tertiary)', fontSize: 10, fontFamily: SF }}>
              {sub}
            </text>
          </g>
        ))}

        {/* ── Arrows ───────────────────────────────────────────────── */}
        {/* Dispatch → Deliver */}
        <line x1={117} y1={66} x2={153} y2={66}
          style={{ stroke: 'var(--fg-tertiary)', strokeWidth: 1.2 }} markerEnd="url(#wf-ah)" />

        {/* Deliver → Success (2xx path) */}
        <line x1={267} y1={58} x2={303} y2={58}
          style={{ stroke: 'var(--success)', strokeWidth: 1.2 }} markerEnd="url(#wf-ok)" />
        <text x={285} y={51} textAnchor="middle"
          style={{ fill: 'var(--success-fg)', fontSize: 9.5, fontFamily: SF }}>200 OK</text>

        {/* Deliver → Retry (fail path curves below nodes) */}
        <path d="M 210 90 C 210 118, 510 118, 510 90"
          style={{ stroke: 'var(--danger)', strokeWidth: 1.2, fill: 'none' }} markerEnd="url(#wf-err)" />
        <text x={360} y={128} textAnchor="middle"
          style={{ fill: 'var(--danger-fg)', fontSize: 9.5, fontFamily: SF }}>4xx / 5xx / timeout → backoff 30s → 1m → 2m → 4m</text>

        {/* Retry → Circuit (dashed, after 10 consecutive failures) */}
        <line x1={567} y1={66} x2={603} y2={66}
          style={{ stroke: 'var(--fg-tertiary)', strokeWidth: 1.2, strokeDasharray: '4,3' }} markerEnd="url(#wf-ah)" />
        <text x={585} y={59} textAnchor="middle"
          style={{ fill: 'var(--fg-tertiary)', fontSize: 9, fontFamily: SF }}>≥10 failures</text>

        {/* ── Pool cap label above Dispatch ─────────────────────────── */}
        <text x={60} y={22} textAnchor="middle"
          style={{ fill: 'var(--fg-tertiary)', fontSize: 9.5, fontFamily: SF }}>Pool: 200 workers</text>
        <line x1={60} y1={26} x2={60} y2={42}
          style={{ stroke: 'var(--separator)', strokeWidth: 1 }} />
      </svg>

      {/* Legend strip */}
      <div style={{ display: 'flex', gap: 20, flexWrap: 'wrap', marginTop: 4 }}>
        {[
          ['var(--success)', 'Delivered — resets circuit & failure count'],
          ['var(--danger)', 'Failed — exponential retry, max 5 attempts'],
          ['var(--fg-tertiary)', '10 consecutive failures → circuit open → no deliveries'],
        ].map(([color, label]) => (
          <div key={label} style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <div style={{ width: 8, height: 8, borderRadius: '50%', background: color, flexShrink: 0 }} />
            <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>{label}</span>
          </div>
        ))}
      </div>
    </div>
  );
}

/* ── 8. Sync direction visual ─────────────────────────────────────────────── */
function SyncDirectionGrid() {
  const dirs = [
    { d: 'inbound',  arrow: '←', from: 'Provider', to: 'SynCal', desc: 'Read-only mirror. Provider changes pulled in. You cannot write events back.', safe: true },
    { d: 'outbound', arrow: '→', from: 'SynCal', to: 'Provider', desc: 'Write-only. Events you create are pushed to the provider. Inbound sync disabled.', safe: false },
    { d: 'both',     arrow: '↔', from: 'Provider', to: 'SynCal', desc: 'Bidirectional. Full two-way sync with hash-based conflict detection.', safe: false },
    { d: 'none',     arrow: '—', from: '', to: '', desc: 'Sync paused. Calendar stays connected; no events flow in either direction.', safe: false },
  ];

  return (
    <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, marginBottom: 20 }}>
      {dirs.map(({ d, arrow, from, to, desc }) => (
        <div key={d} style={{ border: '1px solid var(--separator)', borderRadius: 9, padding: '14px 16px', background: 'var(--surface-secondary)' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 6 }}>
            <Mono>{d}</Mono>
            <span style={{ fontSize: 15, color: 'var(--accent)' }}>{arrow}</span>
          </div>
          <p style={{ fontSize: 12, color: 'var(--fg-secondary)', margin: 0, lineHeight: 1.6 }}>{desc}</p>
        </div>
      ))}
    </div>
  );
}

/* ── 9. Edge case card ────────────────────────────────────────────────────── */
function EdgeCard({ n, title, cause, fix, accent, code }) {
  // accent is a raw hex/color string so we can compute a tinted background
  return (
    <div style={{
      display: 'grid', gridTemplateColumns: '3px 1fr',
      marginBottom: 10, borderRadius: 8, overflow: 'hidden',
      border: '1px solid var(--separator)',
    }}>
      <div style={{ background: accent, flexShrink: 0 }} />
      <div style={{ padding: '12px 16px', background: 'var(--surface-secondary)' }}>
        <div style={{ display: 'flex', alignItems: 'flex-start', gap: 8, marginBottom: 5 }}>
          <span style={{
            fontSize: 10, fontWeight: 800, padding: '2px 6px', borderRadius: 20, flexShrink: 0,
            background: 'var(--surface)', color: accent,
            border: `1px solid ${accent}55`, letterSpacing: '0.03em', fontFamily: SF, lineHeight: 1.5,
          }}>{n}</span>
          <span style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--fg)', fontFamily: SF, lineHeight: 1.5 }}>{title}</span>
        </div>
        <div style={{ fontSize: 12, color: 'var(--fg-secondary)', lineHeight: 1.65, marginBottom: 3 }}>
          <span style={{ color: '#FF9500', fontWeight: 600 }}>Gap · </span>{cause}
        </div>
        <div style={{ fontSize: 12, color: 'var(--fg-secondary)', lineHeight: 1.65, marginBottom: code ? 10 : 0 }}>
          <span style={{ color: 'var(--success-fg)', fontWeight: 600 }}>Fix · </span>{fix}
        </div>
        {code && <Code>{code}</Code>}
      </div>
    </div>
  );
}

/* ─────────────────────────────────────────────────────────────────────────────
   NAVIGATION
───────────────────────────────────────────────────────────────────────────── */
const NAV = [
  { group: 'Architecture', items: [
    { id: 'overview',   label: 'System Overview' },
    { id: 'inbound',    label: 'Inbound Sync' },
    { id: 'outbound',   label: 'Outbound Sync' },
    { id: 'conflicts',  label: 'Conflict Resolution' },
  ]},
  { group: 'Providers', items: [
    { id: 'providers',  label: 'Provider Comparison' },
    { id: 'google',     label: 'Google Calendar' },
    { id: 'outlook',    label: 'Microsoft Outlook' },
    { id: 'caldav-ical', label: 'CalDAV & iCal' },
  ]},
  { group: 'Reliability', items: [
    { id: 'webhook-delivery', label: 'Webhook Delivery' },
    { id: 'rate-limiting',    label: 'Rate Limiting' },
    { id: 'message-queue',    label: 'Message Queue & Kafka' },
    { id: 'security',         label: 'Security Model' },
    { id: 'edge-cases',       label: 'Edge Cases' },
  ]},
  { group: 'API Reference', items: [
    { id: 'auth',        label: 'Authentication' },
    { id: 'api-limits',  label: 'Rate Limits' },
    { id: 'connect',     label: 'Connect a Calendar' },
    { id: 'import',      label: 'Token Import' },
    { id: 'accounts',    label: 'Accounts & Calendars' },
    { id: 'events',      label: 'Events' },
    { id: 'direction',   label: 'Sync Direction' },
    { id: 'force-sync',  label: 'Force Sync' },
    { id: 'outbound-wh', label: 'Outbound Webhooks' },
    { id: 'inbound-wh',  label: 'Inbound Push' },
  ]},
];

/* ─────────────────────────────────────────────────────────────────────────────
   MAIN PAGE
───────────────────────────────────────────────────────────────────────────── */
export default function Docs() {
  const [active, setActive] = useState('overview');
  const allNavItems = NAV.flatMap(g => g.items);

  useEffect(() => {
    const TOPBAR_H = 72;
    const handler = () => {
      const sections = allNavItems.map(n => document.getElementById(n.id)).filter(Boolean);
      let current = sections[0]?.id ?? 'overview';
      for (const s of sections) {
        if (s.getBoundingClientRect().top <= TOPBAR_H + 4) current = s.id;
      }
      setActive(current);
    };
    window.addEventListener('scroll', handler, { passive: true });
    return () => window.removeEventListener('scroll', handler);
  }, []);

  const scrollTo = (id) => {
    document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    setActive(id);
  };

  return (
    <div style={{ display: 'flex', gap: 0, height: '100%', minHeight: 0 }}>

      {/* ── Left nav ──────────────────────────────────────────────────── */}
      <nav style={{
        width: 200, flexShrink: 0, borderRight: '1px solid var(--separator)',
        padding: '4px 0 24px', overflowY: 'auto',
        position: 'sticky', top: 52, alignSelf: 'flex-start', maxHeight: 'calc(100vh - 52px)',
      }}>
        {NAV.map(({ group, items }) => (
          <div key={group} style={{ marginBottom: 4 }}>
            <div style={{ fontSize: 9.5, fontWeight: 700, letterSpacing: '0.08em', textTransform: 'uppercase',
              color: 'var(--fg-tertiary)', padding: '12px 16px 5px' }}>{group}</div>
            {items.map(n => (
              <button key={n.id} onClick={() => scrollTo(n.id)} style={{
                display: 'block', width: '100%', textAlign: 'left',
                padding: '5px 16px', fontSize: 12.5, border: 'none', cursor: 'pointer',
                background: active === n.id ? 'var(--accent-bg)' : 'transparent',
                color: active === n.id ? 'var(--accent)' : 'var(--fg-secondary)',
                fontWeight: active === n.id ? 600 : 400,
                borderLeft: active === n.id ? '2px solid var(--accent)' : '2px solid transparent',
                transition: 'all 0.1s',
              }}>{n.label}</button>
            ))}
          </div>
        ))}
      </nav>

      {/* ── Content ───────────────────────────────────────────────────── */}
      <div style={{ flex: 1, overflowY: 'auto', padding: '0 40px 80px 40px', minWidth: 0 }}>
        <div style={{ maxWidth: 760, margin: '0 auto', paddingTop: 6 }}>

          {/* ════════════════════════════════════════════════════════════
              ARCHITECTURE SECTIONS
          ═════════════════════════════════════════════════════════════ */}

          {/* ── System Overview ──────────────────────────────────────── */}
          <Section id="overview" title="System Overview" badge="Architecture">
            <P>
              SynCal is a multi-tenant calendar synchronisation platform that keeps your application's
              view of user calendars in near real-time sync with Google Calendar, Microsoft Outlook,
              CalDAV servers, and static iCal feeds — without your backend ever touching OAuth tokens
              or making provider API calls directly.
            </P>
            <P>
              The platform decouples the three concerns of calendar infrastructure: <strong>ingestion</strong>{' '}
              (receiving push notifications from providers), <strong>orchestration</strong> (durable workflow
              management via Cadence), and <strong>delivery</strong> (pushing structured events to your backend
              via signed webhooks or pull API).
            </P>

            <ArchDiagram />

            <Sub title="Core components">
              {[
                { name: 'Webhook Ingress Service', desc: 'Stateless Go service that receives HTTPS push notifications from providers, verifies HMAC signatures, and immediately publishes to Cloud Pub/Sub — responding 200 OK within milliseconds.' },
                { name: 'Cloud Pub/Sub Queue', desc: 'Absorbs webhook spikes during business-hours bursts. Decouples ingress throughput from sync worker capacity.' },
                { name: 'Cadence Orchestration + Workers', desc: 'Each calendar runs as a long-lived, durable CalendarSyncWorkflow. Workers execute sync activities with automatic retry, heartbeat, and ContinueAsNew history management.' },
                { name: 'PostgreSQL Event Cache', desc: 'Normalized, indexed event store. Reads are always served from this cache — no provider API call required on GET requests. Partitioned by tenant_id for isolation.' },
                { name: 'Redis (Rate Limits + Locks)', desc: 'Sliding-window token buckets enforce per-tenant per-provider API quotas. Redlock prevents concurrent syncs for the same calendar across worker pods.' },
              ].map(({ name, desc }) => (
                <div key={name} style={{ display: 'flex', gap: 12, marginBottom: 14 }}>
                  <div style={{ width: 3, background: 'var(--accent)', borderRadius: 2, flexShrink: 0, marginTop: 3 }} />
                  <div>
                    <div style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--fg)', marginBottom: 2 }}>{name}</div>
                    <div style={{ fontSize: 12, color: 'var(--fg-secondary)', lineHeight: 1.65 }}>{desc}</div>
                  </div>
                </div>
              ))}
            </Sub>
          </Section>

          {/* ── Inbound Sync ─────────────────────────────────────────── */}
          <Section id="inbound" title="Inbound Sync">
            <P>
              Inbound sync keeps SynCal's event cache current with the provider's state. It is always
              active regardless of the calendar's <Mono>sync_direction</Mono> setting. The primary path
              is push-based (webhooks); polling is a safety fallback that fires every 6 hours.
            </P>

            <Sub title="Push-based path (Google & Outlook)">
              <StepFlow steps={[
                { title: 'Provider fires a push notification', desc: 'Google (via a Watch channel) or Outlook (via a Graph subscription) sends an HTTPS POST to the SynCal ingress endpoint when any calendar change occurs. The payload contains no event data — only the calendar ID.' },
                { title: 'Ingress verifies and enqueues', desc: 'The ingress service verifies the HMAC signature (Google: X-Goog-Channel-Token; Outlook: clientState). The notification is published to Cloud Pub/Sub and a 200 OK is returned within ~5 ms.' },
                { title: 'Signal triggers the Cadence workflow', desc: 'The Pub/Sub consumer reads the message and calls Cadence SignalWorkflow for the matching CalendarSyncWorkflow. Rapid-fire signals are coalesced — N queued signals trigger exactly one sync activity.' },
                { title: 'Delta fetch from provider', desc: 'The sync worker fetches only changed events using the stored sync token (Google nextSyncToken) or delta link (Outlook @odata.deltaLink). A 410 Gone response triggers a full resync with pending_outbound events preserved.' },
                { title: 'Canonical hash check', desc: 'Each fetched event is normalized to its canonical form (title, times, attendees, RRULE) and SHA-256 hashed. If the hash matches last_outbound_hash, the change is an echo of a tenant write — it is silently suppressed.' },
                { title: 'Upsert and tenant notification', desc: 'Changed events are upserted into PostgreSQL. A signed webhook is dispatched to all tenant endpoints subscribed to event.inbound.created / updated / deleted.' },
              ]} />
            </Sub>

            <Sub title="Polling fallback (CalDAV, iCal, and 6-hour safety timer)">
              <P>
                CalDAV and iCal providers have no webhook support. Their <Mono>CalendarSyncWorkflow</Mono>{' '}
                relies entirely on Cadence's built-in timer, which fires a sync activity every 6 hours.
                Google and Outlook calendars run the same 6-hour timer as a safety net — if a webhook
                subscription lapses silently, no changes are missed for longer than 6 hours.
              </P>
              <P>
                CalDAV uses RFC 6578 <Mono>sync-collection</Mono> REPORT requests with a stored{' '}
                <Mono>sync-token</Mono> for incremental fetches. iCal feeds send a conditional GET with{' '}
                <Mono>If-None-Match</Mono> / <Mono>If-Modified-Since</Mono> headers — the worker skips
                parsing entirely on a <Mono>304 Not Modified</Mono> response.
              </P>
            </Sub>

            <Sub title="Subscription renewal">
              <P>
                A separate <Mono>WebhookRenewalWorkflow</Mono> runs per calendar and sleeps for{' '}
                <strong>36 hours</strong>. On wake it renews the provider subscription before expiry:
              </P>
              <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 16 }}>
                {[
                  ['Provider', 'Max TTL', 'Renewal at', 'Safety margin'],
                  ['Google Calendar', '7 days', '36 h', '~5.5 days'],
                  ['Microsoft Graph', '~72 hours', '36 h', '~36 hours'],
                ].map((row, i, arr) => (
                  <div key={row[0]} style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr 1fr',
                    padding: '9px 14px', fontSize: 12.5,
                    borderBottom: i < arr.length - 1 ? '1px solid var(--separator)' : 'none',
                    background: i === 0 ? 'var(--surface-secondary)' : 'transparent' }}>
                    {row.map((cell, j) => (
                      <span key={j} style={{ fontWeight: i === 0 ? 700 : j === 0 ? 600 : 400,
                        color: i === 0 ? 'var(--fg-tertiary)' : j === 3 ? 'var(--success-fg)' : 'var(--fg-secondary)',
                        fontSize: i === 0 ? 11 : 12.5,
                        letterSpacing: i === 0 ? '0.04em' : 0,
                        textTransform: i === 0 ? 'uppercase' : 'none' }}>{cell}</span>
                    ))}
                  </div>
                ))}
              </div>
              <P>
                If the renewal activity fails all retries, the sync workflow receives a{' '}
                <Mono>watch-revoked</Mono> signal, re-registers the subscription immediately, and
                performs a full resync to catch any missed changes.
              </P>
            </Sub>
          </Section>

          {/* ── Outbound Sync ────────────────────────────────────────── */}
          <Section id="outbound" title="Outbound Sync">
            <P>
              Outbound sync pushes events created or updated through the SynCal API to the connected
              provider calendar. It requires the calendar's <Mono>sync_direction</Mono> to be{' '}
              <Mono>outbound</Mono> or <Mono>both</Mono>.
            </P>

            <StepFlow color="#FF9500" steps={[
              { title: 'Tenant calls the Events API', desc: 'POST / PATCH / DELETE on /v1/calendars/:id/events. The request is validated, rate-checked, and a canonical hash of the payload is computed.' },
              { title: 'Idempotency check', desc: 'If the canonical hash matches last_outbound_hash for this event, the write is a no-op and the tenant receives 200 OK without a provider call. Saves rate limit budget.' },
              { title: 'Kafka message enqueued', desc: 'The API publishes an OutboundEventMessage (create / update / delete) to the Kafka topic with a unique job_id for deduplication.' },
              { title: 'Outbound Cadence workflow', desc: 'A separate OutboundSyncWorkflow picks up the message, resolves the access token, checks tiered rate limits, and calls the provider API.' },
              { title: 'Staleness guard', desc: 'If last_inbound_at > job.EnqueuedAt, the provider changed the event after the tenant enqueued the write. The outbound is dropped to preserve the newer inbound version.' },
              { title: 'DB update + tenant webhook', desc: 'On success, the provider_event_id, etag, and last_outbound_hash are saved. An event.created / event.updated / event.deleted webhook fires to all tenant endpoints via the bounded delivery pool.' },
            ]} />

            <Callout type="info">
              All outbound operations go through Cadence's durable retry machinery — up to 5 attempts
              with exponential backoff (2 s → 32 s). After all retries, the job is written to the Dead
              Letter Queue where it can be inspected and replayed from the admin console.
            </Callout>
          </Section>

          {/* ── Conflict Resolution ──────────────────────────────────── */}
          <Section id="conflicts" title="Conflict Resolution">
            <P>
              SynCal tracks three canonical SHA-256 hashes per event to detect and suppress false
              conflicts without blocking legitimate concurrent edits.
            </P>

            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: 10, marginBottom: 20 }}>
              {[
                { field: 'canonical_hash', desc: 'Current content in the cache', color: 'var(--fg)' },
                { field: 'last_inbound_hash', desc: 'Last version accepted from provider', color: 'var(--accent)' },
                { field: 'last_outbound_hash', desc: 'Last version pushed by tenant', color: '#FF9500' },
              ].map(({ field, desc, color }) => (
                <div key={field} style={{ border: '1px solid var(--separator)', borderRadius: 8, padding: '12px 14px', background: 'var(--surface-secondary)' }}>
                  <div style={{ fontSize: 11, fontFamily: 'var(--font-mono, "SF Mono", monospace)', color, fontWeight: 600, marginBottom: 4 }}>{field}</div>
                  <div style={{ fontSize: 11.5, color: 'var(--fg-secondary)', lineHeight: 1.55 }}>{desc}</div>
                </div>
              ))}
            </div>

            <Sub title="State machine">
              <StateMachine />
            </Sub>

            <Sub title="Echo suppression">
              <P>
                When an inbound sync arrives and the incoming canonical hash equals{' '}
                <Mono>last_outbound_hash</Mono>, the change is classified as an echo of a tenant
                write that the provider is reflecting back. The event stays in <Mono>synced</Mono>{' '}
                state and no tenant webhook fires — preventing infinite notification loops.
              </P>
            </Sub>

            <Sub title="Conflict resolution strategies">
              <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 16 }}>
                {[
                  ['Strategy', 'Behaviour'],
                  ['provider_wins', 'Overwrite local with provider version. No outbound push.'],
                  ['local_wins', 'Push tenant version to provider, overwrite provider copy.'],
                  ['last_write_wins', 'Compare updated_at timestamps; apply the newer version.'],
                  ['manual', 'Surface diff to tenant via API. Require explicit resolution call.'],
                ].map(([strategy, behaviour], i, arr) => (
                  <div key={strategy} style={{ display: 'flex', gap: 16, padding: '9px 14px', fontSize: 12.5,
                    borderBottom: i < arr.length - 1 ? '1px solid var(--separator)' : 'none',
                    background: i === 0 ? 'var(--surface-secondary)' : 'transparent' }}>
                    {i === 0
                      ? <><span style={{ width: 140, fontWeight: 700, color: 'var(--fg-tertiary)', fontSize: 11, letterSpacing: '0.04em', textTransform: 'uppercase' }}>{strategy}</span><span style={{ color: 'var(--fg-tertiary)', fontSize: 11, fontWeight: 700, letterSpacing: '0.04em', textTransform: 'uppercase' }}>{behaviour}</span></>
                      : <><Mono>{strategy}</Mono><span style={{ color: 'var(--fg-secondary)' }}>{behaviour}</span></>}
                  </div>
                ))}
              </div>
            </Sub>
          </Section>

          {/* ════════════════════════════════════════════════════════════
              PROVIDER SECTIONS
          ═════════════════════════════════════════════════════════════ */}

          <Section id="providers" title="Provider Comparison">
            <P>
              SynCal normalises all provider-specific event formats, sync protocols, and auth schemes
              into a single canonical model. The table below shows which capabilities each provider
              supports natively.
            </P>
            <CapabilityGrid />
            <Callout type="info">
              <strong>Outlook description truncation:</strong> Microsoft Graph's{' '}
              <Mono>bodyPreview</Mono> field is capped at 150 characters. SynCal stores this as the
              event description. Events with long descriptions on Outlook will appear truncated.
              Full HTML body fetching is on the roadmap.
            </Callout>
          </Section>

          <Section id="google" title="Google Calendar">
            <Sub title="Sync protocol">
              <P>
                SynCal uses the Google Calendar Events List API with <Mono>singleEvents=false</Mono>{' '}
                during sync so that recurring master events (containing the RRULE) are returned instead
                of individual expanded occurrences. The final page of each response carries a{' '}
                <Mono>nextSyncToken</Mono> which is stored and used on subsequent incremental fetches.
              </P>
            </Sub>
            <Sub title="RRULE parsing">
              <P>
                Google returns recurrence data as an array of strings in{' '}
                <Mono>event.Recurrence[]</Mono>. SynCal iterates the full array, storing the{' '}
                <Mono>RRULE:</Mono> entry and all <Mono>EXDATE</Mono> / <Mono>RDATE</Mono> entries
                separately. Supported RRULE components:
              </P>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginBottom: 12 }}>
                {['FREQ', 'INTERVAL', 'COUNT', 'UNTIL', 'BYDAY (+ ordinal)', 'BYMONTHDAY (± negative)', 'BYMONTH', 'BYHOUR', 'BYMINUTE', 'BYSETPOS', 'BYWEEKNO', 'BYYEARDAY', 'WKST', 'EXDATE', 'RDATE'].map(c => (
                  <Mono key={c}>{c}</Mono>
                ))}
              </div>
            </Sub>
            <Sub title="Quota">
              <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 12 }}>
                {[
                  ['Scope', 'Limit', 'Error code'],
                  ['Per GCP project', '1,000,000 req / day', '403 rateLimitExceeded'],
                  ['Per user per project', '600 req / 100 seconds', '403 userRateLimitExceeded'],
                ].map((row, i, arr) => (
                  <div key={row[0]} style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', padding: '9px 14px', fontSize: 12.5,
                    borderBottom: i < arr.length - 1 ? '1px solid var(--separator)' : 'none',
                    background: i === 0 ? 'var(--surface-secondary)' : 'transparent' }}>
                    {row.map((cell, j) => (
                      <span key={j} style={{ fontWeight: i === 0 ? 700 : j === 0 ? 600 : 400,
                        color: i === 0 ? 'var(--fg-tertiary)' : j === 2 ? 'var(--danger-fg)' : 'var(--fg-secondary)',
                        fontSize: i === 0 ? 11 : 12.5, letterSpacing: i === 0 ? '0.04em' : 0, textTransform: i === 0 ? 'uppercase' : 'none' }}>{cell}</span>
                    ))}
                  </div>
                ))}
              </div>
              <Callout type="warning">
                Both 403 error subtypes are classified as transient rate-limit errors and handled
                with Cadence retry + exponential backoff — they are never written to the DLQ.
              </Callout>
            </Sub>
          </Section>

          <Section id="outlook" title="Microsoft Outlook">
            <Sub title="Delta query protocol">
              <P>
                SynCal uses Graph's <Mono>/events/delta</Mono> endpoint. The initial sync fetches all
                events and returns an <Mono>@odata.deltaLink</Mono> URL — this full URL (which can
                exceed 500 characters) is stored verbatim in <Mono>calendars.sync_token TEXT</Mono>.
                Incremental syncs follow the stored delta URL directly.
              </P>
            </Sub>
            <Sub title="Timezone handling">
              <P>
                Outlook returns timezone names in Windows format (<Mono>Eastern Standard Time</Mono>)
                rather than IANA format (<Mono>America/New_York</Mono>). SynCal maintains a complete
                CLDR Windows→IANA mapping table (<Mono>internal/timezone/windows_iana.go</Mono>)
                which is applied on every Outlook event before storage.
              </P>
            </Sub>
            <Sub title="Subscription validation handshake">
              <P>
                When SynCal registers a Graph subscription, Microsoft immediately POSTs a{' '}
                <Mono>?validationToken=…</Mono> request to the ingress endpoint. The ingress must
                return the token as plain text within 5 seconds. SynCal handles this automatically —
                no configuration required.
              </P>
            </Sub>
          </Section>

          <Section id="caldav-ical" title="CalDAV & iCal">
            <Sub title="Connect a CalDAV account">
              <P>Supports iCloud, Fastmail, Nextcloud, Zimbra, and any RFC 4791-compliant server.</P>
              <Endpoint method="POST" path="/v1/caldav/connect" />
              <ParamTable rows={[
                ['tenant_id',  'string', 'yes', 'Your tenant ID'],
                ['user_id',    'string', 'yes', 'Your internal user identifier (entity_id)'],
                ['server_url', 'string', 'yes', 'CalDAV server URL'],
                ['username',   'string', 'yes', 'CalDAV username'],
                ['password',   'string', 'yes', 'App-specific password or CalDAV password'],
              ]} />
              <Code>{`curl -X POST https://api.syncal.io/v1/caldav/connect \\
  -H "Content-Type: application/json" \\
  -d '{
    "tenant_id":  "ten_abc123",
    "user_id":    "usr_789",
    "server_url": "https://caldav.icloud.com",
    "username":   "alice@icloud.com",
    "password":   "xxxx-xxxx-xxxx-xxxx"
  }'`}</Code>
              <Callout type="info">
                For iCloud, generate an <strong>app-specific password</strong> at appleid.apple.com.
                iCloud blocks primary passwords for CalDAV.
              </Callout>
            </Sub>

            <Sub title="Connect an iCal feed">
              <P>Read-only polling subscription. Any public or private .ics URL is supported.</P>
              <Endpoint method="POST" path="/v1/ical/connect" />
              <ParamTable rows={[
                ['tenant_id', 'string', 'yes', 'Your tenant ID'],
                ['user_id',   'string', 'yes', 'Your internal user identifier'],
                ['feed_url',  'string', 'yes', 'Full URL to the .ics file'],
                ['email',     'string', 'no',  'Display email (defaults to user_id)'],
              ]} />
              <Code>{`curl -X POST https://api.syncal.io/v1/ical/connect \\
  -H "Content-Type: application/json" \\
  -d '{
    "tenant_id": "ten_abc123",
    "user_id":   "usr_789",
    "feed_url":  "https://calendar.google.com/calendar/ical/user%40example.com/basic.ics",
    "email":     "alice@example.com"
  }'`}</Code>
              <Callout type="info">
                iCal feeds are <strong>inbound-only</strong> — sync direction is always{' '}
                <Mono>inbound</Mono>. SynCal polls with conditional GET ({' '}
                <Mono>If-None-Match</Mono> / <Mono>If-Modified-Since</Mono>) so unchanged feeds
                cost only one lightweight HTTP request per poll cycle.
              </Callout>
            </Sub>
          </Section>

          {/* ════════════════════════════════════════════════════════════
              RELIABILITY SECTIONS
          ═════════════════════════════════════════════════════════════ */}

          <Section id="webhook-delivery" title="Webhook Delivery">
            <P>
              Every tenant-facing webhook delivery goes through a bounded goroutine pool (max 200
              concurrent deliveries), a persistent retry queue, and a circuit breaker — ensuring
              reliable delivery even when tenant endpoints are temporarily unavailable.
            </P>

            <WebhookFlow />

            <Sub title="Retry schedule">
              <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 16 }}>
                {[
                  ['Attempt', 'Delay before retry', 'Cumulative wait'],
                  ['1 (initial)', '—', '—'],
                  ['2', '30 seconds', '30 s'],
                  ['3', '1 minute', '1 m 30 s'],
                  ['4', '2 minutes', '3 m 30 s'],
                  ['5 (final)', '4 minutes', '7 m 30 s → marked failed'],
                ].map((row, i, arr) => (
                  <div key={row[0]} style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', padding: '8px 14px',
                    borderBottom: i < arr.length - 1 ? '1px solid var(--separator)' : 'none',
                    background: i === 0 ? 'var(--surface-secondary)' : i === arr.length - 1 ? 'var(--danger-bg)' : 'transparent' }}>
                    {row.map((cell, j) => (
                      <span key={j} style={{
                        fontWeight: i === 0 ? 700 : j === 0 ? 600 : 400,
                        color: i === 0 ? 'var(--fg-tertiary)' : i === arr.length - 1 ? 'var(--danger-fg)' : 'var(--fg-secondary)',
                        fontSize: i === 0 ? 11 : 12.5, letterSpacing: i === 0 ? '0.04em' : 0, textTransform: i === 0 ? 'uppercase' : 'none',
                      }}>{cell}</span>
                    ))}
                  </div>
                ))}
              </div>
            </Sub>

            <Sub title="Circuit breaker">
              <P>
                The circuit breaker is tracked per endpoint URL. After 10 consecutive delivery
                failures, the circuit opens and the endpoint is excluded from all delivery attempts.
                The counter is incremented atomically with a single SQL{' '}
                <Mono>UPDATE … SET failure_count = failure_count + 1 RETURNING failure_count</Mono>{' '}
                — no read-modify-write race. The circuit resets to closed on the next successful delivery.
              </P>
            </Sub>

            <Sub title="Signing secret rotation">
              <P>
                Every delivery is HMAC-SHA256 signed. The signing secret is stored encrypted at rest
                (AES-256-GCM). Each delivery log row snapshots the <em>signing secret active at the
                time of delivery</em> — so retries verify with the original key even if the tenant
                has since rotated the secret on their end.
              </P>
            </Sub>

            <Sub title="Verifying signatures on your end">
              <Code>{`// Node.js
const crypto = require('crypto');

function verify(rawBody, sigHeader, secret) {
  const expected = 'sha256=' +
    crypto.createHmac('sha256', secret).update(rawBody).digest('hex');
  return crypto.timingSafeEqual(Buffer.from(sigHeader), Buffer.from(expected));
}`}</Code>
              <Code>{`# Python
import hmac, hashlib

def verify(raw_body: bytes, sig_header: str, secret: str) -> bool:
    expected = 'sha256=' + hmac.new(
        secret.encode(), raw_body, hashlib.sha256
    ).hexdigest()
    return hmac.compare_digest(sig_header, expected)`}</Code>
            </Sub>
          </Section>

          <Section id="rate-limiting" title="Rate Limiting">
            <P>
              SynCal enforces two independent layers of rate limits. Both must pass for a request to
              reach the provider. Exceeding either returns <Mono>HTTP 429</Mono> with a{' '}
              <Mono>Retry-After</Mono> header.
            </P>

            <Sub title="Layer 1 — Provider API quota (tiered token buckets)">
              <P>
                Before every provider API call, SynCal checks a three-tier sliding-window token
                bucket stored in Redis. Each tier receives a fraction of the tenant's total allocated
                request budget.
              </P>
              <P style={{ fontWeight: 600, marginBottom: 6 }}>Pre-bootstrap (first full sync in progress):</P>
              <TierBar bootstrapped={false} />
              <P style={{ fontWeight: 600, marginBottom: 6 }}>Post-bootstrap (ongoing sync):</P>
              <TierBar bootstrapped={true} />
              <Layer1QuotaFlow />
              <P>
                <strong>Integration with Kafka and Cadence:</strong> Because Provider limits (Layer 1) are strictly enforced by the backend <em>after</em> the API accepts the job, we rely on Kafka and Cadence to gracefully handle rate limit hits. When <Mono>ratelimit.CheckTieredProviderQuota</Mono> returns an error indicating the bucket is empty, the Cadence Workflow intentionally fails the activity. Cadence then automatically applies <strong>exponential backoff</strong> and retries the exact same activity later. Meanwhile, because Kafka consumer offsets are only committed <em>after</em> a successful Cadence activity, the Kafka partition is effectively paused for that specific user's calendar queue. This "hand-in-hand" mechanism guarantees zero data loss and preserves strict chronological ordering even when upstream providers like Google or Microsoft throttle the tenant.
              </P>
              <KafkaCadenceIntegrationFlow />
              <Callout type="info">
                <strong>Budget bleed:</strong> if a tier's own allocation is exhausted, its requests
                still consume from the global bucket (not rejected). This means a heavy initial sync
                will not block incremental syncs from happening — it just draws from the shared pool.
              </Callout>
            </Sub>

            <Sub title="Layer 2 — SynCal API limits (your callers)">
              <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 16 }}>
                {[
                  ['Scope', 'Default', 'Header'],
                  ['Tenant',  '600 req / min', '—'],
                  ['Project', 'Configurable',  'X-Project-ID'],
                  ['User',    'Configurable',  'X-End-User-ID or X-End-User-Email'],
                ].map((row, i, arr) => (
                  <div key={row[0]} style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', padding: '9px 14px', fontSize: 12.5,
                    borderBottom: i < arr.length - 1 ? '1px solid var(--separator)' : 'none',
                    background: i === 0 ? 'var(--surface-secondary)' : 'transparent' }}>
                    {row.map((cell, j) => (
                      <span key={j} style={{ fontWeight: i === 0 ? 700 : j === 0 ? 600 : 400,
                        color: i === 0 ? 'var(--fg-tertiary)' : 'var(--fg-secondary)',
                        fontSize: i === 0 ? 11 : 12.5, letterSpacing: i === 0 ? '0.04em' : 0, textTransform: i === 0 ? 'uppercase' : 'none',
                        fontFamily: j === 2 && i > 0 ? 'var(--font-mono, "SF Mono", monospace)' : 'inherit' }}>{cell}</span>
                    ))}
                  </div>
                ))}
              </div>
            </Sub>

            <Sub title="Daily hard quota">
              <P>
                A per-tenant per-provider daily request cap is enforced via an atomic SQL{' '}
                <Mono>UPDATE … WHERE today_count &lt; requests_per_day RETURNING today_count</Mono>.
                The counter resets at UTC midnight. This prevents a single tenant from exhausting the
                shared OAuth app quota with a large backfill job.
              </P>
            </Sub>
          </Section>

          <Section id="message-queue" title="Message Queue & Kafka">
            <P>
              SynCal relies on Kafka as its durable message broker. It decouples the HTTP API from the upstream calendar providers and provides the foundation for our per-user queueing and reliability guarantees.
            </P>
            <QueueArchitecture />
            <Sub title="User-Level Queues via Kafka Partitions">
              <P>
                We leverage Kafka partitions to implement <strong>per-user (per-calendar) queues</strong>. Every outbound mutation sent to SynCal is published to Kafka with an <Mono>OrderingKey</Mono> formatted as <Mono>tenantID:provider:accountID:calendarID</Mono>.
              </P>
              <P>
                <strong>Do we have per user or per project queues?</strong> We don't spin up a distinct Kafka topic per project or per user. Instead, we use <em>logical</em> user queues within a single topic. Kafka’s hash balancer ensures all messages with the same <Mono>OrderingKey</Mono> are routed to the exact same partition. Since each partition is consumed sequentially by a single worker, <strong>all mutations for a specific calendar are executed in strict order</strong> (e.g., Create → Update → Delete). This granularity prevents concurrent edits on the same calendar, while allowing different calendars to process in parallel.
              </P>
            </Sub>
            <Sub title="Honoring Rate Limits with Queueing">
              <P>
                The queue works hand-in-hand with our two-layer rate limit system:
              </P>
              <ul style={{ margin: '0 0 16px 20px', padding: 0, fontSize: 13, color: 'var(--fg-secondary)', lineHeight: 1.6 }}>
                <li style={{ marginBottom: 8 }}>
                  <strong>Layer 2 (Per Tenant/Project/User):</strong> Enforced synchronously at the API level via <Mono>TenantRateLimitMiddleware</Mono>. If an API client blasts SynCal with thousands of requests for a single user, they receive a <Mono>429 Too Many Requests</Mono> before the messages ever hit Kafka. This prevents one noisy user from bloating the partition and starving others.
                </li>
                <li>
                  <strong>Layer 1 (Provider API Quotas):</strong> Enforced asynchronously by the workflow workers draining Kafka. The worker checks <Mono>ratelimit.CheckTieredProviderQuota</Mono> (which dynamically honors per-tenant, per-account, and per-user provider quotas).
                </li>
              </ul>
              <P>
                <strong>What happens to the Queue when limits are hit?</strong> If the Google/Microsoft API limits are exhausted at Layer 1, the worker pauses and retries with exponential backoff. Because the partition is blocked during this Cadence retry loop, the user's operation order remains strictly preserved. The messages remain safely queued in Kafka until the limit resets. If the job fails permanently or exhausts all retries, it is moved to the Dead Letter Queue (DLQ) and the queue resumes processing subsequent events.
              </P>
            </Sub>
            <Sub title="Why Kafka?">
              <P>
                We chose Kafka over alternatives like Redis Pub/Sub or RabbitMQ for three critical reasons:
              </P>
              <ul style={{ margin: '0 0 16px 20px', padding: 0, fontSize: 13, color: 'var(--fg-secondary)', lineHeight: 1.6 }}>
                <li style={{ marginBottom: 8 }}>
                  <strong>Strict Ordering & Concurrency Control:</strong> Partition-based routing guarantees sequential processing per calendar without needing complex distributed locks.
                </li>
                <li style={{ marginBottom: 8 }}>
                  <strong>Durability & Backpressure:</strong> If downstream provider APIs go offline or rate limits are hit, messages safely accumulate in Kafka without overwhelming the system or dropping events.
                </li>
                <li>
                  <strong>Offset Management:</strong> We manage Kafka consumer offsets explicitly in Postgres. This achieves true exactly-once (or idempotent at-least-once) semantics alongside our database state, eliminating duplicate processing on pod restarts.
                </li>
              </ul>
            </Sub>
          </Section>
          <Section id="security" title="Security Model">
            <Sub title="Encryption at rest">
              <P>
                Every secret stored in the database is encrypted with AES-256-GCM before the
                INSERT. Each call to <Mono>Encrypt()</Mono> generates a fresh random 12-byte nonce,
                which is prepended to the ciphertext — so identical plaintext values produce
                different stored bytes across rows.
              </P>
              <EncryptionStack />
            </Sub>

            <Sub title="Master key management">
              <P>
                The 32-byte key is derived from the <Mono>SYNCAL_MASTER_KEY</Mono> environment
                variable (exactly 64 hex characters). When <Mono>SYNCAL_ENV=production</Mono>, the
                application panics at startup if the variable is absent — preventing silent use of
                the dev fallback key in production.
              </P>
              <Code>{`# Generate a new key
openssl rand -hex 32

# Deploy via Helm
helm upgrade syncal ./syncal \\
  --set encryption.masterKey="$(openssl rand -hex 32)" \\
  --set postgres.connectionUrl="postgres://..."`}</Code>
              <Callout type="danger">
                The master key must remain stable across deployments. Rotating it requires
                re-encrypting all stored rows first via the admin key-rotation endpoint. Changing
                it without re-encryption makes all stored credentials permanently unreadable.
              </Callout>
            </Sub>

            <Sub title="API key hashing">
              <P>
                API keys are never stored in plaintext. Only the SHA-256 hash of the token portion
                is persisted in <Mono>tenant_api_keys.hashed_key</Mono>. The plaintext key is
                presented to the administrator <strong>once</strong> at creation time. Validation
                is a constant-time hash comparison — timing attacks cannot reveal key material.
              </P>
              <P>
                On key revocation, SynCal immediately calls{' '}
                <Mono>DEL apikey:{'{hash}'}</Mono> in Redis so the cache entry does not serve a
                5-minute grace period after deletion.
              </P>
            </Sub>

            <Sub title="OAuth state parameter">
              <P>
                The OAuth <Mono>state</Mono> parameter is AES-GCM encrypted JSON containing{' '}
                <Mono>tenant_id</Mono>, <Mono>nonce</Mono>, and <Mono>redirect_uri</Mono>. A
                timestamp embedded in the payload is validated on callback — states older than{' '}
                <strong>10 minutes</strong> are rejected to prevent replay attacks.
              </P>
            </Sub>

            <Sub title="Tenant isolation">
              <P>
                All data access is gated by <Mono>tenant_id</Mono>. The API key middleware injects
                the authenticated tenant ID into the Gin context; every database query includes a{' '}
                <Mono>WHERE tenant_id = $n</Mono> clause. Cross-tenant queries are structurally
                impossible through the public API.
              </P>
            </Sub>
          </Section>

          {/* ── Edge Cases ───────────────────────────────────────────── */}
          <Section id="edge-cases" title="Edge Cases" badge="23 handled">
            <P>
              Every case below was identified during a full production readiness audit and fixed
              before the first deployment. They span six categories: sync correctness, race conditions,
              the webhook delivery pipeline, provider-specific quirks, Cadence workflow edge cases,
              and secrets handling. Each entry lists the exact gap found and the fix applied.
            </P>

            {/* ── Stats strip ─────────────────────────────────────────── */}
            <div style={{
              display: 'grid', gridTemplateColumns: 'repeat(6, 1fr)', gap: 8, marginBottom: 28,
            }}>
              {[
                { label: 'Sync correctness',  n: 4,  color: '#007AFF' },
                { label: 'Race conditions',   n: 3,  color: '#FF9500' },
                { label: 'Webhook pipeline',  n: 3,  color: '#FF3B30' },
                { label: 'Provider quirks',   n: 5,  color: '#5AC8FA' },
                { label: 'Workflows',         n: 5,  color: '#34C759' },
                { label: 'Security',          n: 3,  color: '#AF52DE' },
              ].map(({ label, n, color }) => (
                <div key={label} style={{
                  border: `1px solid ${color}44`,
                  borderRadius: 8, padding: '10px 12px', background: `${color}0d`,
                  textAlign: 'center',
                }}>
                  <div style={{ fontSize: 22, fontWeight: 800, color, fontFamily: SF, lineHeight: 1.1, marginBottom: 4 }}>{n}</div>
                  <div style={{ fontSize: 10.5, color: 'var(--fg-tertiary)', fontFamily: SF, lineHeight: 1.4 }}>{label}</div>
                </div>
              ))}
            </div>

            {/* ── 1. Sync correctness ─────────────────────────────────── */}
            <Sub title="Sync correctness">
              <EdgeCard n="01" accent="#007AFF" title="Echo suppression"
                cause="An inbound sync from the provider would fire a tenant webhook — including for changes the tenant itself had written. Without suppression, a tenant write would loop: tenant → provider → inbound sync → tenant webhook → tenant writes again."
                fix="Before upsert, the incoming event's canonical SHA-256 hash is compared against last_outbound_hash. A match means the provider is reflecting a tenant-originated change back. The upsert still runs (to update etag / sync token), but no outbound webhook fires and the event stays in synced state."
              />
              <EdgeCard n="02" accent="#007AFF" title="Outbound staleness guard"
                cause="A tenant enqueues an outbound write (create/update) at T₀. Before the Cadence worker processes it, the provider changes the same event at T₁ > T₀. The worker would overwrite the newer provider version with the older tenant version."
                fix="The activity checks last_inbound_at against the job's EnqueuedAt timestamp. If last_inbound_at is later, the provider updated the event after the tenant enqueued the job. The outbound is dropped; the provider version wins."
              />
              <EdgeCard n="03" accent="#007AFF" title="Outbound idempotency"
                cause="Duplicate API calls (client retries, Kafka redelivery) would trigger redundant provider API calls and burn rate-limit budget even when the event content was unchanged."
                fix="The API computes a canonical hash of the request payload before enqueueing. If the hash already matches last_outbound_hash for that event, the write returns 200 OK immediately — no Kafka message, no provider call, no quota consumed."
              />
              <EdgeCard n="04" accent="#007AFF" title="EXDATE filtering — O(n²) string scan"
                cause="The RRULE expander checked each generated occurrence against the list of EXDATEs using repeated string comparisons. For a recurring event with hundreds of occurrences and dozens of exceptions the inner loop ran thousands of times."
                fix="EXDATEs are parsed once into a map[int64]bool keyed by Unix timestamp. Each occurrence check is a single map lookup — O(1) regardless of how many exceptions exist."
              />
            </Sub>

            {/* ── 2. Race conditions ──────────────────────────────────── */}
            <Sub title="Race conditions &amp; atomicity">
              <EdgeCard n="05" accent="#FF9500" title="Circuit breaker TOCTOU"
                cause="Two goroutines delivering to the same endpoint concurrently both read failure_count = 9, both incremented to 10 locally, and wrote back 10. The counter never actually reached the threshold because each write overwrote the other — the circuit never opened."
                fix="Replaced the read-then-write pair with a single atomic statement. The threshold check happens inside the database engine where row-level locking guarantees each increment is observed."
                code={`-- atomic increment; returns the post-increment value
UPDATE tenant_webhooks
   SET failure_count = failure_count + 1
 WHERE url = $1
RETURNING failure_count`}
              />
              <EdgeCard n="06" accent="#FF9500" title="Daily quota TOCTOU"
                cause="The daily-quota enforcer read today_count, checked it against the limit, then wrote today_count + n in a separate statement. Two workers racing the same calendar could both pass the check and jointly exceed the daily cap."
                fix="Collapsed into one conditional UPDATE. The WHERE clause acts as the guard; RETURNING signals whether the increment was applied or the cap was already reached."
                code={`-- only increments if quota remains; returns new count or nothing
UPDATE tenant_rate_limits
   SET today_count = today_count + 1
 WHERE tenant_id = $1
   AND provider  = $2
   AND today_count < requests_per_day
RETURNING today_count`}
              />
              <EdgeCard n="07" accent="#FF9500" title="Multi-pod startup migration collision"
                cause="When two API pods start simultaneously and both find unencrypted webhook signing secrets, both begin encrypting and writing the same rows. The second write double-encrypts an already-encrypted value — making it permanently unreadable."
                fix="The startup migration loop uses SELECT … FOR UPDATE SKIP LOCKED. Each pod claims a disjoint set of rows; rows being processed by another pod are skipped and the other pod handles them."
              />
            </Sub>

            {/* ── 3. Webhook pipeline ─────────────────────────────────── */}
            <Sub title="Webhook delivery pipeline">
              <EdgeCard n="08" accent="#FF3B30" title="Broken retry queue — three compounding bugs"
                cause="(a) scheduleRetry set status='failed' on the delivery_log row immediately on first error. RetryPendingDeliveries queried WHERE status='pending' — so retried rows were never found. (b) next_retry_at was written to tenant_webhooks but never to webhook_delivery_log, so the retry query had no timestamp to filter on. (c) RetryPendingDeliveries was defined but never called from any scheduled path. Result: every failed delivery was silently dropped after one attempt."
                fix="(a) Failed rows stay status='pending' with next_retry_at set; status becomes 'failed' only after maxAttempts (5) are exhausted. (b) next_retry_at is written directly to webhook_delivery_log. (c) A 60-second ticker in main() calls RetryPendingDeliveries on every worker pod."
              />
              <EdgeCard n="09" accent="#FF3B30" title="Signing secret rotation breaks retries"
                cause="A retry fetches the current tenant_webhooks.signing_secret to sign the delivery. If the tenant rotated their secret between the original attempt and the retry, the HMAC is signed with the new key but the tenant's verifier is still checking with the old key — or vice versa. Every retry after a rotation fails permanently."
                fix="The signing secret is snapshotted (AES-256-GCM encrypted) into webhook_delivery_log.signing_secret_snapshot at the moment the delivery log row is created. All retry attempts use the snapshot, not the current live secret."
              />
              <EdgeCard n="10" accent="#FF3B30" title="Unbounded goroutine pool per delivery event"
                cause="The outbound activity spawned one goroutine per subscribed webhook endpoint with no cap. A tenant with 50 endpoints receiving a high-frequency event stream could launch thousands of goroutines simultaneously, starving the Go scheduler and exhausting file descriptors."
                fix="A buffered channel of size 200 acts as a semaphore. Each goroutine acquires a slot before dialing and releases it on return. Excess deliveries block at the channel send — no new goroutines, no starvation."
              />
            </Sub>

            {/* ── 4. Provider quirks ──────────────────────────────────── */}
            <Sub title="Provider quirks">
              <EdgeCard n="11" accent="#5AC8FA" title="Google tentative status silently discarded"
                cause="The event upsert SQL had 'confirmed' hardcoded in the INSERT … VALUES clause. Google events with status='tentative' were stored as confirmed, with no way to distinguish them after the fact."
                fix="A localStatus variable maps the Google API value before the SQL parameters are bound. The ON CONFLICT … DO UPDATE SET clause includes status = EXCLUDED.status so subsequent syncs also correct previously-wrong rows."
              />
              <EdgeCard n="12" accent="#5AC8FA" title="Outlook event descriptions permanently truncated"
                cause="Microsoft Graph's bodyPreview field is hard-capped at 255 characters. Events with long descriptions appear truncated in SynCal's event cache — and there is no way to recover the full body from the delta endpoint."
                fix="Truncation is documented as a known limitation per provider. The bodyPreview value is stored as-is. Full HTML body retrieval requires a per-event GET to /events/:id which is rate-limit-expensive and excluded from the delta sync path by design."
              />
              <EdgeCard n="13" accent="#5AC8FA" title="Outlook Windows timezone names"
                cause="Microsoft Graph returns timezone identifiers in Windows format (e.g. Eastern Standard Time). Go's time package only understands IANA names (America/New_York). Unhandled names cause event times to be parsed in UTC, silently shifting every Outlook event."
                fix="A full CLDR Windows→IANA lookup table is applied to every timezone field on every Outlook event before the value is stored or used in any time arithmetic."
              />
              <EdgeCard n="14" accent="#5AC8FA" title="Outlook subscription validation handshake"
                cause="When SynCal registers a Microsoft Graph subscription, Graph immediately POSTs a request with ?validationToken=… to the ingress endpoint. If the endpoint doesn't echo the token as plain text within 5 seconds, the subscription registration silently fails — leaving the calendar without push webhooks."
                fix="The ingress handler checks for the validationToken query parameter before any other processing. If present, it writes the token as text/plain and returns 200 OK without publishing to Pub/Sub."
              />
              <EdgeCard n="15" accent="#5AC8FA" title="Graph delta link exceeds column width"
                cause="Outlook's @odata.deltaLink is a full URL containing encoded filter parameters and a continuation token. In practice these URLs regularly exceed 1 KB. A VARCHAR(500) column truncates the link silently on INSERT, breaking every subsequent incremental sync for that calendar — which then falls back to a full resync on every cycle."
                fix="calendars.sync_token is typed TEXT (unbounded) in PostgreSQL. The full delta link URL is stored verbatim regardless of length."
              />
            </Sub>

            {/* ── 5. Workflow & orchestration ─────────────────────────── */}
            <Sub title="Workflow &amp; orchestration">
              <EdgeCard n="16" accent="#34C759" title="Signal burst triggers N consecutive syncs"
                cause="When a tenant makes rapid edits, Google or Outlook fires one push notification per change. If 20 notifications arrive while the sync activity is executing, Cadence buffers them as 20 pending signals. The workflow loop then runs 20 consecutive SyncCalendarMailboxActivity calls — 20 provider API round-trips for changes that could be resolved in one."
                fix="After selector.Select() returns the first signal, a ReceiveAsync drain loop reads all remaining signals from the channel without blocking. The earliest enqueue timestamp is kept for SLO latency tracking. One sync runs for all buffered signals."
                code={`// drain any signals that arrived while activity was running
if signaled && !watchRevoked {
    var extra time.Time
    for signalChan.ReceiveAsync(&extra) {
        if !extra.IsZero() && (enqueuedAt.IsZero() || extra.Before(enqueuedAt)) {
            enqueuedAt = extra
        }
    }
}`}
              />
              <EdgeCard n="17" accent="#34C759" title="Silent watch expiry goes undetected"
                cause="Provider push subscriptions expire (Google: 7 days, Outlook: ~72 hours). If a renewal silently fails, the workflow has no way to know the subscription is gone. The calendar falls back to the 6-hour safety timer only — missing up to 6 hours of real-time changes."
                fix="A separate WebhookRenewalWorkflow runs per calendar. It sleeps 36 hours, then calls RenewWebhookWatchActivity. If the renewal detects the subscription no longer exists, it sends a watch-revoked signal to the CalendarSyncWorkflow, which immediately re-registers and performs a full resync."
              />
              <EdgeCard n="18" accent="#34C759" title="Cadence workflow history bloat"
                cause="CalendarSyncWorkflow runs as an infinite loop — one iteration per sync event. Cadence persists every activity schedule/complete as a history event. Left unchecked, a calendar that syncs frequently can accumulate tens of thousands of history events, eventually hitting Cadence's 50,000-event limit and crashing the workflow."
                fix="The loop counter is capped at 100 iterations. On reaching the cap the workflow calls workflow.NewContinueAsNewError, which restarts the workflow with a clean history while preserving all workflow state as input arguments."
              />
              <EdgeCard n="19" accent="#34C759" title="Orphaned workflow after calendar deletion"
                cause="When a calendar row is deleted from PostgreSQL (e.g. during a DB reset or tenant off-boarding), the corresponding CalendarSyncWorkflow keeps running. Each SyncCalendarMailboxActivity fails with a 'not found' error and Cadence retries it indefinitely — burning worker capacity and filling logs."
                fix="A CalendarNotFoundError type is declared and added to the workflow's NonRetriableErrorReasons list. When the activity detects the missing row, it returns this error type. The workflow catches it, calls DeregisterWebhookActivity to clean up the provider subscription, and returns — cleanly terminating."
              />
              <EdgeCard n="20" accent="#34C759" title="Provider subscription TTL mismatch"
                cause="Google Watch subscriptions expire after 7 days; Outlook Graph subscriptions expire after approximately 72 hours. A single renewal interval cannot optimally cover both — too long misses Outlook, too short over-renews Google."
                fix="WebhookRenewalWorkflow sleeps 36 hours — safe for Outlook (renews at half the 72-hour TTL) and acceptable for Google (renews every 1.5 days instead of the optimal 5 days, but extra renewals are idempotent and cheap)."
              />
            </Sub>

            {/* ── 6. Security ─────────────────────────────────────────── */}
            <Sub title="Security &amp; secrets">
              <EdgeCard n="21" accent="#AF52DE" title="Webhook signing secrets stored in plaintext"
                cause="tenant_webhooks.signing_secret was a plain TEXT column. A read-only DB credential leak (e.g. from a mis-scoped replica user, a misconfigured audit log, or a pg_dump shared without scrubbing) would expose every tenant's HMAC signing key — allowing an attacker to forge signed webhook payloads indistinguishable from genuine SynCal deliveries."
                fix="A new encrypted_signing_secret BYTEA column stores AES-256-GCM ciphertext with a per-row random 12-byte nonce. A startup sweep migrates existing plaintext rows using FOR UPDATE SKIP LOCKED to avoid multi-pod collisions. The read path falls back to the plaintext column during the migration window for zero-downtime rollout."
              />
              <EdgeCard n="22" accent="#AF52DE" title="Production silently using dev master key"
                cause="If SYNCAL_MASTER_KEY is absent, the encryption package falls back to a hard-coded 32-byte development key. In a misconfigured production deployment this means all OAuth refresh tokens, client secrets, and signing secrets are encrypted with a publicly known key — providing no actual protection."
                fix="When SYNCAL_ENV=production, the application panics at startup with a clear error message if the environment variable is unset or fewer than 64 hex characters. The panic is intentional — a misconfigured pod should not start and serve traffic."
              />
              <EdgeCard n="23" accent="#AF52DE" title="OAuth state parameter forgeable"
                cause="The OAuth state parameter carried tenant_id and redirect_uri in cleartext query-string encoding. Any party that observed the authorization URL (browser history, server logs, referrer headers) could craft a callback request with a manipulated tenant_id or redirect_uri."
                fix="The state value is AES-256-GCM encrypted JSON containing tenant_id, nonce, redirect_uri, and a Unix timestamp. On callback the ciphertext is decrypted and the timestamp is validated — states older than 10 minutes are rejected to prevent replay attacks even with a stolen state value."
              />
            </Sub>
          </Section>

          {/* ════════════════════════════════════════════════════════════
              API REFERENCE SECTIONS (preserved from original)
          ═════════════════════════════════════════════════════════════ */}

          <Section id="auth" title="Authentication" badge="API">
            <P>
              All tenant-scoped API requests are authenticated with an API key in the{' '}
              <Mono>X-API-Key</Mono> header. Keys are prefixed <Mono>cs_live_</Mono> for production
              or <Mono>cs_test_</Mono> for test environments.
            </P>
            <Sub title="Key format">
              <Code>{`cs_live_<prefix>.<secret>
# prefix  – identifies the key (stored in plain text)
# secret  – SHA-256 hashed before storage, never logged`}</Code>
              <Callout type="warning">
                Keys are shown <strong>once</strong> at creation. Store immediately in a secrets
                manager (AWS Secrets Manager, HashiCorp Vault, GCP Secret Manager).
              </Callout>
            </Sub>
            <Sub title="Making a request">
              <Code>{`curl https://api.syncal.io/v1/tenant-portal/accounts \\
  -H "X-API-Key: cs_live_a1b2c3d4.zXyWvUtSrQpOnMlKjIhGfEdC"`}</Code>
            </Sub>
          </Section>

          <Section id="api-limits" title="Rate Limits — API">
            <P>Both layers return HTTP <Mono>429</Mono> with a <Mono>Retry-After</Mono> header:</P>
            <Code>{`HTTP/1.1 429 Too Many Requests
Retry-After: 15

{ "error": "tenant ten_abc123 provider quota exceeded: google allows 60 req/min" }`}</Code>
            <Callout type="info">
              Provider quota errors contain <Mono>provider quota exceeded</Mono>. SynCal API limit
              errors contain <Mono>rate limit exceeded</Mono>.
            </Callout>
          </Section>

          <Section id="connect" title="Connect a Calendar (OAuth)">
            <Sub title="Step 1 — Generate an OAuth URL">
              <Endpoint method="POST" path="/v1/tenant-portal/oauth-url" desc="API-key protected" />
              <ParamTable rows={[
                ['provider',      'string', 'yes', '"google" or "outlook"'],
                ['user_id',       'string', 'yes', 'Your internal user ID or email'],
                ['redirect_uri',  'string', 'yes', 'Where to send the user after OAuth completes'],
              ]} />
              <Code>{`curl -X POST https://api.syncal.io/v1/tenant-portal/oauth-url \\
  -H "X-API-Key: cs_live_a1b2c3d4.zXyWvUtS" \\
  -H "Content-Type: application/json" \\
  -d '{
    "provider":      "google",
    "user_id":       "user@example.com",
    "redirect_uri":  "https://yourapp.com/oauth/complete"
  }'`}</Code>
              <Code>{`{
  "authorize_path": "/v1/oauth/authorize?provider=google&...",
  "redirect_urls": {
    "google":  "https://api.syncal.io/v1/oauth/callback",
    "outlook": "https://api.syncal.io/v1/oauth/callback"
  }
}`}</Code>
            </Sub>
            <Sub title="Step 2 — Redirect the user">
              <P>Redirect to <Mono>authorize_path</Mono>. SynCal handles the consent flow.</P>
              <Callout type="info">
                Register <strong>https://api.syncal.io/v1/oauth/callback</strong> as the redirect
                URI in your Google Cloud Console and Azure App Registration.
              </Callout>
            </Sub>
            <Sub title="Step 3 — Callback">
              <P>After consent, SynCal exchanges the code, stores tokens (encrypted), creates the
              account and starts syncing. The user is redirected to your <Mono>redirect_uri</Mono>:</P>
              <Code>{`https://yourapp.com/oauth/complete?status=success&user_id=user%40example.com`}</Code>
            </Sub>
          </Section>

          <Section id="import" title="Token Import — Pattern B">
            <P>
              For platforms that already hold OAuth tokens, import them directly without the redirect flow.
              Requires a valid refresh token.
            </P>
            <Callout type="warning">
              Prefer Pattern A (OAuth redirect) for new integrations. Use Pattern B only if you
              already manage tokens on your side.
            </Callout>
            <Endpoint method="POST" path="/v1/accounts/import" desc="API-key protected" />
            <ParamTable rows={[
              ['user_id',                    'string', 'yes', 'Your internal user identifier'],
              ['provider',                   'string', 'yes', '"google" or "outlook"'],
              ['email',                      'string', 'yes', "User's provider email"],
              ['credentials.access_token',  'string', 'yes', 'Current access token'],
              ['credentials.refresh_token', 'string', 'yes', 'Long-lived refresh token (encrypted at rest)'],
              ['credentials.expires_at',    'string', 'no',  'ISO-8601 expiry of access token'],
            ]} />
            <Code>{`curl -X POST https://api.syncal.io/v1/accounts/import \\
  -H "X-API-Key: cs_live_a1b2c3d4.zXyWvUtS" \\
  -H "Content-Type: application/json" \\
  -d '{
    "user_id":  "usr_789",
    "provider": "google",
    "email":    "alice@example.com",
    "credentials": {
      "access_token":  "ya29.a0AfH...",
      "refresh_token": "1//0gLd...",
      "expires_at":    "2026-06-01T12:00:00Z"
    }
  }'`}</Code>
            <Code>{`{ "status": "imported", "account_id": "acc_abc123", "calendar_id": "cal_xyz789" }`}</Code>
          </Section>

          <Section id="accounts" title="Accounts & Calendars">
            <Sub title="List connected accounts">
              <Endpoint method="GET" path="/v1/tenant-portal/accounts" desc="API-key protected" />
              <Code>{`curl https://api.syncal.io/v1/tenant-portal/accounts \\
  -H "X-API-Key: cs_live_a1b2c3d4.zXyWvUtS"`}</Code>
              <Code>{`{
  "accounts": [{
    "id":         "acc_abc123",
    "user_id":    "user@example.com",
    "provider":   "google",
    "email":      "alice@example.com",
    "status":     "active"
  }]
}`}</Code>
            </Sub>
            <Sub title="List available calendars for an account">
              <Endpoint method="GET" path="/v1/accounts/:account_id/calendars/available" />
              <Code>{`[ { "id": "primary", "name": "Primary Calendar", "tracked": true, "can_edit": true } ]`}</Code>
            </Sub>
            <Sub title="Track an additional calendar">
              <Endpoint method="POST" path="/v1/accounts/:account_id/calendars" />
              <ParamTable rows={[
                ['provider_calendar_id', 'string', 'yes', 'Calendar ID from /calendars/available'],
                ['sync_direction',       'string', 'no',  '"inbound" | "outbound" | "both" | "none"'],
              ]} />
            </Sub>
            <Sub title="Disconnect an account">
              <Endpoint method="DELETE" path="/v1/tenants/:tenant_id/accounts/:account_id" />
            </Sub>
          </Section>

          <Section id="events" title="Events API">
            <Sub title="Endpoint overview">
              <Endpoint method="POST"   path="/v1/calendars/:id/events"           desc="Push event to provider" />
              <Endpoint method="GET"    path="/v1/calendars/:id/events"           desc="List events from cache" />
              <Endpoint method="GET"    path="/v1/calendars/:id/events/:event_id" desc="Single event" />
              <Endpoint method="PATCH"  path="/v1/calendars/:id/events/:event_id" desc="Update on provider" />
              <Endpoint method="DELETE" path="/v1/calendars/:id/events/:event_id" desc="Delete from provider" />
            </Sub>

            <Sub title="Create an event">
              <ParamTable rows={[
                ['title',           'string',   'yes', 'Event title'],
                ['start_time',      'string',   'yes', 'RFC 3339 UTC datetime'],
                ['end_time',        'string',   'yes', 'RFC 3339 UTC datetime'],
                ['description',     'string',   'no',  'Plain-text agenda'],
                ['location',        'string',   'no',  'Room, address, or video URL'],
                ['timezone',        'string',   'no',  'IANA timezone. Defaults to UTC'],
                ['recurrence_rule', 'string',   'no',  'RFC 5545 RRULE string'],
                ['transparency',    'string',   'no',  '"opaque" (busy) or "transparent" (free)'],
                ['attendees',       'object[]', 'no',  'Array of { email, name }'],
              ]} />
              <Code>{`curl -X POST https://api.syncal.io/v1/calendars/cal_xyz789/events \\
  -H "X-API-Key: cs_live_a1b2c3d4.zXyWvUtS" \\
  -H "Content-Type: application/json" \\
  -d '{
    "title":       "Team Standup",
    "start_time":  "2026-06-01T09:00:00Z",
    "end_time":    "2026-06-01T09:15:00Z",
    "timezone":    "America/New_York",
    "transparency": "opaque",
    "attendees": [
      { "email": "alice@example.com" },
      { "email": "bob@example.com" }
    ]
  }'`}</Code>
            </Sub>

            <Sub title="List events">
              <ParamTable rows={[
                ['time_min', 'string',  'no', 'ISO 8601 lower bound on start_time'],
                ['time_max', 'string',  'no', 'ISO 8601 upper bound on end_time'],
                ['live',     'boolean', 'no', '"true" fetches from provider and refreshes cache'],
              ]} />
              <Callout type="info">
                <Mono>live=false</Mono> (default) reads from the PostgreSQL cache — no provider
                call, no quota consumed. Use <Mono>live=true</Mono> sparingly.
              </Callout>
            </Sub>

            <Sub title="Provider support matrix">
              <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 16 }}>
                {[
                  ['Provider', 'Create', 'List', 'Get', 'Update', 'Delete'],
                  ['Google',  '✓', '✓', '✓', '✓', '✓'],
                  ['Outlook', '✓', '✓', '✓', '✓', '✓'],
                  ['CalDAV',  '✓', '✓', '✓', '✓', '✓'],
                  ['iCal',    '—', '✓', '✓', '—', '—'],
                ].map((row, i, arr) => (
                  <div key={row[0]} style={{ display: 'grid', gridTemplateColumns: '100px repeat(5, 1fr)',
                    padding: '8px 14px', fontSize: 12.5,
                    borderBottom: i < arr.length - 1 ? '1px solid var(--separator)' : 'none',
                    background: i === 0 ? 'var(--surface-secondary)' : 'transparent' }}>
                    {row.map((cell, j) => (
                      <span key={j} style={{ fontWeight: i === 0 ? 700 : j === 0 ? 600 : 400,
                        color: i === 0 ? 'var(--fg-tertiary)' : cell === '✓' ? 'var(--success-fg)' : cell === '—' ? 'var(--fg-tertiary)' : 'var(--fg)',
                        fontSize: i === 0 ? 11 : 12.5, letterSpacing: i === 0 ? '0.04em' : 0, textTransform: i === 0 ? 'uppercase' : 'none' }}>{cell}</span>
                    ))}
                  </div>
                ))}
              </div>
            </Sub>
          </Section>

          <Section id="direction" title="Sync Direction">
            <P>
              Each calendar has a <Mono>sync_direction</Mono> controlling how events flow between
              the provider and SynCal's cache.
            </P>
            <SyncDirectionGrid />
            <Sub title="Update sync direction">
              <Endpoint method="PATCH" path="/v1/calendars/:calendar_id/direction" />
              <Code>{`curl -X PATCH https://api.syncal.io/v1/calendars/cal_xyz789/direction \\
  -H "Content-Type: application/json" \\
  -d '{ "sync_direction": "both" }'`}</Code>
            </Sub>
          </Section>

          <Section id="force-sync" title="Force Sync">
            <P>Trigger an immediate incremental sync outside of the normal schedule.</P>
            <Endpoint method="POST" path="/v1/calendars/:calendar_id/force-sync" />
            <Code>{`curl -X POST https://api.syncal.io/v1/calendars/cal_xyz789/force-sync`}</Code>
            <Code>{`{ "status": "sync_queued", "calendar_id": "cal_xyz789" }`}</Code>
            <Callout type="info">
              Returns immediately with <Mono>202 Accepted</Mono>. The sync runs asynchronously;
              listen for <Mono>calendar.synced</Mono> webhook or poll the SLO dashboard.
            </Callout>
          </Section>

          <Section id="outbound-wh" title="Outbound Webhooks">
            <Sub title="Supported event types">
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 7, marginBottom: 16 }}>
                {['calendar.synced', 'event.inbound.created', 'event.inbound.updated',
                  'event.inbound.deleted', 'event.inbound.pending_ack',
                  'event.created', 'event.updated', 'event.deleted'].map(t => <Mono key={t}>{t}</Mono>)}
              </div>
            </Sub>
            <Sub title="Register an endpoint">
              <Endpoint method="POST" path="/v1/tenant-webhooks" />
              <ParamTable rows={[
                ['tenant_id',   'string',   'yes', 'Your tenant ID'],
                ['url',         'string',   'yes', 'HTTPS endpoint'],
                ['event_types', 'string[]', 'no',  'Defaults to all event types'],
              ]} />
              <Code>{`curl -X POST https://api.syncal.io/v1/tenant-webhooks \\
  -H "Content-Type: application/json" \\
  -d '{ "tenant_id": "ten_abc123", "url": "https://yourapp.com/hooks/syncal" }'`}</Code>
              <Code>{`{ "id": "wh_111aaa", "signing_secret": "3f2a1b..." }`}</Code>
              <Callout type="warning">
                Save the <Mono>signing_secret</Mono> immediately — shown once, never stored in
                plaintext. Use it to verify <Mono>X-SynCal-Signature</Mono> on every delivery.
              </Callout>
            </Sub>
            <Sub title="Payload shape">
              <Code>{`POST https://yourapp.com/hooks/syncal
Content-Type: application/json
X-SynCal-Signature: sha256=<hmac_hex>

{
  "type":        "event.inbound.created",
  "ts":          1748390400,
  "delivery_id": "d8e4f3a2-...",   // idempotency key
  "data": {
    "calendar_id":       "cal_xyz789",
    "event_id":          "f47ac10b-...",
    "provider_event_id": "google_abcdef",
    "provider":          "google",
    "entity_id":         "usr_789",
    "title":             "Team Standup",
    "start_time":        "2026-06-01T09:00:00Z",
    "end_time":          "2026-06-01T09:15:00Z",
    "status":            "confirmed"
  }
}`}</Code>
            </Sub>
            <Sub title="Manage endpoints">
              <Endpoint method="GET"    path="/v1/tenant-webhooks?tenant_id=:id" desc="List all endpoints" />
              <Endpoint method="DELETE" path="/v1/tenant-webhooks/:webhook_id"   desc="Remove an endpoint" />
            </Sub>
          </Section>

          <Section id="inbound-wh" title="Inbound Push (Provider Webhooks)">
            <P>
              By default SynCal polls on a 6-hour safety schedule. Enable provider push subscriptions
              to reduce sync latency to under 15 seconds for Google and Outlook calendars.
            </P>
            <Sub title="Google — Watch channels">
              <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 12 }}>
                {[
                  ['Max TTL', '7 days — SynCal auto-renews at 36 hours'],
                  ['Delivery', 'HTTPS POST to the ingress endpoint per calendar change'],
                  ['Payload', 'Empty — SynCal triggers a full incremental sync on each notification'],
                  ['Fallback', '6-hour safety timer fires even if push is active'],
                ].map(([k, v], i, arr) => (
                  <div key={k} style={{ display: 'flex', gap: 16, padding: '9px 14px', fontSize: 12.5,
                    borderBottom: i < arr.length - 1 ? '1px solid var(--separator)' : 'none',
                    background: i % 2 === 0 ? 'transparent' : 'var(--surface-secondary)' }}>
                    <span style={{ width: 90, fontWeight: 600, color: 'var(--fg-secondary)', flexShrink: 0 }}>{k}</span>
                    <span style={{ color: 'var(--fg)' }}>{v}</span>
                  </div>
                ))}
              </div>
            </Sub>
            <Sub title="Microsoft — Graph subscriptions">
              <div style={{ border: '1px solid var(--separator)', borderRadius: 8, overflow: 'hidden', marginBottom: 12 }}>
                {[
                  ['Max TTL', '~72 hours — SynCal auto-renews at 36 hours'],
                  ['Validation', 'SynCal handles the validationToken handshake automatically'],
                  ['Lifecycle', 'Expiry lifecycle notifications handled; subscription renewed proactively'],
                  ['Fallback', '6-hour safety timer fires even if push is active'],
                ].map(([k, v], i, arr) => (
                  <div key={k} style={{ display: 'flex', gap: 16, padding: '9px 14px', fontSize: 12.5,
                    borderBottom: i < arr.length - 1 ? '1px solid var(--separator)' : 'none',
                    background: i % 2 === 0 ? 'transparent' : 'var(--surface-secondary)' }}>
                    <span style={{ width: 90, fontWeight: 600, color: 'var(--fg-secondary)', flexShrink: 0 }}>{k}</span>
                    <span style={{ color: 'var(--fg)' }}>{v}</span>
                  </div>
                ))}
              </div>
            </Sub>
          </Section>

        </div>
      </div>
    </div>
  );
}
