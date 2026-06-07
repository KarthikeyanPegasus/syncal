import { useState, useEffect, useCallback } from "react";
import { useAuth } from "../auth/AuthContext";
import "./PeoplesPage.css";

function formatLastActive(dateStr) {
  if (!dateStr) return null;
  const date = new Date(dateStr);
  const now = new Date();
  const diffMs = now - date;
  const diffMins = Math.floor(diffMs / 60000);
  const diffHours = Math.floor(diffMs / 3600000);
  const diffDays = Math.floor(diffMs / 86400000);
  if (diffMins < 1) return "just now";
  if (diffMins < 60) return `${diffMins}m ago`;
  if (diffHours < 24) return `${diffHours}h ago`;
  if (diffDays < 7) return `${diffDays}d ago`;
  return date.toLocaleDateString();
}

const SIDEBAR_SECTIONS = [
  { key: "sla",      label: "SLA Dashboard" },
  { key: "slo",      label: "Platform Health" },
  { key: "activity", label: "Sync Activity" },
  { key: "accounts", label: "Sync Accounts" },
  { key: "providers",label: "Provider Config" },
  { key: "console",  label: "Tenants" },
  { key: "webhooks", label: "Outbound Webhooks" },
  { key: "dlq",      label: "Dead Letter Queue" },
  { key: "people",   label: "People" },
  { key: "admin",    label: "Full Admin" },
];

function Avatar({ user, size = 32 }) {
  return user.picture ? (
    <img
      src={user.picture}
      alt={user.name || user.user_email}
      className="pp-avatar"
      style={{ width: size, height: size }}
      referrerPolicy="no-referrer"
    />
  ) : (
    <div
      className="pp-avatar pp-avatar-initials"
      style={{ width: size, height: size, fontSize: size * 0.38 }}
    >
      {(user.name || user.user_email || "?")[0].toUpperCase()}
    </div>
  );
}

