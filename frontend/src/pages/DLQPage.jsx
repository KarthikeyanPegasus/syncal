import { useAuth } from '../auth/AuthContext';
import React, { useState, useEffect, useCallback } from 'react';
import Card from '../components/Card';
import { Icon } from '../components/Icons';

const API_BASE = import.meta.env.VITE_API_BASE || '';

const PAGE_SIZE = 50;

export default function DLQPage({ tenantId }) {
  const { authFetch } = useAuth();
  const [messages, setMessages] = useState([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(true);
  const [selected, setSelected] = useState(new Set());

  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  const load = useCallback((p = 1) => {
    setLoading(true);
    const params = new URLSearchParams({ page: p, limit: PAGE_SIZE });
    if (tenantId) params.set('tenant_id', tenantId);
    authFetch(`${API_BASE}/v1/system/dlq?${params}`)
      .then(r => r.json())
      .then(data => {
        setMessages(Array.isArray(data.items) ? data.items : []);
        setTotal(data.total ?? 0);
        setLoading(false);
      })
      .catch(() => setLoading(false));
  }, [tenantId]);

  // Clear stale data when tenant changes.
  useEffect(() => { setMessages([]); setSelected(new Set()); setPage(1); }, [tenantId]);

  useEffect(() => { load(page); }, [load, page]);

  const retry = async (id) => {
    await authFetch(`${API_BASE}/v1/system/dlq/${id}/retry`, { method: 'POST' });
    load(page);
  };

  const discard = async (id) => {
    await authFetch(`${API_BASE}/v1/system/dlq/${id}`, { method: 'DELETE' });
    setMessages(m => m.filter(x => x.id !== id));
    setSelected(s => { const n = new Set(s); n.delete(id); return n; });
  };

  const retrySelected = async () => {
    await Promise.all([...selected].map(id =>
      authFetch(`${API_BASE}/v1/system/dlq/${id}/retry`, { method: 'POST' })
    ));
    load(page); setSelected(new Set());
  };

  const discardSelected = async () => {
    await Promise.all([...selected].map(id =>
      authFetch(`${API_BASE}/v1/system/dlq/${id}`, { method: 'DELETE' })
    ));
    // If we emptied the page, step back
    const remaining = messages.length - selected.size;
    const nextPage = remaining === 0 && page > 1 ? page - 1 : page;
    setSelected(new Set());
    setPage(nextPage);
    load(nextPage);
  };

  const toggleSelect = (id) => setSelected(s => {
    const n = new Set(s); n.has(id) ? n.delete(id) : n.add(id); return n;
  });

  const toggleAll = () => {
    if (selected.size === messages.length) {
      setSelected(new Set());
    } else {
      setSelected(new Set(messages.map(m => m.id)));
    }
  };

  if (loading) return <div className="initial-loading"><div className="spinner" />Loading Dead Letter Queue…</div>;

  return (
    <div>
      <div className="section-title">Dead Letter Queue</div>
      <div className="section-subtitle">Failed messages that could not be processed after maximum retries</div>

      <div style={{ display: 'flex', gap: 8, marginBottom: 16, alignItems: 'center', flexWrap: 'wrap' }}>
        <button
          className="mac-btn"
          disabled={selected.size === 0}
          onClick={retrySelected}
          style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}
        >
          <Icon.Refresh size={13} /> Retry Selected ({selected.size})
        </button>
        <button
          className="mac-btn mac-btn-danger"
          disabled={selected.size === 0}
          onClick={discardSelected}
          style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}
        >
          <Icon.Trash size={13} /> Discard Selected ({selected.size})
        </button>
        <span style={{ marginLeft: 'auto', fontSize: 12, color: 'var(--fg-secondary)' }}>
          {total} message{total !== 1 ? 's' : ''} in queue
        </span>
        {totalPages > 1 && (
          <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
            <button
              className="mac-btn"
              disabled={page <= 1}
              onClick={() => setPage(p => p - 1)}
              style={{ padding: '2px 8px', fontSize: 12 }}
            >‹ Prev</button>
            <span style={{ fontSize: 12, color: 'var(--fg-secondary)' }}>
              Page {page} of {totalPages}
            </span>
            <button
              className="mac-btn"
              disabled={page >= totalPages}
              onClick={() => setPage(p => p + 1)}
              style={{ padding: '2px 8px', fontSize: 12 }}
            >Next ›</button>
          </div>
        )}
      </div>

      <Card>
        <div className="table-container">
          <table className="data-table">
            <thead>
              <tr>
                <th style={{ width: 36 }}>
                  {messages.length > 0 && (
                    <input
                      type="checkbox"
                      checked={selected.size === messages.length && messages.length > 0}
                      onChange={toggleAll}
                    />
                  )}
                </th>
                <th>Provider</th>
                <th>Tenant</th>
                <th>Error</th>
                <th style={{ textAlign: 'center' }}>Retries</th>
                <th>Timestamp</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {messages.map(msg => (
                <tr key={msg.id}>
                  <td>
                    <input
                      type="checkbox"
                      checked={selected.has(msg.id)}
                      onChange={() => toggleSelect(msg.id)}
                    />
                  </td>
                  <td><span className="badge badge-danger">{msg.source}</span></td>
                  <td style={{ fontSize: 12, color: 'var(--fg-secondary)' }}>{msg.tenant || '—'}</td>
                  <td style={{
                    fontFamily: 'var(--font-mono)', fontSize: 11, color: '#ff3b30',
                    maxWidth: 340, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                  }}>
                    {msg.error}
                  </td>
                  <td style={{ textAlign: 'center', fontSize: 12 }}>{msg.retries}</td>
                  <td style={{ color: 'var(--fg-secondary)', fontSize: 12 }}>
                    {new Date(msg.timestamp).toLocaleString()}
                  </td>
                  <td>
                    <div style={{ display: 'flex', gap: 4 }}>
                      <button
                        className="mac-btn"
                        style={{ fontSize: 11, padding: '2px 8px', height: 22, display: 'inline-flex', alignItems: 'center', gap: 4 }}
                        onClick={() => retry(msg.id)}
                      >
                        <Icon.Refresh size={11} /> Retry
                      </button>
                      <button
                        className="mac-btn mac-btn-danger"
                        style={{ fontSize: 11, padding: '2px 8px', height: 22, display: 'inline-flex', alignItems: 'center', gap: 4 }}
                        onClick={() => discard(msg.id)}
                      >
                        <Icon.X size={11} /> Discard
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
              {messages.length === 0 && (
                <tr>
                  <td colSpan="7" style={{ textAlign: 'center', padding: '40px 24px' }}>
                    <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 8 }}>
                      <svg width="32" height="32" viewBox="0 0 32 32" fill="none" style={{ color: 'var(--fg-tertiary)' }}>
                        <circle cx="16" cy="16" r="13" stroke="currentColor" strokeWidth="1.5"/>
                        <path d="M11 16l3 3 7-7" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round"/>
                      </svg>
                      <span style={{ fontSize: 13, color: 'var(--fg-secondary)', fontWeight: 500 }}>Queue is empty</span>
                      <span style={{ fontSize: 12, color: 'var(--fg-tertiary)' }}>All messages have been processed successfully.</span>
                    </div>
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}
