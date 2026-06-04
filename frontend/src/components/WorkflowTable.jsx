import React from "react";
import "./WorkflowTable.css";

function getStatusBadge(status) {
  if (status === "started") return "badge-info";
  if (status === "completed") return "badge-success";
  if (status === "failed") return "badge-danger";
  if (status === "timed_out") return "badge-warning";
  if (status === "cancelled") return "badge-secondary";
  if (status === "open") return "badge-primary";
  return "badge-default";
}

function WorkflowTable({ windows }) {
  if (!windows || windows.length === 0) return null;

  const columns = [
    { key: "started", label: "Webhooks Rcvd", badge: "started" },
    { key: "completed", label: "Successfully Synced", badge: "completed" },
    { key: "failed", label: "Auth Errors", badge: "failed" },
    { key: "timed_out", label: "Throttled (429)", badge: "timed_out" },
    { key: "cancelled", label: "Discarded", badge: "cancelled" },
    { key: "open", label: "In Queue", badge: "open" },
  ];

  const bestWindow = [...windows].sort(
    (left, right) => parseFloat(right.completed_rate) - parseFloat(left.completed_rate),
  )[0];

  return (
    <section className="card-surface">
      <div className="section-header">
        <div>
          <p className="section-title">Aggregate Sync Rate by Window</p>
          <p className="section-subtitle">
            Total counts across all providers per rolling window. Rates are per-second.
          </p>
        </div>
        {bestWindow && (
          <div className="workflow-highlight-pill">
            Strongest: {bestWindow.label} ({bestWindow.completed_rate})
          </div>
        )}
      </div>

      <div className="table-container">
        <table className="data-table">
          <thead>
            <tr>
              <th>Window</th>
              <th>Webhooks Rcvd</th>
              <th>Successfully Synced</th>
              <th>Auth Errors</th>
              <th>Throttled (429)</th>
              <th>Discarded</th>
              <th>In Queue</th>
              <th>P99</th>
            </tr>
          </thead>
          <tbody>
            {windows.map((window) => (
              <tr key={window.label}>
                <td>
                  <strong style={{ display: 'block' }}>{window.label}</strong>
                  <span style={{ fontSize: 11, color: 'var(--fg-tertiary)' }}>{window.seconds.toLocaleString()}s</span>
                </td>
                {columns.map((column) => (
                  <td key={column.key}>
                    <div className="workflow-cell-stack">
                      <span className={`badge ${getStatusBadge(column.badge)}`} style={{ minWidth: 24, textAlign: 'center' }}>
                        {(window[column.key] ?? 0).toLocaleString()}
                      </span>
                      <span className="workflow-rate-value">
                        {window[`${column.key}_rate`] ?? '—'}
                      </span>
                    </div>
                  </td>
                ))}
                <td style={{ color: 'var(--fg-secondary)', fontSize: 13 }}>
                  {window.p100_latency_ms
                    ? `${(window.p100_latency_ms / 1000).toFixed(1)}s`
                    : '—'}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

export default WorkflowTable;
