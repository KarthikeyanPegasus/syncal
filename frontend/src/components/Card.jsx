import React from 'react';

export default function Card({ title, subtitle, children, className = '', style = {}, action }) {
  return (
    <div className={`card-surface ${className}`} style={style}>
      {title && (
        <div className="card-header">
          <div>
            <div className="card-title">{title}</div>
            {subtitle && <div className="card-subtitle">{subtitle}</div>}
          </div>
          {action && <div className="card-header-action">{action}</div>}
        </div>
      )}
      <div className="card-body">
        {children}
      </div>
    </div>
  );
}
