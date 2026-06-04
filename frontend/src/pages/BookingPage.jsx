import React, { useState, useEffect } from 'react';
import { useParams } from 'react-router-dom';
import { Icon } from '../components/Icons';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const MONTH_NAMES = ['January','February','March','April','May','June','July','August','September','October','November','December'];
const DAY_NAMES = ['Sun','Mon','Tue','Wed','Thu','Fri','Sat'];

function formatTime(iso) {
  return new Date(iso).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}
function formatDate(iso) {
  const d = new Date(iso);
  return d.toLocaleDateString([], { weekday: 'long', month: 'long', day: 'numeric' });
}

// Minimal calendar grid to pick a date
function DatePicker({ availableDates, selected, onSelect }) {
  const today = new Date();
  const [year, setYear] = useState(today.getFullYear());
  const [month, setMonth] = useState(today.getMonth());

  const firstDay = new Date(year, month, 1).getDay();
  const daysInMonth = new Date(year, month + 1, 0).getDate();

  const dateStr = (d) => `${year}-${String(month + 1).padStart(2, '0')}-${String(d).padStart(2, '0')}`;
  const isAvailable = (d) => availableDates.includes(dateStr(d));

  const prevMonth = () => { if (month === 0) { setYear(y => y - 1); setMonth(11); } else setMonth(m => m - 1); };
  const nextMonth = () => { if (month === 11) { setYear(y => y + 1); setMonth(0); } else setMonth(m => m + 1); };

  const cells = [];
  for (let i = 0; i < firstDay; i++) cells.push(null);
  for (let d = 1; d <= daysInMonth; d++) cells.push(d);

  return (
    <div style={{ userSelect: 'none' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 12 }}>
        <button onClick={prevMonth} style={{ background: 'none', border: 'none', cursor: 'pointer', fontSize: 16, color: 'var(--fg-secondary)', padding: '4px 8px' }}>‹</button>
        <span style={{ fontWeight: 600, fontSize: 14 }}>{MONTH_NAMES[month]} {year}</span>
        <button onClick={nextMonth} style={{ background: 'none', border: 'none', cursor: 'pointer', fontSize: 16, color: 'var(--fg-secondary)', padding: '4px 8px' }}>›</button>
      </div>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(7, 1fr)', gap: 2, marginBottom: 4 }}>
        {DAY_NAMES.map(d => <div key={d} style={{ textAlign: 'center', fontSize: 11, fontWeight: 600, color: 'var(--fg-tertiary)', padding: '4px 0' }}>{d}</div>)}
      </div>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(7, 1fr)', gap: 2 }}>
        {cells.map((d, i) => {
          if (!d) return <div key={`e${i}`} />;
          const ds = dateStr(d);
          const avail = isAvailable(d);
          const sel = ds === selected;
          const isPast = new Date(ds) < new Date(today.toISOString().split('T')[0]);
          return (
            <button key={ds} disabled={!avail || isPast} onClick={() => onSelect(ds)} style={{
              width: '100%', aspectRatio: '1', borderRadius: 8, border: 'none', cursor: avail && !isPast ? 'pointer' : 'default',
              fontSize: 13, fontWeight: sel ? 700 : 400,
              background: sel ? 'var(--accent0)' : avail && !isPast ? 'var(--surface)' : 'transparent',
              color: sel ? 'white' : avail && !isPast ? 'var(--fg)' : 'var(--fg-tertiary)',
              transition: 'all 0.1s ease',
            }}>
              {d}
            </button>
          );
        })}
      </div>
    </div>
  );
}

