// Centralized provider brand logos — used in ConnectPage, TenantSettings, ProviderConfig
// All logos use transparent backgrounds so they adapt to any container color.

export function GoogleLogo({ size = 24 }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-label="Google">
      <path d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92c-.26 1.37-1.04 2.53-2.21 3.31v2.77h3.57c2.08-1.92 3.28-4.74 3.28-8.09z" fill="#4285F4"/>
      <path d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.57-2.77c-.98.66-2.23 1.06-3.71 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84C3.99 20.53 7.7 23 12 23z" fill="#34A853"/>
      <path d="M5.84 14.09c-.22-.66-.35-1.36-.35-2.09s.13-1.43.35-2.09V7.07H2.18C1.43 8.55 1 10.22 1 12s.43 3.45 1.18 4.93l3.66-2.84z" fill="#FBBC05"/>
      <path d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15C17.45 2.09 14.97 1 12 1 7.7 1 3.99 3.47 2.18 7.07l3.66 2.84c.87-2.6 3.3-4.53 6.16-4.53z" fill="#EA4335"/>
    </svg>
  );
}

export function OutlookLogo({ size = 24 }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-label="Microsoft Outlook">
      <rect width="24" height="24" rx="4" fill="#0078D4"/>
      <rect x="4" y="7" width="9" height="10" rx="2" fill="#28A8E8"/>
      <rect x="4" y="7" width="9" height="10" rx="2" fill="white" fillOpacity="0.15"/>
      <path d="M6.5 10C6.5 8.9 7.4 8 8.5 8C9.6 8 10.5 8.9 10.5 10V14C10.5 15.1 9.6 16 8.5 16C7.4 16 6.5 15.1 6.5 14V10Z" fill="white"/>
      <rect x="11.5" y="9" width="8.5" height="6" rx="1" fill="white" fillOpacity="0.9"/>
      <path d="M11.5 10L15.75 12.5L20 10" stroke="#0078D4" strokeWidth="1" strokeLinecap="round"/>
    </svg>
  );
}

export function CalDAVLogo({ size = 24 }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-label="CalDAV">
      <rect x="3" y="5" width="18" height="16" rx="2.5" fill="#FF6B35" fillOpacity="0.12" stroke="#FF6B35" strokeWidth="1.5"/>
      <line x1="3" y1="10" x2="21" y2="10" stroke="#FF6B35" strokeWidth="1.5"/>
      <circle cx="8" cy="7.5" r="1.5" fill="#FF6B35"/>
      <circle cx="16" cy="7.5" r="1.5" fill="#FF6B35"/>
      <text x="12" y="18.5" textAnchor="middle" fontSize="5.5" fontWeight="800" fill="#FF6B35" fontFamily="system-ui,-apple-system,sans-serif" letterSpacing="0.3">DAV</text>
    </svg>
  );
}

export function ICalLogo({ size = 24 }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-label="iCal">
      <rect x="3" y="5" width="18" height="16" rx="2.5" fill="#34C759" fillOpacity="0.12" stroke="#34C759" strokeWidth="1.5"/>
      <line x1="3" y1="10" x2="21" y2="10" stroke="#34C759" strokeWidth="1.5"/>
      <circle cx="8" cy="7.5" r="1.5" fill="#34C759"/>
      <circle cx="16" cy="7.5" r="1.5" fill="#34C759"/>
      <text x="12" y="18.5" textAnchor="middle" fontSize="5" fontWeight="800" fill="#34C759" fontFamily="system-ui,-apple-system,sans-serif" letterSpacing="0.3">iCAL</text>
    </svg>
  );
}

export function ProviderLogo({ provider, size = 24 }) {
  switch (provider) {
    case 'google':  return <GoogleLogo size={size} />;
    case 'outlook': return <OutlookLogo size={size} />;
    case 'caldav':  return <CalDAVLogo size={size} />;
    case 'ical':    return <ICalLogo size={size} />;
    default:        return null;
  }
}

// Canonical provider metadata — single source of truth for the whole app
export const PROVIDERS = [
  {
    id: 'google',
    name: 'Google Calendar',
    description: 'Sync events via OAuth 2.0. Supports push notifications through Google Pub/Sub for real-time updates.',
    color: '#4285F4',
    colorBg: 'rgba(66,133,244,0.1)',
    authType: 'oauth',
    scopes: 'https://www.googleapis.com/auth/calendar',
    setupSteps: [
      'Go to Google Cloud Console → APIs & Services → Credentials',
      'Create an OAuth 2.0 Client ID (Web application type)',
      'Add the redirect URI below to "Authorized redirect URIs"',
      'Enable the Google Calendar API in your project',
    ],
    docsUrl: 'https://console.cloud.google.com/apis/credentials',
    watchSupport: true,
    watchLabel: 'Google Pub/Sub',
    watchMaxTTL: 7,
    defaultAccountRpm: 600,
    providerQuotas: [
      { label: 'Queries / day', value: '1,000,000', scope: 'Project' },
      { label: 'Req / 100 seconds / user', value: '100', scope: 'Per user' },
      { label: 'Req / 100 seconds', value: '1,000', scope: 'Project' },
    ],
  },
  {
    id: 'outlook',
    name: 'Microsoft Outlook',
    description: 'Sync from Outlook & Office 365 via Microsoft Graph API with delegated OAuth permissions.',
    color: '#0078D4',
    colorBg: 'rgba(0,120,212,0.1)',
    authType: 'oauth',
    scopes: 'Calendars.ReadWrite offline_access',
    setupSteps: [
      'Go to Azure Portal → App registrations → New registration',
      'Set the redirect URI (Web platform) to the URI below',
      'Under "Certificates & secrets" create a new client secret',
      'Copy the Application (client) ID and the secret value here',
    ],
    docsUrl: 'https://portal.azure.com/#blade/Microsoft_AAD_RegisteredApps/ApplicationsListBlade',
    watchSupport: true,
    watchLabel: 'Microsoft Graph Subscriptions',
    watchMaxTTL: 3,
    defaultAccountRpm: 240,
    providerQuotas: [
      { label: 'Req / 10 minutes', value: '10,000', scope: 'Tenant' },
      { label: 'Concurrent connections / mailbox', value: '4', scope: 'Per user' },
      { label: 'Subscription lifetime (max)', value: '3 days', scope: 'Webhook' },
    ],
  },
  {
    id: 'caldav',
    name: 'CalDAV',
    description: 'Connect any CalDAV server — iCloud, Fastmail, Nextcloud, and more — using server URL and app passwords.',
    color: '#FF6B35',
    colorBg: 'rgba(255,107,53,0.1)',
    authType: 'credentials',
    scopes: null,
    setupSteps: null,
    docsUrl: null,
    watchSupport: false,
    watchLabel: null,
    watchMaxTTL: null,
    providerQuotas: [],
  },
  {
    id: 'ical',
    name: 'iCal Feed',
    description: 'Subscribe to any public iCal (.ics) feed URL. Events are imported on a configurable polling schedule.',
    color: '#34C759',
    colorBg: 'rgba(52,199,89,0.1)',
    authType: 'url',
    scopes: null,
    setupSteps: null,
    docsUrl: null,
    watchSupport: false,
    watchLabel: null,
    watchMaxTTL: null,
    providerQuotas: [],
  },
];
