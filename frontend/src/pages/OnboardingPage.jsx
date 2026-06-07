import React, { useState } from 'react';
import { useAuth } from '../auth/AuthContext';

export default function OnboardingPage({ onAccessGranted }) {
  const { authFetch, user } = useAuth();
  const [name, setName] = useState('');
  const [companyUrl, setCompanyUrl] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState(null);

  const handleSubmit = async (e) => {
    e.preventDefault();
    setLoading(true);
    setError(null);

    try {
      const res = await authFetch('/api/tenants/onboard', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, company_url: companyUrl })
      });
      if (!res.ok) {
        const data = await res.json();
        throw new Error(data.error || 'Failed to onboard');
      }
      onAccessGranted();
    } catch (err) {
      setError(err.message);
      setLoading(false);
    }
  };

  return (
    <div style={{
      display: "flex",
      alignItems: "center",
      justifyContent: "center",
      minHeight: "100vh",
      background: "#f5f5f7",
      fontFamily: "-apple-system, BlinkMacSystemFont, 'SF Pro Text', 'Segoe UI', Roboto, sans-serif"
    }}>
      <div style={{
        background: "#ffffff",
        borderRadius: 16,
        boxShadow: "0 4px 24px rgba(0,0,0,0.06), 0 1px 4px rgba(0,0,0,0.04)",
        width: 420,
        padding: 40,
        boxSizing: "border-box"
      }}>
        <div style={{ textAlign: "center", marginBottom: 32 }}>
          {user?.picture ? (
            <img 
              src={user.picture} 
              alt="Avatar" 
              style={{ width: 64, height: 64, borderRadius: "50%", marginBottom: 16 }} 
            />
          ) : (
            <div style={{
              width: 64, height: 64, borderRadius: "50%", background: "#007aff",
              color: "#fff", display: "flex", alignItems: "center", justifyContent: "center",
              fontSize: 24, fontWeight: 600, margin: "0 auto 16px"
            }}>
              {user?.name?.[0] || user?.email?.[0]?.toUpperCase() || "?"}
            </div>
          )}
          <h1 style={{ margin: 0, fontSize: 24, fontWeight: 600, color: "#1d1d1f", letterSpacing: "-0.01em" }}>
            Welcome to SynCal
          </h1>
          <p style={{ margin: "8px 0 0", fontSize: 15, color: "#86868b" }}>
            Let's get your organization set up.
          </p>
        </div>

        <form onSubmit={handleSubmit} style={{ display: "flex", flexDirection: "column", gap: 20 }}>
          {error && (
            <div style={{ padding: 12, borderRadius: 8, background: "#fff2f2", color: "#d93025", fontSize: 13, border: "1px solid #ffcccc" }}>
              {error}
            </div>
          )}
          
          <div>
            <label style={{ display: "block", fontSize: 13, fontWeight: 500, color: "#1d1d1f", marginBottom: 6 }}>
              Business Name
            </label>
            <input
              type="text"
              required
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Acme Corp"
              style={{
                width: "100%", padding: "10px 14px", borderRadius: 8,
                border: "1px solid #d2d2d7", fontSize: 15, outline: "none", boxSizing: "border-box",
                fontFamily: "inherit"
              }}
              onFocus={(e) => e.target.style.borderColor = "#007aff"}
              onBlur={(e) => e.target.style.borderColor = "#d2d2d7"}
            />
          </div>

          <div>
            <label style={{ display: "block", fontSize: 13, fontWeight: 500, color: "#1d1d1f", marginBottom: 6 }}>
              Company URL (optional)
            </label>
            <input
              type="url"
              value={companyUrl}
              onChange={(e) => setCompanyUrl(e.target.value)}
              placeholder="https://acme.com"
              style={{
                width: "100%", padding: "10px 14px", borderRadius: 8,
                border: "1px solid #d2d2d7", fontSize: 15, outline: "none", boxSizing: "border-box",
                fontFamily: "inherit"
              }}
              onFocus={(e) => e.target.style.borderColor = "#007aff"}
              onBlur={(e) => e.target.style.borderColor = "#d2d2d7"}
            />
          </div>

          <button
            type="submit"
            disabled={loading}
            style={{
              marginTop: 12,
              background: "#007aff",
              color: "#fff",
              border: "none",
              padding: "12px 16px",
              borderRadius: 8,
              fontSize: 15,
              fontWeight: 500,
              cursor: loading ? "default" : "pointer",
              opacity: loading ? 0.7 : 1,
              fontFamily: "inherit",
              transition: "opacity 0.2s"
            }}
          >
            {loading ? "Setting up..." : "Continue"}
          </button>
        </form>
      </div>
    </div>
  );
}
