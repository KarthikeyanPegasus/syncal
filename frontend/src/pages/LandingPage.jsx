import React from 'react';
import { Link } from 'react-router-dom';

export default function LandingPage() {
  return (
    <div style={{
      minHeight: "100vh",
      background: "#ffffff",
      color: "#1d1d1f",
      fontFamily: "-apple-system, BlinkMacSystemFont, 'SF Pro Display', 'SF Pro Text', 'Segoe UI', Roboto, sans-serif",
      display: "flex",
      flexDirection: "column",
      overflowX: "hidden"
    }}>
      <header style={{
        display: "flex",
        alignItems: "center",
        justifyContent: "space-between",
        padding: "20px 40px",
        maxWidth: 1200,
        margin: "0 auto",
        width: "100%",
        boxSizing: "border-box"
      }}>
        <div style={{ fontWeight: 600, fontSize: 20, letterSpacing: "-0.02em" }}>
          SynCal
        </div>
        <nav style={{ display: "flex", gap: 32, alignItems: "center" }}>
          <a href="#architecture" style={{ color: "#1d1d1f", textDecoration: "none", fontSize: 14, fontWeight: 500 }}>Architecture</a>
          <Link to="/docs" style={{ color: "#1d1d1f", textDecoration: "none", fontSize: 14, fontWeight: 500 }}>Docs</Link>
          <a href="https://github.com/KarthikeyanPegasus/syncal" target="_blank" rel="noreferrer" style={{
            color: "#1d1d1f", textDecoration: "none", fontSize: 14, fontWeight: 500
          }}>
            GitHub
          </a>
          <Link to="/login" style={{
            background: "#1d1d1f",
            color: "#ffffff",
            padding: "8px 16px",
            borderRadius: 20,
            textDecoration: "none",
            fontSize: 14,
            fontWeight: 500,
            transition: "opacity 0.2s"
          }} onMouseOver={e => e.target.style.opacity = 0.8} onMouseOut={e => e.target.style.opacity = 1}>
            Sign In
          </Link>
        </nav>
      </header>

      <main style={{ flex: 1, display: "flex", flexDirection: "column", alignItems: "center" }}>
        
        {/* HERO SECTION */}
        <section style={{
          display: "flex", flexDirection: "column", alignItems: "center", justifyContent: "center",
          padding: "80px 20px", textAlign: "center", width: "100%", maxWidth: 1000
        }}>
          <h1 style={{
            fontSize: "clamp(48px, 8vw, 80px)", fontWeight: 700, letterSpacing: "-0.04em",
            lineHeight: 1.05, maxWidth: 900, margin: "0 0 24px", color: "#1d1d1f"
          }}>
            The reliable calendar<br />sync infrastructure.
          </h1>
          <p style={{
            fontSize: "clamp(18px, 2.5vw, 24px)", color: "#86868b", fontWeight: 400,
            maxWidth: 600, margin: "0 0 48px", lineHeight: 1.4
          }}>
            Build powerful scheduling features with our unified API. We handle the edge cases, stateful syncing, and rate limits so you don't have to.
          </p>
          <div style={{ display: "flex", gap: 16 }}>
            <Link to="/login" style={{
              background: "#007aff", color: "#ffffff", padding: "16px 32px", borderRadius: 30,
              textDecoration: "none", fontSize: 17, fontWeight: 600, letterSpacing: "-0.01em",
              transition: "transform 0.2s, opacity 0.2s"
            }} onMouseOver={e => { e.target.style.opacity = 0.9; e.target.style.transform = "scale(1.02)"; }} onMouseOut={e => { e.target.style.opacity = 1; e.target.style.transform = "scale(1)"; }}>
              Try it out
            </Link>
            <Link to="/docs" style={{
              background: "rgba(0,0,0,0.05)", color: "#1d1d1f", padding: "16px 32px", borderRadius: 30,
              textDecoration: "none", fontSize: 17, fontWeight: 600, letterSpacing: "-0.01em",
              transition: "background 0.2s"
            }} onMouseOver={e => e.target.style.background = "rgba(0,0,0,0.08)"} onMouseOut={e => e.target.style.background = "rgba(0,0,0,0.05)"}>
              Read the Docs
            </Link>
          </div>
        </section>

        {/* ARCHITECTURE INFOGRAPHIC SECTION */}
        <section id="architecture" style={{
          width: "100%", background: "#f5f5f7", padding: "100px 20px", display: "flex", flexDirection: "column", alignItems: "center"
        }}>
          <div style={{ maxWidth: 1000, width: "100%" }}>
            <h2 style={{ fontSize: 40, fontWeight: 700, letterSpacing: "-0.02em", marginBottom: 16, textAlign: "center" }}>
              Enterprise-Grade Topology
            </h2>
            <p style={{ fontSize: 20, color: "#86868b", textAlign: "center", maxWidth: 700, margin: "0 auto 64px" }}>
              Decoupled webhook ingress, resilient Pub/Sub buffering, and Cadence-backed workflow orchestration.
            </p>

            <div style={{
              background: "#ffffff", borderRadius: 24, padding: "40px",
              boxShadow: "0 20px 40px rgba(0,0,0,0.04), 0 1px 3px rgba(0,0,0,0.05)",
              display: "flex", justifyContent: "center", overflow: "hidden"
            }}>
              <svg width="100%" height="auto" viewBox="0 0 900 400" fill="none" xmlns="http://www.w3.org/2000/svg" style={{ maxWidth: 800 }}>
                {/* Providers */}
                <rect x="50" y="50" width="160" height="60" rx="12" fill="#E8F1FF" stroke="#007aff" strokeWidth="2" />
                <text x="130" y="85" fontFamily="sans-serif" fontSize="16" fontWeight="600" fill="#007aff" textAnchor="middle">Providers</text>
                <text x="130" y="100" fontFamily="sans-serif" fontSize="11" fill="#007aff" textAnchor="middle">Google, MS, Apple</text>
                
                <path d="M210 80 L320 80" stroke="#86868b" strokeWidth="2" strokeDasharray="4 4" markerEnd="url(#arrow)" />
                <text x="265" y="70" fontFamily="sans-serif" fontSize="12" fill="#86868b" textAnchor="middle">Webhooks</text>

                {/* Gateway */}
                <rect x="330" y="50" width="160" height="60" rx="12" fill="#F3E8FF" stroke="#AF52DE" strokeWidth="2" />
                <text x="410" y="85" fontFamily="sans-serif" fontSize="16" fontWeight="600" fill="#AF52DE" textAnchor="middle">Ingress Gateway</text>

                <path d="M410 110 L410 180" stroke="#86868b" strokeWidth="2" markerEnd="url(#arrow)" />
                <text x="440" y="150" fontFamily="sans-serif" fontSize="12" fill="#86868b" textAnchor="middle">Pub/Sub</text>

                {/* Redis */}
                <rect x="330" y="190" width="160" height="60" rx="12" fill="#FFE8E8" stroke="#FF3B30" strokeWidth="2" />
                <text x="410" y="225" fontFamily="sans-serif" fontSize="16" fontWeight="600" fill="#FF3B30" textAnchor="middle">Redis Buffer</text>

                <path d="M490 220 L620 220" stroke="#86868b" strokeWidth="2" markerEnd="url(#arrow)" />

                {/* Cadence */}
                <rect x="630" y="190" width="180" height="60" rx="12" fill="#E8FFF0" stroke="#34C759" strokeWidth="2" />
                <text x="720" y="225" fontFamily="sans-serif" fontSize="16" fontWeight="600" fill="#34C759" textAnchor="middle">Cadence Workers</text>

                <path d="M720 190 L720 120" stroke="#86868b" strokeWidth="2" markerEnd="url(#arrow)" />

                {/* DB */}
                <rect x="630" y="50" width="180" height="60" rx="12" fill="#FFF5E8" stroke="#FF9500" strokeWidth="2" />
                <text x="720" y="85" fontFamily="sans-serif" fontSize="16" fontWeight="600" fill="#FF9500" textAnchor="middle">PostgreSQL DB</text>

                <path d="M630 80 L490 80" stroke="#86868b" strokeWidth="2" markerEnd="url(#arrow)" />
                <text x="560" y="70" fontFamily="sans-serif" fontSize="12" fill="#86868b" textAnchor="middle">Cache Layer Sync</text>

                <defs>
                  <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
                    <path d="M 0 0 L 10 5 L 0 10 z" fill="#86868b" />
                  </marker>
                </defs>
              </svg>
            </div>

            {/* Feature Cards */}
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(300px, 1fr))", gap: 24, marginTop: 40 }}>
              <div style={{ background: "#ffffff", padding: 32, borderRadius: 20 }}>
                <h3 style={{ margin: "0 0 12px", fontSize: 20, fontWeight: 600 }}>Multi-Tenant B2B</h3>
                <p style={{ margin: 0, fontSize: 15, color: "#86868b", lineHeight: 1.5 }}>
                  Secure data partitioning. Bring-Your-Own OAuth credentials. Isolate endpoints using API keys assigned to distinct environments (Live / Test).
                </p>
              </div>
              <div style={{ background: "#ffffff", padding: 32, borderRadius: 20 }}>
                <h3 style={{ margin: "0 0 12px", fontSize: 20, fontWeight: 600 }}>Stateful Synchronization</h3>
                <p style={{ margin: 0, fontSize: 15, color: "#86868b", lineHeight: 1.5 }}>
                  Event cache layers reduce API consumption. Incremental sync tokens, Cadence workflows, and dynamic resolving algorithms abstract the polling.
                </p>
              </div>
              <div style={{ background: "#ffffff", padding: 32, borderRadius: 20 }}>
                <h3 style={{ margin: "0 0 12px", fontSize: 20, fontWeight: 600 }}>Rate Limit Orchestration</h3>
                <p style={{ margin: 0, fontSize: 15, color: "#86868b", lineHeight: 1.5 }}>
                  Strict global, tenant-level, and per-account rate limit honoring. Redis-backed sliding window counters ensure provider compliance without dropped requests.
                </p>
              </div>
            </div>
          </div>
        </section>

      </main>

      <footer style={{
        padding: "40px",
        textAlign: "center",
        color: "#86868b",
        fontSize: 13,
        borderTop: "1px solid #d2d2d7",
        background: "#f5f5f7"
      }}>
        © {new Date().getFullYear()} SynCal. All rights reserved.
      </footer>
    </div>
  );
}
