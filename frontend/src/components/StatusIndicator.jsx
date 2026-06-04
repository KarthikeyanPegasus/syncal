import React from 'react';

export default function StatusIndicator({ status, label }) {
  const statusClass = {
    active: 'active',
    healthy: 'active',
    success: 'active',
    synced: 'active',
    warning: 'warning',
    degraded: 'warning',
    error: 'error',
    inactive: 'inactive',
    pending: 'inactive',
    suspended: 'inactive',
  }[status] || 'inactive';

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
      <span className={`status-dot ${statusClass}`} />
      {label && <span style={{ fontSize: 12, color: 'var(--mac-text-secondary)' }}>{label}</span>}
    </div>
  );
}
