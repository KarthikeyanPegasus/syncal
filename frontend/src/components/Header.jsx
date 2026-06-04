import React from 'react';

export default function Header({ title }) {
  return (
    <div className="title-bar">
      <div className="title-bar-dots">
        <div className="title-bar-dot close" />
        <div className="title-bar-dot minimize" />
        <div className="title-bar-dot maximize" />
      </div>
      <div className="title-bar-text">{title}</div>
      <div style={{ width: 52 }} />
    </div>
  );
}
