import { useAuth } from '../auth/AuthContext';
import React, { useState, useEffect, useCallback } from 'react';
import Card from '../components/Card';
import StatusIndicator from '../components/StatusIndicator';
import { Icon } from '../components/Icons';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const ALL_EVENT_TYPES = [
  'calendar.synced',
  'event.inbound.created',
  'event.inbound.pending_ack',
  'event.inbound.updated',
  'event.inbound.deleted',
  'event.created',
  'event.updated',
  'event.deleted',
];

// Payload schema for each event type — shown in the reference panel.
const EVENT_PAYLOADS = {
  'calendar.synced': {
    description: 'Fired after every successful inbound sync cycle.',
    fields: [
      { name: 'calendar_id',           type: 'string (uuid)',  required: true,  note: 'SynCal calendar ID' },
      { name: 'entity_id',             type: 'string',         required: true,  note: "Tenant's user identifier for this calendar's account" },
      { name: 'sync_type',             type: 'string',         required: true,  note: 'full_sync | webhook | safety_polling' },
      { name: 'events_synced',         type: 'number',         required: true,  note: 'Count of events processed this cycle' },
      { name: 'conflict_count',        type: 'number',         required: true,  note: 'Current number of unresolved conflicts' },
      { name: 'pending_inbound_count', type: 'number',         required: true,  note: 'Events awaiting tenant acknowledgement' },
      { name: 'entity_ids',            type: 'string[]',       required: true,  note: 'IDs of events touched this sync' },
    ],
  },
  'event.inbound.created': {
    description: 'A new event appeared on the provider calendar.',
    fields: [
      { name: 'event_id',          type: 'string (uuid)',    required: true,  note: 'SynCal event ID' },
      { name: 'calendar_id',       type: 'string (uuid)',    required: true,  note: 'SynCal calendar ID' },
      { name: 'provider_event_id', type: 'string',           required: true,  note: "Provider's native event ID" },
      { name: 'entity_id',         type: 'string',           required: true,  note: "Tenant's user identifier" },
      { name: 'account_id',        type: 'string (uuid)',    required: true,  note: 'SynCal account ID' },
      { name: 'provider',          type: 'string',           required: true,  note: 'google | outlook | caldav | ical' },
      { name: 'title',             type: 'string',           required: true,  note: 'Event title' },
      { name: 'start_time',        type: 'string (RFC3339)', required: true,  note: 'Start in UTC' },
      { name: 'end_time',          type: 'string (RFC3339)', required: true,  note: 'End in UTC' },
      { name: 'timezone',          type: 'string',           required: true,  note: 'IANA timezone identifier' },
      { name: 'status',            type: 'string',           required: true,  note: 'confirmed | tentative | cancelled' },
      { name: 'transparency',      type: 'string',           required: true,  note: 'opaque (busy) | transparent (free)' },
      { name: 'sync_state',        type: 'string',           required: true,  note: 'pending_inbound | synced | conflict' },
      { name: 'description',       type: 'string',           required: false, note: 'Event description, if set' },
      { name: 'location',          type: 'string',           required: false, note: 'Location string, if set' },
      { name: 'recurrence_rule',   type: 'string',           required: false, note: 'RRULE string for recurring events' },
    ],
  },
  'event.inbound.updated': {
    description: 'An existing provider event was modified.',
    fields: [
      { name: 'event_id',          type: 'string (uuid)',    required: true,  note: 'SynCal event ID' },
      { name: 'calendar_id',       type: 'string (uuid)',    required: true,  note: 'SynCal calendar ID' },
      { name: 'provider_event_id', type: 'string',           required: true,  note: "Provider's native event ID" },
      { name: 'entity_id',         type: 'string',           required: true,  note: "Tenant's user identifier" },
      { name: 'account_id',        type: 'string (uuid)',    required: true,  note: 'SynCal account ID' },
      { name: 'provider',          type: 'string',           required: true,  note: 'google | outlook | caldav | ical' },
      { name: 'title',             type: 'string',           required: true,  note: 'Updated event title' },
      { name: 'start_time',        type: 'string (RFC3339)', required: true,  note: 'Updated start in UTC' },
      { name: 'end_time',          type: 'string (RFC3339)', required: true,  note: 'Updated end in UTC' },
      { name: 'timezone',          type: 'string',           required: true,  note: 'IANA timezone identifier' },
      { name: 'status',            type: 'string',           required: true,  note: 'confirmed | tentative | cancelled' },
      { name: 'transparency',      type: 'string',           required: true,  note: 'opaque | transparent' },
      { name: 'sync_state',        type: 'string',           required: true,  note: 'pending_inbound | synced | conflict' },
      { name: 'description',       type: 'string',           required: false, note: 'Event description, if set' },
      { name: 'location',          type: 'string',           required: false, note: 'Location string, if set' },
      { name: 'recurrence_rule',   type: 'string',           required: false, note: 'RRULE string for recurring events' },
    ],
  },
  'event.inbound.pending_ack': {
    description: 'An inbound event change needs your acknowledgement before SynCal will sync it outbound.',
    fields: [
      { name: 'event_id',          type: 'string (uuid)',    required: true,  note: 'SynCal event ID' },
      { name: 'calendar_id',       type: 'string (uuid)',    required: true,  note: 'SynCal calendar ID' },
      { name: 'provider_event_id', type: 'string',           required: true,  note: "Provider's native event ID" },
      { name: 'entity_id',         type: 'string',           required: true,  note: "Tenant's user identifier" },
      { name: 'account_id',        type: 'string (uuid)',    required: true,  note: 'SynCal account ID' },
      { name: 'provider',          type: 'string',           required: true,  note: 'google | outlook | caldav | ical' },
      { name: 'title',             type: 'string',           required: true,  note: 'Event title' },
      { name: 'start_time',        type: 'string (RFC3339)', required: true,  note: 'Start in UTC' },
      { name: 'end_time',          type: 'string (RFC3339)', required: true,  note: 'End in UTC' },
      { name: 'timezone',          type: 'string',           required: true,  note: 'IANA timezone identifier' },
      { name: 'status',            type: 'string',           required: true,  note: 'confirmed | tentative | cancelled' },
      { name: 'transparency',      type: 'string',           required: true,  note: 'opaque | transparent' },
      { name: 'sync_state',        type: 'string',           required: true,  note: 'Always pending_inbound' },
    ],
  },
  'event.inbound.deleted': {
    description: 'An event was removed from the provider calendar.',
    fields: [
      { name: 'event_id',          type: 'string (uuid)', required: true,  note: 'SynCal event ID' },
      { name: 'calendar_id',       type: 'string (uuid)', required: true,  note: 'SynCal calendar ID' },
      { name: 'provider_event_id', type: 'string',        required: true,  note: "Provider's native event ID" },
      { name: 'entity_id',         type: 'string',        required: true,  note: "Tenant's user identifier" },
      { name: 'account_id',        type: 'string (uuid)', required: true,  note: 'SynCal account ID' },
      { name: 'provider',          type: 'string',        required: true,  note: 'google | outlook | caldav | ical' },
    ],
  },
  'event.created': {
    description: 'A tenant-initiated event create was successfully written to the provider.',
    fields: [
      { name: 'job_id',            type: 'string (uuid)',    required: true,  note: 'Idempotency key for this write job' },
      { name: 'event_id',          type: 'string (uuid)',    required: true,  note: 'SynCal event ID' },
      { name: 'calendar_id',       type: 'string (uuid)',    required: true,  note: 'SynCal calendar ID' },
      { name: 'provider_event_id', type: 'string',           required: true,  note: "Provider-assigned event ID after creation" },
      { name: 'provider',          type: 'string',           required: true,  note: 'google | outlook | caldav' },
      { name: 'entity_id',         type: 'string',           required: true,  note: "Tenant's user identifier" },
      { name: 'operation',         type: 'string',           required: true,  note: 'Always create' },
      { name: 'title',             type: 'string',           required: true,  note: 'Event title as submitted' },
      { name: 'start_time',        type: 'string (RFC3339)', required: true,  note: 'Start in UTC' },
      { name: 'end_time',          type: 'string (RFC3339)', required: true,  note: 'End in UTC' },
      { name: 'timezone',          type: 'string',           required: false, note: 'IANA timezone identifier' },
      { name: 'status',            type: 'string',           required: false, note: 'confirmed | tentative | cancelled' },
      { name: 'transparency',      type: 'string',           required: false, note: 'opaque | transparent' },
      { name: 'description',       type: 'string',           required: false, note: 'Event description' },
      { name: 'location',          type: 'string',           required: false, note: 'Location string' },
      { name: 'recurrence_rule',   type: 'string',           required: false, note: 'RRULE string' },
      { name: 'is_all_day',        type: 'boolean',          required: false, note: 'Present and true for all-day events' },
      { name: 'date_only_start',   type: 'string (YYYY-MM-DD)', required: false, note: 'For all-day events only' },
      { name: 'date_only_end',     type: 'string (YYYY-MM-DD)', required: false, note: 'For all-day events only' },
      { name: 'conference_url',    type: 'string',           required: false, note: 'Video call link' },
      { name: 'attendees',         type: 'array',            required: false, note: '[{ email, name }] if attendees were specified' },
    ],
  },
  'event.updated': {
    description: 'A tenant-initiated event update was successfully written to the provider.',
    fields: [
      { name: 'job_id',            type: 'string (uuid)',    required: true,  note: 'Idempotency key for this write job' },
      { name: 'event_id',          type: 'string (uuid)',    required: true,  note: 'SynCal event ID' },
      { name: 'calendar_id',       type: 'string (uuid)',    required: true,  note: 'SynCal calendar ID' },
      { name: 'provider_event_id', type: 'string',           required: true,  note: "Provider's native event ID" },
      { name: 'provider',          type: 'string',           required: true,  note: 'google | outlook | caldav' },
      { name: 'entity_id',         type: 'string',           required: true,  note: "Tenant's user identifier" },
      { name: 'operation',         type: 'string',           required: true,  note: 'Always update' },
      { name: 'title',             type: 'string',           required: true,  note: 'Updated event title' },
      { name: 'start_time',        type: 'string (RFC3339)', required: true,  note: 'Updated start in UTC' },
      { name: 'end_time',          type: 'string (RFC3339)', required: true,  note: 'Updated end in UTC' },
      { name: 'timezone',          type: 'string',           required: false, note: 'IANA timezone identifier' },
      { name: 'status',            type: 'string',           required: false, note: 'confirmed | tentative | cancelled' },
      { name: 'transparency',      type: 'string',           required: false, note: 'opaque | transparent' },
      { name: 'description',       type: 'string',           required: false, note: 'Event description' },
      { name: 'location',          type: 'string',           required: false, note: 'Location string' },
      { name: 'recurrence_rule',   type: 'string',           required: false, note: 'RRULE string' },
      { name: 'conference_url',    type: 'string',           required: false, note: 'Video call link' },
      { name: 'attendees',         type: 'array',            required: false, note: '[{ email, name }]' },
    ],
  },
  'event.deleted': {
    description: 'A tenant-initiated event deletion was successfully written to the provider.',
    fields: [
      { name: 'job_id',            type: 'string (uuid)', required: true, note: 'Idempotency key for this write job' },
      { name: 'event_id',          type: 'string (uuid)', required: true, note: 'SynCal event ID' },
      { name: 'calendar_id',       type: 'string (uuid)', required: true, note: 'SynCal calendar ID' },
      { name: 'provider_event_id', type: 'string',        required: true, note: "Provider's native event ID" },
      { name: 'provider',          type: 'string',        required: true, note: 'google | outlook | caldav' },
      { name: 'entity_id',         type: 'string',        required: true, note: "Tenant's user identifier" },
      { name: 'operation',         type: 'string',        required: true, note: 'Always delete' },
    ],
  },
};