function DetailPanel({
  user, isCurrentUser, isAdmin, userTenants, allTenants, adminTenants,
  saving, assigning, onRoleChange, onAssign, onRemoveTenant,
}) {
  const [showAssign, setShowAssign] = useState(false);
  const [assignTenantId, setAssignTenantId] = useState("");
  const [assignRole, setAssignRole] = useState("user");
  const [permissions, setPermissions] = useState([]);

  useEffect(() => {
    setShowAssign(false);
    setAssignTenantId("");
    setAssignRole("user");
    setPermissions([]);
  }, [user.user_email]);

  const togglePerm = (key) =>
    setPermissions((p) => p.includes(key) ? p.filter((x) => x !== key) : [...p, key]);

  const resetAssignForm = () => {
    setShowAssign(false);
    setAssignTenantId("");
    setAssignRole("user");
    setPermissions([]);
  };

  const handleAssignSubmit = async () => {
    if (!assignTenantId) return;
    await onAssign(user.user_email, assignTenantId, assignRole, permissions);
    resetAssignForm();
  };

  const isPending = user.role === "pending";

  const assignableTenants = allTenants.filter(
    (t) =>
      !(userTenants || []).some((ut) => ut.tenant_id === t.id) &&
      adminTenants.some((at) => at.tenant_id === t.id),
  );

  const lastActive = formatLastActive(user.last_activity);

  return (
    <div className="pp-detail">
      {/* ── hero ─────────────────────────────────────────────── */}
      <div className="pp-detail-hero">
        <div className="pp-detail-avatar-wrap">
          <Avatar user={user} size={56} />
          <span className={`pp-status-dot${user.signed_in ? " online" : ""}`} />
        </div>
        <div className="pp-detail-hero-info">
          <div className="pp-detail-name-row">
            <h2 className="pp-detail-name">{user.name || "Unknown"}</h2>
            {isCurrentUser && <span className="pp-you-badge">You</span>}
          </div>
          <p className="pp-detail-email">{user.user_email}</p>
          <p className="pp-detail-activity">
            {user.signed_in ? (
              <><span className="pp-dot-online" />Active now {lastActive ? `· ${lastActive}` : ""}</>
            ) : lastActive ? `Last active ${lastActive}` : "Never active"}
          </p>
        </div>
      </div>

      {/* ── role for current tenant ──────────────────────────── */}
      {!isPending && (
        <div className="pp-detail-section">
          <span className="pp-detail-section-label">Role on this tenant</span>
          {isAdmin && !isCurrentUser ? (
            <div className="pp-role-toggle">
              {["user", "admin"].map((r) => (
                <button
                  key={r}
                  className={`pp-role-btn${user.role === r ? " active" : ""}`}
                  onClick={() => user.role !== r && onRoleChange(user.user_email, r)}
                  disabled={saving}
                >
                  {r === "user" ? "User" : "Admin"}
                </button>
              ))}
            </div>
          ) : (
            <span className={`pp-role-badge${user.role === "admin" ? " is-admin" : ""}`}>
              {user.role === "admin" ? "Admin" : "User"}
            </span>
          )}
        </div>
      )}

      {/* ── tenant access ────────────────────────────────────── */}
      {isAdmin && (
        <div className="pp-detail-section pp-detail-section-access">
          <div className="pp-detail-section-header">
            <span className="pp-detail-section-label">
              {isPending ? "Grant access" : "Tenant access"}
            </span>
            {!isCurrentUser && assignableTenants.length > 0 && !showAssign && (
              <button className="pp-add-btn" onClick={() => setShowAssign(true)}>
                <svg width="10" height="10" viewBox="0 0 10 10" fill="none">
                  <line x1="5" y1="1" x2="5" y2="9" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
                  <line x1="1" y1="5" x2="9" y2="5" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
                </svg>
                {isPending ? "Assign" : "Add"}
              </button>
            )}
          </div>

          {/* pending hint */}
          {isPending && !showAssign && (
            <p className="pp-no-access">
              This user has signed in but has no access yet.
              {assignableTenants.length > 0
                ? " Use Assign above to grant them access."
                : " No tenants available to assign."}
            </p>
          )}

          {/* existing tenant chips */}
          {(userTenants || []).length === 0 && !showAssign && !isPending && (
            <p className="pp-no-access">No tenants assigned yet.</p>
          )}
          {(userTenants || []).length > 0 && (
            <div className="pp-tenant-chips">
              {(userTenants || []).map((ut) => (
                <span key={ut.tenant_id} className="pp-tenant-chip">
                  <span className="pp-tenant-chip-name">{ut.tenant_name}</span>
                  <span className={`pp-tenant-chip-role${ut.role === "admin" ? " is-admin" : ""}`}>
                    {ut.role}
                  </span>
                  {!isCurrentUser && (
                    <button
                      className="pp-tenant-chip-remove"
                      onClick={() => onRemoveTenant(user.user_email, ut.tenant_id)}
                      disabled={assigning}
                      title={`Remove from ${ut.tenant_name}`}
                    >
                      <svg width="8" height="8" viewBox="0 0 8 8" fill="none">
                        <line x1="1" y1="1" x2="7" y2="7" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                        <line x1="7" y1="1" x2="1" y2="7" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                      </svg>
                    </button>
                  )}
                </span>
              ))}
            </div>
          )}

          {/* assign form */}
          {showAssign && (
            <div className="pp-assign-form">
              <div className="pp-assign-form-header">
                <span className="pp-assign-form-title">Assign to tenant</span>
                <button className="pp-assign-cancel" onClick={resetAssignForm} disabled={assigning}>
                  <svg width="11" height="11" viewBox="0 0 11 11" fill="none">
                    <line x1="1" y1="1" x2="10" y2="10" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
                    <line x1="10" y1="1" x2="1" y2="10" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
                  </svg>
                </button>
              </div>

              <select
                className="pp-assign-select"
                value={assignTenantId}
                onChange={(e) => { setAssignTenantId(e.target.value); setPermissions([]); }}
                disabled={assigning}
              >
                <option value="">Choose a tenant…</option>
                {assignableTenants.map((t) => (
                  <option key={t.id} value={t.id}>{t.name}</option>
                ))}
              </select>

              {assignTenantId && (
                <>
                  {/* role picker */}
                  <div className="pp-assign-perm-label">Role</div>
                  <div className="pp-role-toggle" style={{ alignSelf: "flex-start" }}>
                    {["user", "admin"].map((r) => (
                      <button
                        key={r}
                        type="button"
                        className={`pp-role-btn${assignRole === r ? " active" : ""}`}
                        onClick={() => setAssignRole(r)}
                        disabled={assigning}
                      >
                        {r === "user" ? "User" : "Admin"}
                      </button>
                    ))}
                  </div>

                  {/* section access */}
                  <div className="pp-assign-perm-label" style={{ marginTop: 4 }}>Section access</div>
                  <div className="pp-perm-grid">
                    {SIDEBAR_SECTIONS.filter(s => s.key !== "admin").map((s) => (
                      <button
                        key={s.key}
                        type="button"
                        className={`pp-perm-chip${permissions.includes(s.key) ? " active" : ""}`}
                        onClick={() => togglePerm(s.key)}
                        disabled={assigning || assignRole === "admin"}
                        title={assignRole === "admin" ? "Admins get full access" : undefined}
                      >
                        {s.label}
                      </button>
                    ))}
                  </div>
                  {assignRole === "admin" && (
                    <p style={{ fontSize: 11.5, color: "var(--fg-tertiary)", margin: 0 }}>
                      Admins automatically get access to all sections.
                    </p>
                  )}
                </>
              )}

              <button
                className="pp-assign-submit"
                onClick={handleAssignSubmit}
                disabled={!assignTenantId || assigning}
              >
                {assigning ? "Assigning…" : "Assign"}
              </button>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

const AVAILABLE_PERMISSIONS = ["sla","slo","activity","accounts","providers","console","webhooks","dlq","people","admin"];

function InvitePanel({ onInvite, onCancel, inviting }) {
  const [email, setEmail] = useState("");
  const [role, setRole] = useState("user");
  const [permissions, setPermissions] = useState([]);

  const togglePerm = (p) => {
    setPermissions(prev => prev.includes(p) ? prev.filter(x => x !== p) : [...prev, p]);
  };

  const handleSubmit = (e) => {
    e.preventDefault();
    onInvite(email, role, permissions);
  };

  return (
    <div style={{
      position: "fixed", top: 0, left: 0, right: 0, bottom: 0,
      background: "rgba(0, 0, 0, 0.4)", backdropFilter: "blur(2px)",
      display: "flex", alignItems: "center", justifyContent: "center", zIndex: 9999,
      animation: "pp-fade-in 0.15s ease-out"
    }}>
      <div style={{
        background: "var(--surface)", 
        borderRadius: "var(--radius-md)", 
        border: "1px solid var(--border)",
        boxShadow: "0 10px 30px rgba(0,0,0,0.1)",
        width: 420, maxWidth: "90%", boxSizing: "border-box", overflow: "hidden",
        fontFamily: "inherit"
      }}>
        <div style={{ padding: "20px 24px 0" }}>
          <h2 style={{ margin: 0, fontSize: 16, fontWeight: 600, color: "var(--fg)", letterSpacing: "-0.01em" }}>
            Invite People
          </h2>
          <p style={{ margin: "4px 0 20px", fontSize: 13, color: "var(--fg-secondary)" }}>
            Add a new member to this tenant.
          </p>
          
          <form id="invite-form" onSubmit={handleSubmit}>
            <div style={{ display: "flex", flexDirection: "column", gap: 6, marginBottom: 16 }}>
              <label style={{ fontSize: 13, fontWeight: 500, color: "var(--fg)" }}>Email</label>
              <input 
                type="email" 
                className="pp-search"
                required 
                value={email}
                onChange={e => setEmail(e.target.value)}
                style={{ height: 32, padding: "0 10px" }}
                placeholder="name@example.com"
                autoFocus
              />
            </div>

            <div style={{ display: "flex", flexDirection: "column", gap: 6, marginBottom: 16 }}>
              <label style={{ fontSize: 13, fontWeight: 500, color: "var(--fg)" }}>Role</label>
              <div className="pp-role-toggle" style={{ alignSelf: "flex-start" }}>
                <button type="button" className={`pp-role-btn${role === "user" ? " active" : ""}`} onClick={() => setRole("user")}>
                  User
                </button>
                <button type="button" className={`pp-role-btn${role === "admin" ? " active" : ""}`} onClick={() => setRole("admin")}>
                  Admin
                </button>
              </div>
            </div>

            {role !== "admin" && (
              <div style={{ display: "flex", flexDirection: "column", gap: 6, marginBottom: 16 }}>
                <label style={{ fontSize: 13, fontWeight: 500, color: "var(--fg)" }}>Permissions</label>
                <div className="pp-perm-grid">
                  {AVAILABLE_PERMISSIONS.map(p => (
                    <button
                      key={p}
                      type="button"
                      className={`pp-perm-chip${permissions.includes(p) ? " active" : ""}`}
                      onClick={() => togglePerm(p)}
                    >
                      {p}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </form>
        </div>

        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, padding: "16px 24px", background: "var(--surface-secondary)", borderTop: "1px solid var(--separator)" }}>
          <button type="button" onClick={onCancel} style={{ padding: "0 14px", height: 30, borderRadius: "var(--radius-sm)", border: "1px solid var(--border)", background: "var(--surface)", cursor: "pointer", fontSize: 13, fontWeight: 500, color: "var(--fg)", transition: "background 0.1s" }}>
            Cancel
          </button>
          <button type="submit" form="invite-form" className="pp-assign-submit" disabled={inviting || !email}>
            {inviting ? "Inviting..." : "Invite"}
          </button>
        </div>
      </div>
    </div>
  );
}
function PeoplesPage({ selectedTenant, showSnackbar }) {
  const { authFetch } = useAuth();
  const [users, setUsers] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);
  const [currentUser, setCurrentUser] = useState("");
  const [currentRole, setCurrentRole] = useState("");
  const [savingUserId, setSavingUserId] = useState(null);
  const [allTenants, setAllTenants] = useState([]);
  const [userTenants, setUserTenants] = useState({});
  const [adminTenants, setAdminTenants] = useState([]);
  const [assigning, setAssigning] = useState(false);
  const [selectedEmail, setSelectedEmail] = useState(null);
  const [query, setQuery] = useState("");
  const [showInvite, setShowInvite] = useState(false);

  const fetchUsers = useCallback(async (opts = {}) => {
    if (!selectedTenant) return;
    const { showLoader = true } = opts;
    try {
      if (showLoader) setLoading(true);
      setError(null);
      const res = await authFetch(`/api/rbac/users?tenant_id=${selectedTenant}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const json = await res.json();
      const list = json.users || [];
      setUsers(list);
      setCurrentUser(json.current_user || "");
      setCurrentRole(json.current_role || "user");
      setSelectedEmail((prev) => prev ?? (list[0]?.user_email || null));
    } catch (err) {
      setError(err.message);
    } finally {
      if (showLoader) setLoading(false);
    }
  }, [authFetch, selectedTenant]);

  const fetchAllTenants = useCallback(async () => {
    try {
      const res = await authFetch("/api/tenants");
      if (!res.ok) return;
      setAllTenants((await res.json()) || []);
    } catch {}
  }, [authFetch]);

  const fetchUserTenants = useCallback(async (email) => {
    try {
      const res = await authFetch(`/api/rbac/user-tenants?user_email=${encodeURIComponent(email)}`);
      if (!res.ok) return [];
      return await res.json();
    } catch {
      return [];
    }
  }, [authFetch]);

  useEffect(() => { fetchUsers(); }, [fetchUsers]);
  useEffect(() => { if (selectedTenant) fetchAllTenants(); }, [fetchAllTenants, selectedTenant]);

  useEffect(() => {
    if (!users.length) return;
    let cancelled = false;
    (async () => {
      const results = await Promise.all(users.map((u) => fetchUserTenants(u.user_email)));
      if (cancelled) return;
      const map = {};
      users.forEach((u, i) => { map[u.user_email] = results[i] || []; });
      setUserTenants((prev) => ({ ...prev, ...map }));
    })();
    return () => { cancelled = true; };
  }, [users, fetchUserTenants]);

  useEffect(() => {
    if (!currentUser) return;
    fetchUserTenants(currentUser).then((t) =>
      setAdminTenants((t || []).filter((x) => x.role === "admin")),
    );
  }, [currentUser, fetchUserTenants]);

  const handleRoleChange = async (email, newRole) => {
    const user = users.find((u) => u.user_email === email);
    setSavingUserId(email);
    let updatedPerms = user?.permissions || [];
    if (newRole === "admin") {
      if (!updatedPerms.includes("admin")) updatedPerms = [...updatedPerms, "admin"];
    } else {
      updatedPerms = updatedPerms.filter((p) => p !== "admin");
    }
    try {
      const res = await authFetch(`/api/rbac?tenant_id=${selectedTenant}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ user_email: email, role: newRole, permissions: updatedPerms }),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      await fetchUsers({ showLoader: false });
      showSnackbar("Role updated successfully", "success");
    } catch (err) {
      showSnackbar(err.message, "error");
    } finally {
      setSavingUserId(null);
    }
  };

  const handleAssign = async (email, tenantId, role, permissions) => {
    setAssigning(true);
    // Admins get all permissions automatically.
    const resolvedPerms = role === "admin"
      ? ["sla","slo","activity","accounts","providers","console","webhooks","dlq","people","admin"]
      : permissions;
    try {
      const res = await authFetch(`/api/rbac/user-tenants?tenant_id=${tenantId}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ user_email: email, role, permissions: resolvedPerms }),
      });
      if (!res.ok) {
        const err = await res.json().catch(() => null);
        throw new Error(err?.error ?? `HTTP ${res.status}`);
      }
      await fetchUsers({ showLoader: false });
      const updated = await fetchUserTenants(email);
      setUserTenants((prev) => ({ ...prev, [email]: updated || [] }));
      showSnackbar("User assigned to tenant successfully", "success");
    } catch (err) {
      showSnackbar(err.message, "error");
    } finally {
      setAssigning(false);
    }
  };

  const handleRemoveTenant = async (email, tenantId) => {
    try {
      const res = await authFetch(
        `/api/rbac/user-tenants?user_email=${encodeURIComponent(email)}&tenant_id=${tenantId}`,
        { method: "DELETE" },
      );
      if (!res.ok) {
        const err = await res.json().catch(() => null);
        throw new Error(err?.error ?? `HTTP ${res.status}`);
      }
      await fetchUsers({ showLoader: false });
      const updated = await fetchUserTenants(email);
      setUserTenants((prev) => ({ ...prev, [email]: updated || [] }));
    } catch (err) {
      showSnackbar(err.message, "error");
    }
  };

  const isAdmin = currentRole === "admin";
  const filteredUsers = users.filter((u) => {
    const q = query.toLowerCase();
    return !q || u.user_email.toLowerCase().includes(q) || (u.name || "").toLowerCase().includes(q);
  });
  const selectedUser = users.find((u) => u.user_email === selectedEmail) || null;

  return (
    <div className="pp-page">
      {showInvite && (
        <InvitePanel 
          inviting={assigning}
          onCancel={() => setShowInvite(false)}
          onInvite={async (email, role, perms) => {
            await handleAssign(email, selectedTenant, role, perms);
            setShowInvite(false);
          }}
        />
      )}
      {error && (
        <div className="pp-error">
          <svg width="13" height="13" viewBox="0 0 13 13" fill="none">
            <circle cx="6.5" cy="6.5" r="5.75" stroke="currentColor" strokeWidth="1.2" />
            <line x1="6.5" y1="4" x2="6.5" y2="7" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" />
            <circle cx="6.5" cy="9" r="0.7" fill="currentColor" />
          </svg>
          {error}
          <button className="pp-error-dismiss" onClick={() => setError(null)}>Dismiss</button>
        </div>
      )}

      <div className="pp-finder">
        <div className="pp-rail">
          <div className="pp-rail-toolbar">
            <div className="pp-search-wrap">
              <svg className="pp-search-icon" width="12" height="12" viewBox="0 0 12 12" fill="none">
                <circle cx="5" cy="5" r="4" stroke="currentColor" strokeWidth="1.2" />
                <line x1="8.5" y1="8.5" x2="11" y2="11" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" />
              </svg>
              <input
                className="pp-search"
                placeholder="Filter…"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
              {query && (
                <button className="pp-search-clear" onClick={() => setQuery("")}>
                  <svg width="10" height="10" viewBox="0 0 10 10" fill="none">
                    <line x1="1" y1="1" x2="9" y2="9" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                    <line x1="9" y1="1" x2="1" y2="9" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                  </svg>
                </button>
              )}
            </div>
            <button className="pp-rail-refresh" style={{ marginLeft: 8 }} onClick={() => setShowInvite(true)} title="Invite User">
              <svg width="12" height="12" viewBox="0 0 12 12" fill="none">
                <line x1="6" y1="2" x2="6" y2="10" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                <line x1="2" y1="6" x2="10" y2="6" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
              </svg>
            </button>
            <button className="pp-rail-refresh" onClick={fetchUsers} disabled={loading} title="Refresh">
              <svg width="12" height="12" viewBox="0 0 13 13" fill="none">
                <path d="M11.5 6.5A5 5 0 112.5 3.5" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
                <polyline points="9,1 11.5,3.5 9,6" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
              </svg>
            </button>
          </div>

          <div className="pp-rail-count">
            {filteredUsers.length} {filteredUsers.length === 1 ? "member" : "members"}
            {users.filter((u) => u.signed_in).length > 0 && (
              <span className="pp-rail-online-count">
                · {users.filter((u) => u.signed_in).length} online
              </span>
            )}
          </div>

          {loading ? (
            <div className="pp-rail-loading"><div className="spinner" /></div>
          ) : filteredUsers.length === 0 ? (
            <div className="pp-rail-empty">No members found</div>
          ) : (
            <div className="pp-rail-list">
              {filteredUsers.map((user) => (
                <button
                  key={user.user_email}
                  className={`pp-rail-row${(!showInvite && selectedEmail === user.user_email) ? " active" : ""}`}
                  onClick={() => { setSelectedEmail(user.user_email); setShowInvite(false); }}
                >
                  <div className="pp-rail-avatar-wrap">
                    <Avatar user={user} size={30} />
                    <span className={`pp-status-dot${user.signed_in ? " online" : ""}`} />
                  </div>
                  <div className="pp-rail-row-info">
                    <span className="pp-rail-row-name">
                      {user.name || user.user_email.split("@")[0]}
                      {user.user_email === currentUser && <span className="pp-rail-you"> (you)</span>}
                    </span>
                    <span className="pp-rail-row-email">{user.user_email}</span>
                  </div>
                  <span
                    className={`pp-rail-role-dot${user.role === "admin" ? " is-admin" : ""}`}
                    title={user.role}
                  />
                </button>
              ))}
            </div>
          )}
        </div>

        <div className="pp-detail-pane">
          {!selectedUser ? (
            <div className="pp-detail-placeholder">
              <svg width="36" height="36" viewBox="0 0 36 36" fill="none" opacity="0.25">
                <circle cx="14" cy="12" r="6" stroke="currentColor" strokeWidth="1.5" />
                <path d="M2 32c0-6.627 5.373-12 12-12s12 5.373 12 12" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
                <path d="M26 8v8M30 12h-8" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
              <p>Select a member</p>
            </div>
          ) : (
            <DetailPanel
              key={selectedUser.user_email}
              user={selectedUser}
              isCurrentUser={selectedUser.user_email === currentUser}
              isAdmin={isAdmin}
              userTenants={userTenants[selectedUser.user_email]}
              allTenants={allTenants}
              adminTenants={adminTenants}
              saving={savingUserId === selectedUser.user_email}
              assigning={assigning}
              onRoleChange={handleRoleChange}
              onAssign={(email, tenantId, role, perms) => handleAssign(email, tenantId, role, perms)}
              onRemoveTenant={handleRemoveTenant}
            />
          )}
        </div>
      </div>

      {!isAdmin && !loading && (
        <p className="pp-readonly-note">
          <svg width="11" height="11" viewBox="0 0 11 11" fill="none">
            <circle cx="5.5" cy="5.5" r="4.75" stroke="currentColor" strokeWidth="1.1" />
            <line x1="5.5" y1="3.5" x2="5.5" y2="5.5" stroke="currentColor" strokeWidth="1.1" strokeLinecap="round" />
            <circle cx="5.5" cy="7.5" r="0.6" fill="currentColor" />
          </svg>
          Read-only — contact an admin to change roles or tenant access.
        </p>
      )}
    </div>
  );
}

export default PeoplesPage;
