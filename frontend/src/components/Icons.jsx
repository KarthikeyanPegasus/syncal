// Cupertino / SF-Symbols-inspired 15×15 stroke icon set.
// All icons are purely SVG — no emojis, no image assets.
// Usage: <Icon.Copy size={14} color="currentColor" />

const I = ({ size = 15, color = 'currentColor', strokeWidth = 1.3, viewBox = '0 0 15 15', children, style, className }) => (
  <svg
    width={size} height={size}
    viewBox={viewBox}
    fill="none"
    aria-hidden="true"
    style={style}
    className={className}
  >
    {children(color, strokeWidth)}
  </svg>
);

const s = { linecap: 'round', linejoin: 'round' };

export const Icon = {
  Copy: (props) => (
    <I {...props}>
      {(c, w) => <>
        <rect x="4" y="1" width="9" height="11" rx="1.5" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <path d="M2 4H1.5A1.5 1.5 0 0 0 0 5.5v8A1.5 1.5 0 0 0 1.5 15h7A1.5 1.5 0 0 0 10 13.5V13" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
      </>}
    </I>
  ),

  Check: (props) => (
    <I {...props}>
      {(c, w) => <path d="M2 7.5l3.5 3.5L13 3" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />}
    </I>
  ),

  CheckCircle: (props) => (
    <I {...props}>
      {(c, w) => <>
        <circle cx="7.5" cy="7.5" r="6.5" stroke={c} strokeWidth={w} />
        <path d="M4.5 7.5l2 2 4-4" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  X: (props) => (
    <I {...props}>
      {(c, w) => <path d="M2 2l11 11M13 2L2 13" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />}
    </I>
  ),

  Eye: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M1 7.5C1 7.5 3.5 2.5 7.5 2.5S14 7.5 14 7.5S11.5 12.5 7.5 12.5S1 7.5 1 7.5Z" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <circle cx="7.5" cy="7.5" r="2" stroke={c} strokeWidth={w} />
      </>}
    </I>
  ),

  EyeOff: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M1 1l13 13M6.5 3A6.8 6.8 0 0 1 7.5 2.5C11.5 2.5 14 7.5 14 7.5a13 13 0 0 1-1.8 2.7M3.6 5.1A12.8 12.8 0 0 0 1 7.5S3.5 12.5 7.5 12.5a6.7 6.7 0 0 0 3.4-.9" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <path d="M5.7 5.8a2 2 0 0 0 3.5 3.4" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
      </>}
    </I>
  ),

  Warning: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M7.5 1.5L13.5 12.5H1.5L7.5 1.5Z" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <line x1="7.5" y1="6" x2="7.5" y2="9" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
        <circle cx="7.5" cy="10.5" r="0.6" fill={c} />
      </>}
    </I>
  ),

  ExternalLink: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M9 1h5v5M14 1L7 8M6 3H2.5A1.5 1.5 0 0 0 1 4.5v8A1.5 1.5 0 0 0 2.5 14h8A1.5 1.5 0 0 0 12 12.5V9" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  Refresh: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M13.5 2.5A6.5 6.5 0 1 1 8.5 1.1" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
        <path d="M13.5 1v3h-3" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  Trash: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M1.5 4h12M5 4V2.5A1.5 1.5 0 0 1 6.5 1h2A1.5 1.5 0 0 1 10 2.5V4M3 4v8.5A1.5 1.5 0 0 0 4.5 14h6a1.5 1.5 0 0 0 1.5-1.5V4" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  Calendar: (props) => (
    <I {...props}>
      {(c, w) => <>
        <rect x="1" y="2.5" width="13" height="11" rx="1.5" stroke={c} strokeWidth={w} />
        <line x1="1" y1="6" x2="14" y2="6" stroke={c} strokeWidth={w} />
        <line x1="4.5" y1="1" x2="4.5" y2="4" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
        <line x1="10.5" y1="1" x2="10.5" y2="4" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
      </>}
    </I>
  ),

  Clock: (props) => (
    <I {...props}>
      {(c, w) => <>
        <circle cx="7.5" cy="7.5" r="6.5" stroke={c} strokeWidth={w} />
        <path d="M7.5 4.5v3l2.5 1.5" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  Globe: (props) => (
    <I {...props}>
      {(c, w) => <>
        <circle cx="7.5" cy="7.5" r="6.5" stroke={c} strokeWidth={w} />
        <path d="M7.5 1C7.5 1 5 4 5 7.5S7.5 14 7.5 14S10 11 10 7.5S7.5 1 7.5 1Z" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <line x1="1" y1="7.5" x2="14" y2="7.5" stroke={c} strokeWidth={w} />
      </>}
    </I>
  ),

  User: (props) => (
    <I {...props}>
      {(c, w) => <>
        <circle cx="7.5" cy="4.5" r="3" stroke={c} strokeWidth={w} />
        <path d="M1.5 14A6 6 0 0 1 13.5 14" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
      </>}
    </I>
  ),

  Link: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M5.5 7.5a4 4 0 0 0 6 0l2-2a4 4 0 0 0-5.6-5.6L6.5 1.5" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <path d="M9.5 7.5a4 4 0 0 0-6 0l-2 2a4 4 0 0 0 5.6 5.6l1.4-1.4" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  Server: (props) => (
    <I {...props}>
      {(c, w) => <>
        <rect x="1" y="1" width="13" height="5" rx="1.5" stroke={c} strokeWidth={w} />
        <rect x="1" y="9" width="13" height="5" rx="1.5" stroke={c} strokeWidth={w} />
        <circle cx="11.5" cy="3.5" r="0.8" fill={c} />
        <circle cx="11.5" cy="11.5" r="0.8" fill={c} />
      </>}
    </I>
  ),

  Webhook: (props) => (
    <I {...props}>
      {(c, w) => <>
        <circle cx="3.5" cy="11.5" r="2" stroke={c} strokeWidth={w} />
        <circle cx="11.5" cy="11.5" r="2" stroke={c} strokeWidth={w} />
        <circle cx="7.5" cy="3.5" r="2" stroke={c} strokeWidth={w} />
        <path d="M5 10.5l2.5-5M10 10.5l-2.5-5" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
        <path d="M3.5 9.5l4-4 4 4" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  Key: (props) => (
    <I {...props}>
      {(c, w) => <>
        <circle cx="5" cy="5" r="3.5" stroke={c} strokeWidth={w} />
        <path d="M7.5 7.5L14 14M11 11l-1.5 1.5M13 12l-1.5 1.5" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
      </>}
    </I>
  ),

  ChevronRight: (props) => (
    <I {...props}>
      {(c, w) => <path d="M5 2l5 5.5L5 13" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />}
    </I>
  ),

  ChevronDown: (props) => (
    <I {...props}>
      {(c, w) => <path d="M2 5l5.5 5L13 5" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />}
    </I>
  ),

  Plus: (props) => (
    <I {...props}>
      {(c, w) => <path d="M7.5 1v13M1 7.5h13" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />}
    </I>
  ),

  Shield: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M7.5 1L2 3.5V8c0 3 2.5 5.5 5.5 6 3-0.5 5.5-3 5.5-6V3.5L7.5 1Z" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <path d="M5 7.5l1.5 1.5 3-3" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  Layers: (props) => (
    <I {...props}>
      {(c, w) => <>
        <path d="M1 5l6.5-3.5L14 5l-6.5 3.5L1 5Z" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <path d="M1 9l6.5 3.5L14 9" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
        <path d="M1 12l6.5 3.5L14 12" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} strokeLinejoin={s.linejoin} />
      </>}
    </I>
  ),

  Info: (props) => (
    <I {...props}>
      {(c, w) => <>
        <circle cx="7.5" cy="7.5" r="6.5" stroke={c} strokeWidth={w} />
        <line x1="7.5" y1="6.5" x2="7.5" y2="10.5" stroke={c} strokeWidth={w} strokeLinecap={s.linecap} />
        <circle cx="7.5" cy="4.5" r="0.6" fill={c} />
      </>}
    </I>
  ),
};

export default Icon;