// ── Payload Reference ─────────────────────────────────────────────────────────

const EVENT_TYPE_COLORS = {
  'calendar.synced':          'var(--accent0)',
  'event.inbound.created':    'var(--mac-green)',
  'event.inbound.updated':    'var(--mac-orange)',
  'event.inbound.pending_ack':'var(--mac-yellow, #f5c518)',
  'event.inbound.deleted':    'var(--mac-red)',
  'event.created':            'var(--mac-green)',
  'event.updated':            'var(--mac-orange)',
  'event.deleted':            'var(--mac-red)',
};

function FieldTable({ fields }) {
  return (
    <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 12 }}>
      <thead>
        <tr style={{ borderBottom: '1px solid var(--border)' }}>
          <th style={{ textAlign: 'left', padding: '5px 8px', color: 'var(--fg-secondary)', fontWeight: 500, width: '28%' }}>Field</th>
          <th style={{ textAlign: 'left', padding: '5px 8px', color: 'var(--fg-secondary)', fontWeight: 500, width: '22%' }}>Type</th>
          <th style={{ textAlign: 'left', padding: '5px 8px', color: 'var(--fg-secondary)', fontWeight: 500, width: '10%' }}>Req.</th>
          <th style={{ textAlign: 'left', padding: '5px 8px', color: 'var(--fg-secondary)', fontWeight: 500 }}>Description</th>
        </tr>
      </thead>
      <tbody>
        {fields.map((f, i) => (
          <tr key={f.name} style={{ background: i % 2 === 0 ? 'transparent' : 'rgba(255,255,255,0.02)' }}>
            <td style={{ padding: '5px 8px', fontFamily: 'var(--font-mono)', color: 'var(--accent0)', verticalAlign: 'top' }}>{f.name}</td>
            <td style={{ padding: '5px 8px', fontFamily: 'var(--font-mono)', fontSize: 11, color: 'var(--fg-tertiary)', verticalAlign: 'top' }}>{f.type}</td>
            <td style={{ padding: '5px 8px', verticalAlign: 'top' }}>
              {f.required
                ? <span style={{ color: 'var(--mac-red)', fontWeight: 600 }}>✓</span>
                : <span style={{ color: 'var(--fg-tertiary)' }}>—</span>}
            </td>
            <td style={{ padding: '5px 8px', color: 'var(--fg-secondary)', verticalAlign: 'top' }}>{f.note}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function PayloadReference() {
  const [open, setOpen] = useState(null); // event type string or null

  return (
    <div style={{ marginTop: 28 }}>
      <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 12, color: 'var(--fg-primary)' }}>
        Payload Reference
      </div>
      <div style={{ fontSize: 12, color: 'var(--fg-secondary)', marginBottom: 14 }}>
        Every webhook POST has the same envelope. Click an event type to see its <code style={{ fontFamily: 'var(--font-mono)' }}>data</code> fields.
      </div>

      {/* Common envelope */}
      <div style={{ background: 'var(--surface)', borderRadius: 8, padding: '12px 14px', marginBottom: 16, fontFamily: 'var(--font-mono)', fontSize: 11, lineHeight: 1.7, color: 'var(--fg-secondary)' }}>
        <span style={{ color: 'var(--fg-tertiary)' }}>{'// Common envelope (all event types)'}</span>{'\n'}
        {'{'}{'\n'}
        {'  '}<span style={{ color: 'var(--accent0)' }}>type</span>{':        '}<span style={{ color: 'var(--mac-green)' }}>"event.inbound.created"</span>{',  '}
        <span style={{ color: 'var(--fg-tertiary)' }}>{'// event type string'}</span>{'\n'}
        {'  '}<span style={{ color: 'var(--accent0)' }}>data</span>{':        '}<span style={{ color: 'var(--fg-tertiary)' }}>{'{ … }'}   </span>
        <span style={{ color: 'var(--fg-tertiary)' }}>{'// payload specific to type (see below)'}</span>{'\n'}
        {'  '}<span style={{ color: 'var(--accent0)' }}>ts</span>{':          '}<span style={{ color: 'var(--mac-orange)' }}>1748736000</span>{',           '}
        <span style={{ color: 'var(--fg-tertiary)' }}>{'// Unix timestamp (seconds)'}</span>{'\n'}
        {'  '}<span style={{ color: 'var(--accent0)' }}>delivery_id</span>{': '}<span style={{ color: 'var(--mac-green)' }}>"uuid"</span>{',               '}
        <span style={{ color: 'var(--fg-tertiary)' }}>{'// idempotency key — deduplicate on this'}</span>{'\n'}
        {'}'}
      </div>

      {/* Per-event-type panels */}
      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        {ALL_EVENT_TYPES.map(t => {
          const schema = EVENT_PAYLOADS[t];
          const isOpen = open === t;
          const color = EVENT_TYPE_COLORS[t] || 'var(--accent0)';
          return (
            <div key={t} style={{ border: '1px solid var(--border)', borderRadius: 8, overflow: 'hidden' }}>
              <button
                onClick={() => setOpen(isOpen ? null : t)}
                style={{
                  width: '100%', display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                  padding: '10px 14px', background: 'var(--surface)', border: 'none', cursor: 'pointer',
                  textAlign: 'left', gap: 12,
                }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                  <span style={{ fontFamily: 'var(--font-mono)', fontSize: 12, fontWeight: 600, color }}>{t}</span>
                  <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>{schema.description}</span>
                </div>
                <span style={{ fontSize: 11, color: 'var(--fg-tertiary)', flexShrink: 0 }}>
                  {schema.fields.length} fields {isOpen ? '▲' : '▼'}
                </span>
              </button>
              {isOpen && (
                <div style={{ borderTop: '1px solid var(--border)', padding: '10px 8px 6px' }}>
                  <FieldTable fields={schema.fields} />
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

function SecretModal({ secret, onClose }) {
  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.3)', backdropFilter: 'blur(4px)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000 }}>
      <div className="glass-card" style={{ width: 460, padding: 24 }}>
        <h3 style={{ fontSize: 15, fontWeight: 600, marginBottom: 12 }}>Signing Secret</h3>
        <div style={{ fontSize: 12, color: 'var(--mac-orange)', background: 'rgba(255,149,0,0.1)', padding: '8px 12px', borderRadius: 6, marginBottom: 14, display: 'flex', gap: 8, alignItems: 'flex-start' }}>
          <Icon.Warning size={14} color="var(--mac-orange)" style={{ marginTop: 1, flexShrink: 0 }} />
          Copy this secret now. It will not be shown again.
        </div>
        <div style={{ background: 'var(--surface)', padding: '10px 14px', borderRadius: 6, fontFamily: 'var(--font-mono)', fontSize: 12, wordBreak: 'break-all', marginBottom: 16 }}>
          {secret}
        </div>
        <div style={{ fontSize: 12, color: 'var(--fg-secondary)', marginBottom: 16, lineHeight: 1.5 }}>
          Use this secret to verify incoming payloads. Each request includes an <code>X-SynCal-Signature</code> header
          computed as <code>sha256=HMAC-SHA256(secret, body)</code>.
        </div>
        <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
          <button className="mac-btn" onClick={() => navigator.clipboard.writeText(secret)} style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}><Icon.Copy size={13} /> Copy</button>
          <button className="mac-btn mac-btn-primary" onClick={onClose}>Done</button>
        </div>
      </div>
    </div>
  );
}

function AddWebhookModal({ tenantId, onClose, onCreated }) {
  const { authFetch } = useAuth();
  const [url, setUrl] = useState('');
  const [eventTypes, setEventTypes] = useState([
    'calendar.synced',
    'event.inbound.created',
    'event.inbound.pending_ack',
    'event.inbound.updated',
    'event.inbound.deleted',
    'event.created',
    'event.updated',
    'event.deleted',
  ]);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  const toggleType = (t) => setEventTypes(prev => prev.includes(t) ? prev.filter(x => x !== t) : [...prev, t]);

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!url.startsWith('https://')) { setError('URL must start with https://'); return; }
    if (eventTypes.length === 0) { setError('Select at least one event type'); return; }
    setSubmitting(true); setError('');
    const res = await authFetch(`${API_BASE}/v1/tenant-webhooks`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ tenant_id: tenantId, url, event_types: eventTypes }),
    });
    const data = await res.json();
    if (res.ok) { onCreated(data.signing_secret); }
    else { setError(data.error || 'Failed to register webhook'); setSubmitting(false); }
  };

  return (
    <div style={{ position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.3)', backdropFilter: 'blur(4px)', display: 'flex', alignItems: 'center', justifyContent: 'center', zIndex: 1000 }}>
      <div className="glass-card" style={{ width: 480, padding: 24 }}>
        <h3 style={{ fontSize: 15, fontWeight: 600, marginBottom: 20 }}>Register Outbound Webhook</h3>
        {error && <div style={{ background: 'rgba(255,59,48,0.08)', border: '1px solid rgba(255,59,48,0.2)', borderRadius: 8, padding: '8px 12px', fontSize: 13, color: 'var(--mac-red)', marginBottom: 12 }}>{error}</div>}
        <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div>
            <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 5, color: 'var(--fg-secondary)' }}>Endpoint URL *</label>
            <input className="mac-input" type="url" placeholder="https://yourapp.com/webhooks/syncal" value={url} onChange={e => setUrl(e.target.value)} required />
          </div>
          <div>
            <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 8, color: 'var(--fg-secondary)' }}>Event Types</label>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
              {ALL_EVENT_TYPES.map(t => (
                <label key={t} style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer', fontSize: 13 }}>
                  <input type="checkbox" checked={eventTypes.includes(t)} onChange={() => toggleType(t)} />
                  <span style={{ fontFamily: 'var(--font-mono)', fontSize: 12 }}>{t}</span>
                </label>
              ))}
            </div>
          </div>
          <div style={{ display: 'flex', gap: 8, justifyContent: 'flex-end' }}>
            <button type="button" className="mac-btn" onClick={onClose} disabled={submitting}>Cancel</button>
            <button type="submit" className="mac-btn mac-btn-primary" disabled={submitting}>{submitting ? 'Registering…' : 'Register'}</button>
          </div>
        </form>
      </div>
    </div>
  );
}

