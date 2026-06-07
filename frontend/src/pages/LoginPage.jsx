import { useState, useEffect, useRef } from "react";
import { useAuth } from "../auth/AuthContext";
import "./LoginPage.css";

export default function LoginPage() {
  const { signIn } = useAuth();
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(false);
  const btnRef = useRef(null);
  const initializedRef = useRef(false);

  const renderGoogleButton = () => {
    if (!window.google?.accounts?.id || !btnRef.current) return;
    btnRef.current.innerHTML = "";
    window.google.accounts.id.renderButton(btnRef.current, {
      theme: "outline",
      size: "large",
      width: 260,
      text: "signin_with",
      shape: "rectangular",
      logo_alignment: "left",
    });
  };

  useEffect(() => {
    const clientId = import.meta.env.VITE_GOOGLE_CLIENT_ID;
    if (!clientId) {
      setError("VITE_GOOGLE_CLIENT_ID is not set.");
      return;
    }

    const init = () => {
      if (!window.google?.accounts?.id) return;
      if (initializedRef.current) return;
      initializedRef.current = true;
      window.google.accounts.id.initialize({
        client_id: clientId,
        callback: handleCredential,
        auto_select: false,
      });
      renderGoogleButton();
    };

    if (window.google?.accounts?.id) {
      init();
    } else {
      const interval = setInterval(() => {
        if (window.google?.accounts?.id) {
          clearInterval(interval);
          init();
        }
      }, 80);
      return () => clearInterval(interval);
    }
  }, []);

  // After a failed attempt the spinner is replaced by the button container
  // again — re-render the Google button into it, since GIS won't redraw on its
  // own. Without this the button would silently vanish and block any retry.
  useEffect(() => {
    if (!loading && initializedRef.current) {
      renderGoogleButton();
    }
  }, [loading]);

  const handleCredential = async (response) => {
    setLoading(true);
    setError(null);
    // Client-side deadline so the spinner can never hang forever even if the
    // backend stalls.
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 15000);
    try {
      const res = await fetch("/api/auth/verify", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ credential: response.credential }),
        signal: controller.signal,
      });
      const data = await res.json();
      if (!res.ok) {
        setError(data.error ?? "Sign-in failed");
        return;
      }
      signIn(data.token, { email: data.email, name: data.name, picture: data.picture });
    } catch (err) {
      setError(
        err.name === "AbortError"
          ? "Sign-in timed out — please try again."
          : "Network error — please try again.",
      );
    } finally {
      clearTimeout(timeout);
      setLoading(false);
    }
  };


  return (
    <div className="login-shell">
      <div className="login-card">
        <div className="login-brand">
          <img src="/syncal-logo.png" alt="SynCal" className="login-logo" />
          <span className="login-app-name">SynCal Dashboard</span>
        </div>

        <h1 className="login-title">Sign in to continue</h1>
        <p className="login-subtitle">Calendar sync monitoring and management.</p>

        <div className="login-btn-area">
          {loading ? (
            <div className="login-loading">
              <span className="spinner" />
              Signing in…
            </div>
          ) : (
            <div ref={btnRef} />
          )}
        </div>

        {error && (
          <div className="login-error">
            {error}
          </div>
        )}

      </div>
    </div>
  );
}
