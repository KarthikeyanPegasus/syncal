import React, { useState, useEffect, useCallback } from 'react';
import Card from '../components/Card';
import StatusIndicator from '../components/StatusIndicator';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
const DAY_SHORT = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

function minutesToTime(min) {
  const h = Math.floor(min / 60).toString().padStart(2, '0');
  const m = (min % 60).toString().padStart(2, '0');
  return `${h}:${m}`;
}
function timeToMinutes(t) {
  const [h, m] = t.split(':').map(Number);
  return h * 60 + m;
}

const DEFAULT_RULES = [1, 2, 3, 4, 5].map(wd => ({
  weekday: wd, start_minute: 540, end_minute: 1020, timezone: 'UTC', enabled: true,
}));

function ScheduleEditor({ accountId, onSaved }) {
  const [rules, setRules] = useState(DEFAULT_RULES.map(r => ({ ...r })));
  const [timezone, setTimezone] = useState('UTC');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!accountId) return;
    setLoading(true);
    fetch(`${API_BASE}/v1/accounts/${accountId}/availability-rules`)
      .then(r => r.json())
      .then(data => {
        if (Array.isArray(data) && data.length > 0) {
          const tz = data[0].timezone || 'UTC';
          setTimezone(tz);
          const filled = [0, 1, 2, 3, 4, 5, 6].map(wd => {
            const existing = data.find(r => r.weekday === wd);
            return existing
              ? { weekday: wd, start_minute: existing.start_minute, end_minute: existing.end_minute, timezone: tz, enabled: true }
              : { weekday: wd, start_minute: 540, end_minute: 1020, timezone: tz, enabled: false };
          });
          setRules(filled);
        } else {
          setRules(DEFAULT_RULES.map(r => ({ ...r, timezone: 'UTC' })).concat(
            [0, 6].map(wd => ({ weekday: wd, start_minute: 540, end_minute: 1020, timezone: 'UTC', enabled: false }))
          ).sort((a, b) => a.weekday - b.weekday));
        }
        setLoading(false);
      })
      .catch(() => setLoading(false));
  }, [accountId]);

  const toggle = (wd) => setRules(r => r.map(x => x.weekday === wd ? { ...x, enabled: !x.enabled } : x));
  const setStart = (wd, val) => setRules(r => r.map(x => x.weekday === wd ? { ...x, start_minute: timeToMinutes(val) } : x));
  const setEnd = (wd, val) => setRules(r => r.map(x => x.weekday === wd ? { ...x, end_minute: timeToMinutes(val) } : x));

  const save = async () => {
    setSaving(true);
    const payload = rules
      .filter(r => r.enabled)
      .map(r => ({ weekday: r.weekday, start_minute: r.start_minute, end_minute: r.end_minute, timezone }));
    await fetch(`${API_BASE}/v1/accounts/${accountId}/availability-rules`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ rules: payload }),
    });
    setSaving(false);
    onSaved?.();
  };

  if (loading) return <div style={{ padding: 24, textAlign: 'center' }}><div className="spinner" /></div>;

  return (
    <div style={{ padding: '4px 0' }}>
      <div style={{ display: 'flex', gap: 12, alignItems: 'center', marginBottom: 16 }}>
        <label style={{ fontSize: 13, fontWeight: 500 }}>Timezone</label>
        <select className="mac-input" style={{ maxWidth: 220 }} value={timezone} onChange={e => setTimezone(e.target.value)}>
          {['UTC', 'America/New_York', 'America/Chicago', 'America/Denver', 'America/Los_Angeles',
            'Europe/London', 'Europe/Paris', 'Europe/Berlin', 'Asia/Tokyo', 'Asia/Singapore',
            'Asia/Kolkata', 'Australia/Sydney'].map(tz => (
            <option key={tz} value={tz}>{tz}</option>
          ))}
        </select>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        {rules.sort((a, b) => a.weekday - b.weekday).map(rule => (
          <div key={rule.weekday} style={{
            display: 'flex', alignItems: 'center', gap: 12, padding: '10px 14px',
            borderRadius: 8, background: rule.enabled ? 'var(--surface)' : 'transparent',
            border: '1px solid var(--separator)',
            opacity: rule.enabled ? 1 : 0.5,
          }}>
            <label style={{ display: 'flex', alignItems: 'center', gap: 8, cursor: 'pointer', width: 90 }}>
              <input type="checkbox" checked={rule.enabled} onChange={() => toggle(rule.weekday)} />
              <span style={{ fontSize: 13, fontWeight: rule.enabled ? 600 : 400 }}>{DAY_SHORT[rule.weekday]}</span>
            </label>
            {rule.enabled ? (
              <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                <input type="time" className="mac-input" style={{ width: 110 }}
                  value={minutesToTime(rule.start_minute)}
                  onChange={e => setStart(rule.weekday, e.target.value)}
                />
                <span style={{ color: 'var(--fg-secondary)', fontSize: 13 }}>to</span>
                <input type="time" className="mac-input" style={{ width: 110 }}
                  value={minutesToTime(rule.end_minute)}
                  onChange={e => setEnd(rule.weekday, e.target.value)}
                />
                <span style={{ fontSize: 12, color: 'var(--fg-secondary)' }}>
                  {Math.round((rule.end_minute - rule.start_minute) / 60 * 10) / 10}h
                </span>
              </div>
            ) : (
              <span style={{ fontSize: 12, color: 'var(--fg-tertiary)' }}>Unavailable</span>
            )}
          </div>
        ))}
      </div>

      <div style={{ marginTop: 16, display: 'flex', justifyContent: 'flex-end' }}>
        <button className="mac-btn mac-btn-primary" onClick={save} disabled={saving}>
          {saving ? 'Saving…' : 'Save Availability'}
        </button>
      </div>
    </div>
  );
}