export default function PushWebhooks({ tenantId }) {
  const { authFetch } = useAuth();
  const [webhooks, setWebhooks] = useState([]);
  const [loading, setLoading] = useState(true);
  const [showAdd, setShowAdd] = useState(false);
  const [newSecret, setNewSecret] = useState(null);

  const load = useCallback(() => {
    if (!tenantId) return;
    setLoading(true);
    authFetch(`${API_BASE}/v1/tenant-webhooks?tenant_id=${tenantId}`)
      .then(r => r.json())
      .then(data => { setWebhooks(Array.isArray(data) ? data : []); setLoading(false); })
      .catch(() => setLoading(false));
  }, [tenantId]);

  useEffect(() => { load(); }, [load]);

  const deleteWebhook = async (id) => {
    if (!confirm('Remove this webhook endpoint?')) return;
    await authFetch(`${API_BASE}/v1/tenant-webhooks/${id}`, { method: 'DELETE' });
    load();
  };

  if (loading) return <div className="initial-loading"><div className="spinner" />Loading Webhooks…</div>;

  return (
    <div>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: 20 }}>
        <div>
          <div className="section-title" style={{ marginBottom: 2 }}>Outbound Webhooks</div>
          <div className="section-subtitle">SynCal → your app · register HTTPS endpoints to receive signed event notifications in real time</div>
        </div>
        <button className="mac-btn mac-btn-primary" onClick={() => setShowAdd(true)}>+ Register Endpoint</button>
      </div>

      <Card title="How it works" style={{ marginBottom: 20 }}>
        <div style={{ fontSize: 13, color: 'var(--fg-secondary)', lineHeight: 1.7 }}>
          <p style={{ margin: '0 0 8px' }}>Each registered endpoint receives an HTTPS POST when a subscribed event occurs.
          Verify authenticity by checking the <code style={{ fontFamily: 'var(--font-mono)', fontSize: 12 }}>X-SynCal-Signature</code> header:</p>
          <pre style={{ background: 'var(--surface)', padding: '10px 14px', borderRadius: 6, fontSize: 11, overflowX: 'auto', margin: 0 }}>
{`expectedSig = "sha256=" + HMAC-SHA256(signingSecret, rawBody)
assert request.headers["X-SynCal-Signature"] == expectedSig`}
          </pre>
        </div>
      </Card>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
        {webhooks.map(wh => (
          <div key={wh.id} className="card-surface" style={{ padding: '16px 20px' }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 12 }}>
              <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 6 }}>
                  <span style={{ fontFamily: 'var(--font-mono)', fontSize: 13, fontWeight: 500, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{wh.url}</span>
                  <StatusIndicator status={wh.active ? 'success' : 'error'} label={wh.active ? 'active' : 'failing'} />
                </div>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginBottom: 6 }}>
                  {(wh.event_types || []).map(t => (
                    <span key={t} style={{ fontFamily: 'var(--font-mono)', fontSize: 11, padding: '2px 6px', borderRadius: 5, background: 'var(--surface)', color: 'var(--accent0)' }}>{t}</span>
                  ))}
                </div>
                <div style={{ fontSize: 12, color: 'var(--fg-tertiary)', display: 'flex', gap: 16 }}>
                  {wh.failure_count > 0 && <span style={{ color: 'var(--mac-red)' }}>{wh.failure_count} failures</span>}
                  {wh.last_delivery_at && wh.last_delivery_at !== '0001-01-01T00:00:00Z' && (
                    <span>Last delivery: {new Date(wh.last_delivery_at).toLocaleString()}</span>
                  )}
                </div>
              </div>
              <button className="mac-btn mac-btn-danger" style={{ fontSize: 12, flexShrink: 0 }} onClick={() => deleteWebhook(wh.id)}>Remove</button>
            </div>
          </div>
        ))}
        {webhooks.length === 0 && (
          <Card title="No endpoints registered">
            <p style={{ fontSize: 13, color: 'var(--fg-secondary)', margin: 0 }}>
              Register an HTTPS endpoint to start receiving real-time event notifications.
            </p>
          </Card>
        )}
      </div>

      <PayloadReference />

      {showAdd && (
        <AddWebhookModal
          tenantId={tenantId}
          onClose={() => setShowAdd(false)}
          onCreated={(secret) => { setShowAdd(false); setNewSecret(secret); load(); }}
        />
      )}
      {newSecret && <SecretModal secret={newSecret} onClose={() => setNewSecret(null)} />}
    </div>
  );
}