export default function BookingPage() {
  const { slug } = useParams();
  const [linkData, setLinkData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  const [selectedDate, setSelectedDate] = useState('');
  const [selectedSlot, setSelectedSlot] = useState(null);
  const [step, setStep] = useState(1); // 1=pick time, 2=details, 3=confirmed

  const [form, setForm] = useState({ name: '', email: '', notes: '' });
  const [submitting, setSubmitting] = useState(false);
  const [booking, setBooking] = useState(null);

  useEffect(() => {
    fetch(`${API_BASE}/v1/book/${slug}`)
      .then(r => r.json())
      .then(data => {
        if (data.error) { setError(data.error); setLoading(false); return; }
        setLinkData(data);
        // Pre-select first available date
        const dates = Object.keys(data.slots_by_date || {}).sort();
        if (dates.length > 0) setSelectedDate(dates[0]);
        setLoading(false);
      })
      .catch(() => { setError('Failed to load booking page.'); setLoading(false); });
  }, [slug]);

  const availableDates = linkData ? Object.keys(linkData.slots_by_date || {}).sort() : [];
  const slotsForDate = (selectedDate && linkData?.slots_by_date?.[selectedDate]) || [];

  const handleBook = async (e) => {
    e.preventDefault();
    if (!selectedSlot) return;
    setSubmitting(true);
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone || linkData.timezone;
    const res = await fetch(`${API_BASE}/v1/book/${slug}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        invitee_name: form.name,
        invitee_email: form.email,
        notes: form.notes,
        start: selectedSlot.start,
        end: selectedSlot.end,
        timezone: tz,
      }),
    });
    const data = await res.json();
    if (res.ok) { setBooking(data); setStep(3); }
    else { setError(data.error || 'Booking failed. Please try again.'); }
    setSubmitting(false);
  };

  if (loading) {
    return (
      <div style={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'var(--bg)' }}>
        <div className="spinner" />
      </div>
    );
  }

  if (error) {
    return (
      <div style={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'var(--bg)' }}>
        <div className="card-surface" style={{ padding: 32, textAlign: 'center', maxWidth: 360 }}>
          <div style={{ marginBottom: 12, display: 'flex', justifyContent: 'center' }}><Icon.Calendar size={40} color="var(--fg-tertiary)" /></div>
          <h2 style={{ fontSize: 18, fontWeight: 600, marginBottom: 8 }}>Page Not Found</h2>
          <p style={{ color: 'var(--fg-secondary)', fontSize: 14, margin: 0 }}>{error}</p>
        </div>
      </div>
    );
  }

  // Confirmed screen
  if (step === 3 && booking) {
    return (
      <div style={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', background: 'var(--bg)' }}>
        <div className="card-surface" style={{ padding: 40, textAlign: 'center', maxWidth: 420 }}>
          <div style={{ width: 56, height: 56, borderRadius: 28, background: '#34C75915', display: 'flex', alignItems: 'center', justifyContent: 'center', margin: '0 auto 16px' }}><Icon.CheckCircle size={28} color="#34C759" /></div>
          <h2 style={{ fontSize: 20, fontWeight: 700, color: '#34C759', marginBottom: 8 }}>Confirmed!</h2>
          <p style={{ fontSize: 15, fontWeight: 500, marginBottom: 4 }}>{linkData.title}</p>
          <p style={{ fontSize: 14, color: 'var(--fg-secondary)', marginBottom: 16 }}>
            {formatDate(selectedSlot.start)}<br />
            {formatTime(selectedSlot.start)} – {formatTime(selectedSlot.end)}
          </p>
          <p style={{ fontSize: 13, color: 'var(--fg-secondary)', margin: 0 }}>
            A calendar invitation has been sent to <strong>{form.email}</strong>.
          </p>
        </div>
      </div>
    );
  }

  return (
    <div style={{ minHeight: '100vh', background: 'var(--bg)', padding: '40px 16px', display: 'flex', justifyContent: 'center' }}>
      <div style={{ width: '100%', maxWidth: 840 }}>
        {/* Header */}
        <div style={{ marginBottom: 28, textAlign: 'center' }}>
          <div style={{ width: 44, height: 44, borderRadius: 12, background: 'var(--accent0)', color: 'white', display: 'flex', alignItems: 'center', justifyContent: 'center', margin: '0 auto 12px' }}><Icon.Calendar size={22} color="white" /></div>
          <h1 style={{ fontSize: 22, fontWeight: 700, marginBottom: 4 }}>{linkData.title}</h1>
          {linkData.description && <p style={{ fontSize: 14, color: 'var(--fg-secondary)', margin: 0 }}>{linkData.description}</p>}
          <div style={{ display: 'flex', gap: 16, justifyContent: 'center', marginTop: 10, fontSize: 13, color: 'var(--fg-secondary)', alignItems: 'center' }}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}><Icon.Clock size={13} /> {linkData.duration_minutes} min</span>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}><Icon.Globe size={13} /> {linkData.timezone}</span>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}><Icon.User size={13} /> {linkData.host_email}</span>
          </div>
        </div>

        <div style={{ display: 'grid', gridTemplateColumns: step === 1 ? '1fr 1fr' : '1fr', gap: 20 }}>
          {/* Step 1: Date & Time picker */}
          {step === 1 && (
            <>
              <div className="card-surface" style={{ padding: 24 }}>
                <h3 style={{ fontSize: 14, fontWeight: 600, marginBottom: 16 }}>Select a Date</h3>
                <DatePicker
                  availableDates={availableDates}
                  selected={selectedDate}
                  onSelect={(d) => { setSelectedDate(d); setSelectedSlot(null); }}
                />
                {availableDates.length === 0 && (
                  <p style={{ textAlign: 'center', color: 'var(--fg-secondary)', fontSize: 13, marginTop: 16 }}>
                    No available slots in the upcoming weeks.
                  </p>
                )}
              </div>

              <div className="card-surface" style={{ padding: 24 }}>
                <h3 style={{ fontSize: 14, fontWeight: 600, marginBottom: 16 }}>
                  {selectedDate ? formatDate(selectedDate + 'T12:00:00') : 'Pick a date first'}
                </h3>
                <div style={{ display: 'flex', flexDirection: 'column', gap: 8, maxHeight: 400, overflowY: 'auto' }}>
                  {slotsForDate.map((slot, i) => (
                    <button
                      key={i}
                      onClick={() => setSelectedSlot(slot)}
                      style={{
                        padding: '10px 16px', borderRadius: 8, border: '1.5px solid',
                        borderColor: selectedSlot?.start === slot.start ? 'var(--accent0)' : 'var(--separator)',
                        background: selectedSlot?.start === slot.start ? 'rgba(0,122,255,0.08)' : 'transparent',
                        cursor: 'pointer', fontSize: 14, fontWeight: 500,
                        color: selectedSlot?.start === slot.start ? 'var(--accent0)' : 'var(--fg)',
                        transition: 'all 0.12s ease',
                        textAlign: 'center',
                      }}
                    >
                      {formatTime(slot.start)}
                    </button>
                  ))}
                  {slotsForDate.length === 0 && selectedDate && (
                    <p style={{ color: 'var(--fg-secondary)', fontSize: 13, textAlign: 'center', padding: '20px 0' }}>
                      No available slots on this day.
                    </p>
                  )}
                </div>
                {selectedSlot && (
                  <button
                    className="mac-btn mac-btn-primary"
                    style={{ width: '100%', marginTop: 16, height: 40 }}
                    onClick={() => setStep(2)}
                  >
                    Continue →
                  </button>
                )}
              </div>
            </>
          )}

          {/* Step 2: Invitee details */}
          {step === 2 && (
            <div className="card-surface" style={{ padding: 28, maxWidth: 480, margin: '0 auto', width: '100%' }}>
              <button className="mac-btn" style={{ marginBottom: 16, fontSize: 12 }} onClick={() => setStep(1)}>← Back</button>
              <h3 style={{ fontSize: 15, fontWeight: 600, marginBottom: 4 }}>{linkData.title}</h3>
              <p style={{ fontSize: 13, color: 'var(--fg-secondary)', marginBottom: 20 }}>
                {formatDate(selectedSlot.start)} · {formatTime(selectedSlot.start)} – {formatTime(selectedSlot.end)}
              </p>
              {error && (
                <div style={{ background: 'rgba(255,59,48,0.08)', border: '1px solid rgba(255,59,48,0.2)', borderRadius: 8, padding: '8px 12px', fontSize: 13, color: 'var(--mac-red)', marginBottom: 12 }}>{error}</div>
              )}
              <form onSubmit={handleBook} style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                <div>
                  <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 5, color: 'var(--fg-secondary)' }}>Your Name *</label>
                  <input className="mac-input" required value={form.name} onChange={e => setForm(f => ({ ...f, name: e.target.value }))} placeholder="Jane Smith" />
                </div>
                <div>
                  <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 5, color: 'var(--fg-secondary)' }}>Email Address *</label>
                  <input className="mac-input" type="email" required value={form.email} onChange={e => setForm(f => ({ ...f, email: e.target.value }))} placeholder="jane@example.com" />
                </div>
                <div>
                  <label style={{ display: 'block', fontSize: 12, fontWeight: 500, marginBottom: 5, color: 'var(--fg-secondary)' }}>Notes (optional)</label>
                  <textarea className="mac-input" rows={3} value={form.notes} onChange={e => setForm(f => ({ ...f, notes: e.target.value }))} placeholder="Anything you'd like the host to know…" style={{ resize: 'vertical' }} />
                </div>
                <button type="submit" className="mac-btn mac-btn-primary" style={{ height: 40, fontSize: 14, marginTop: 4 }} disabled={submitting}>
                  {submitting ? 'Booking…' : 'Confirm Booking'}
                </button>
              </form>
              <p style={{ fontSize: 11, color: 'var(--fg-tertiary)', textAlign: 'center', marginTop: 16 }}>
                A calendar invitation will be sent to your email.
              </p>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