export default function AvailabilityRules({ tenantId }) {
  const [accounts, setAccounts] = useState([]);
  const [selectedAccount, setSelectedAccount] = useState(null);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    if (!tenantId) return;
    fetch(`${API_BASE}/v1/tenants/${tenantId}/accounts`)
      .then(r => r.json())
      .then(data => {
        const list = Array.isArray(data) ? data : [];
        setAccounts(list);
        if (list.length > 0) setSelectedAccount(list[0]);
      });
  }, [tenantId]);

  return (
    <div>
      <div className="section-title">Availability Rules</div>
      <div className="section-subtitle">Configure working hours per connected calendar account</div>

      {accounts.length > 1 && (
        <div style={{ display: 'flex', gap: 8, marginBottom: 20, flexWrap: 'wrap' }}>
          {accounts.map(a => (
            <button
              key={a.id}
              className={`mac-btn ${selectedAccount?.id === a.id ? 'mac-btn-primary' : ''}`}
              onClick={() => { setSelectedAccount(a); setSaved(false); }}
            >
              {a.email}
            </button>
          ))}
        </div>
      )}

      {selectedAccount ? (
        <Card title={`${selectedAccount.email} — Working Hours`}>
          {saved && (
            <div style={{ marginBottom: 12 }}>
              <StatusIndicator status="success" label="Availability saved" />
            </div>
          )}
          <ScheduleEditor
            accountId={selectedAccount.id}
            onSaved={() => setSaved(true)}
          />
        </Card>
      ) : (
        <Card title="No accounts">
          <p style={{ color: 'var(--fg-secondary)', fontSize: 13 }}>
            Connect a calendar account first to configure availability.
          </p>
        </Card>
      )}

      {accounts.length > 0 && (
        <Card title="About Availability Rules" style={{ marginTop: 16 }}>
          <p style={{ fontSize: 13, color: 'var(--fg-secondary)', lineHeight: 1.6, margin: 0 }}>
            Availability rules define when an account holder is open for meetings. These rules are used when
            calculating free slots for scheduling links. Each rule defines the working hours for a specific day
            of the week. Slots outside these windows are never offered to invitees.
          </p>
        </Card>
      )}
    </div>
  );
}
