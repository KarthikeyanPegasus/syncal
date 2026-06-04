import { createContext, useContext, useState, useEffect, useCallback } from "react";

const AuthContext = createContext(null);

const TOKEN_KEY = "syncal_auth_token";
const USER_KEY  = "syncal_auth_user";

export function AuthProvider({ children }) {
  const [token, setToken] = useState(() => localStorage.getItem(TOKEN_KEY));
  const [user, setUser]   = useState(() => {
    const s = localStorage.getItem(USER_KEY);
    return s ? JSON.parse(s) : null;
  });
  const [checking, setChecking] = useState(!!localStorage.getItem(TOKEN_KEY));

  useEffect(() => {
    const stored = localStorage.getItem(TOKEN_KEY);
    if (!stored) { setChecking(false); return; }

    const controller = new AbortController();

    fetch("/api/auth/me", {
      headers: { Authorization: `Bearer ${stored}` },
      signal: controller.signal,
    })
      .then((r) => {
        if (!r.ok) throw new Error("expired");
        return r.json();
      })
      .then((data) => {
        setUser(data);
        setToken(stored);
      })
      .catch((err) => {
        if (err.name === "AbortError") return; // StrictMode cleanup — ignore
        // Only clear the session on an explicit auth rejection (401/403).
        // Network errors or server errors should not log the user out.
        if (err.message === "expired") {
          localStorage.removeItem(TOKEN_KEY);
          localStorage.removeItem(USER_KEY);
          setUser(null);
          setToken(null);
        }
      })
      .finally(() => { if (!controller.signal.aborted) setChecking(false); });

    return () => controller.abort();
  }, []);

  const signIn = useCallback((sessionToken, userInfo) => {
    localStorage.setItem(TOKEN_KEY, sessionToken);
    localStorage.setItem(USER_KEY, JSON.stringify(userInfo));
    setToken(sessionToken);
    setUser(userInfo);
  }, []);

  const signOut = useCallback(() => {
    localStorage.removeItem(TOKEN_KEY);
    localStorage.removeItem(USER_KEY);
    setToken(null);
    setUser(null);
    window.google?.accounts?.id?.disableAutoSelect();
  }, []);

  const authFetch = useCallback(
    async (url, options = {}) => {
      const headers = { ...options.headers };
      if (token) headers.Authorization = `Bearer ${token}`;
      const res = await fetch(url, { ...options, headers });
      // If the server says the session is gone, sign out immediately so the
      // user sees the login screen rather than silent empty data everywhere.
      if (res.status === 401) {
        localStorage.removeItem(TOKEN_KEY);
        localStorage.removeItem(USER_KEY);
        setToken(null);
        setUser(null);
      }
      return res;
    },
    [token],
  );

  return (
    <AuthContext.Provider value={{ user, token, checking, signIn, signOut, authFetch }}>
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth() {
  return useContext(AuthContext);
}
