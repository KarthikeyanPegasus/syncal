import { useState, useEffect, useCallback } from "react";
import { useAuth } from "../auth/AuthContext";

function WelcomePage({ onAccessGranted }) {
  const { user, authFetch } = useAuth();
  const [admins, setAdmins] = useState([]);
  const [checking, setChecking] = useState(true);

  const checkAccess = useCallback(async () => {
    try {
      setChecking(true);
      const res = await authFetch("/api/rbac/my-access");
      if (res.ok) {
        const json = await res.json();
        setAdmins(json.admins || []);
        if (json.has_access) {
          onAccessGranted?.();
          return;
        }
      }
    } catch {
      // ignore network errors
    } finally {
      setChecking(false);
    }
  }, [authFetch, onAccessGranted]);

  useEffect(() => { checkAccess(); }, [checkAccess]);

  return (
    <div style={{
      display: "flex",
      alignItems: "center",
      justifyContent: "center",
      minHeight: "100vh",
      padding: 40,
      background: "var(--bg)",
    }}>
      <div style={{ maxWidth: 460, width: "100%", textAlign: "center" }}>

        {/* User initial avatar */}
        <div style={{
          width: 72,
          height: 72,
          borderRadius: "50%",
          background: "var(--accent-bg)",
          display: "flex",
          alignItems: "center",
          justifyContent: "center",
          margin: "0 auto 24px",
          fontSize: 28,
          fontWeight: 700,
          color: "var(--accent)",
        }}>
          {(user?.name || user?.email || "?")[0].toUpperCase()}
        </div>

        <h1 style={{
          fontSize: 22,
          fontWeight: 700,
          color: "var(--fg)",
          margin: "0 0 8px",
          letterSpacing: "-0.02em",
        }}>
          Welcome to SynCal
        </h1>

        <p style={{
          fontSize: 14,
          color: "var(--fg-secondary)",
          margin: "0 0 8px",
          lineHeight: 1.5,
        }}>
          Signed in as <strong style={{ color: "var(--fg)" }}>{user?.email}</strong>
        </p>

        <p style={{
          fontSize: 14,
          color: "var(--fg-secondary)",
          margin: "0 0 32px",
          lineHeight: 1.6,
        }}>
          Your account doesn&apos;t have access yet. Contact one of the administrators
          below to get access assigned.
        </p>

        {checking && (
          <div style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "center",
            gap: 8,
            color: "var(--fg-tertiary)",
            fontSize: 13,
            marginBottom: 24,
          }}>
            <div className="spinner" style={{ width: 14, height: 14, borderWidth: 1.5 }} />
            Checking access…
          </div>
        )}

        {!checking && admins.length > 0 && (
          <div style={{ display: "flex", flexDirection: "column", gap: 8, marginBottom: 32 }}>
            <div style={{
              fontSize: 11,
              fontWeight: 700,
              textTransform: "uppercase",
              letterSpacing: "0.06em",
              color: "var(--fg-tertiary)",
              marginBottom: 4,
            }}>
              Administrators
            </div>
            {admins.map((admin) => (
              <div key={admin.email} style={{
                display: "flex",
                alignItems: "center",
                gap: 12,
                padding: "12px 16px",
                borderRadius: 10,
                border: "1px solid var(--separator)",
                background: "var(--surface)",
                textAlign: "left",
              }}>
                {admin.picture ? (
                  <img
                    src={admin.picture}
                    alt={admin.name || admin.email}
                    referrerPolicy="no-referrer"
                    style={{ width: 36, height: 36, borderRadius: "50%", objectFit: "cover", flexShrink: 0 }}
                  />
                ) : (
                  <div style={{
                    width: 36,
                    height: 36,
                    borderRadius: "50%",
                    background: "var(--accent-bg)",
                    display: "flex",
                    alignItems: "center",
                    justifyContent: "center",
                    fontSize: 14,
                    fontWeight: 600,
                    color: "var(--accent)",
                    flexShrink: 0,
                  }}>
                    {(admin.name || admin.email || "?")[0].toUpperCase()}
                  </div>
                )}
                <div style={{ minWidth: 0 }}>
                  <div style={{ fontSize: 13, fontWeight: 600, color: "var(--fg)" }}>
                    {admin.name !== admin.email ? admin.name : "Admin"}
                  </div>
                  <div style={{
                    fontSize: 12,
                    color: "var(--fg-secondary)",
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}>
                    {admin.email}
                  </div>
                </div>
                <a
                  href={`mailto:${admin.email}`}
                  style={{
                    marginLeft: "auto",
                    display: "inline-flex",
                    alignItems: "center",
                    height: 26,
                    padding: "0 10px",
                    borderRadius: 6,
                    border: "1px solid var(--border)",
                    background: "var(--surface-secondary)",
                    color: "var(--fg-secondary)",
                    fontSize: 12,
                    fontWeight: 500,
                    textDecoration: "none",
                    flexShrink: 0,
                    transition: "background 0.12s ease",
                  }}
                >
                  Email
                </a>
              </div>
            ))}
          </div>
        )}

        {!checking && admins.length === 0 && (
          <p style={{ fontSize: 13, color: "var(--fg-tertiary)", marginBottom: 28 }}>
            No administrators found. Ask your team to set up access via the
            setup-admin endpoint.
          </p>
        )}

        <button
          onClick={checkAccess}
          disabled={checking}
          style={{
            height: 34,
            padding: "0 20px",
            borderRadius: 8,
            border: "1px solid var(--border)",
            background: "var(--surface)",
            color: "var(--fg)",
            fontSize: 13,
            fontWeight: 500,
            cursor: checking ? "not-allowed" : "pointer",
            fontFamily: "inherit",
            opacity: checking ? 0.5 : 1,
            transition: "opacity 0.12s ease",
          }}
        >
          {checking ? "Checking…" : "Check Again"}
        </button>
      </div>
    </div>
  );
}

export default WelcomePage;
