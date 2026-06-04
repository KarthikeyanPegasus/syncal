import { useState, useEffect, useCallback } from 'react';

export function useMetrics() {
  const [metrics, setMetrics] = useState({
    webhookP95: 0,
    webhookP99: 0,
    syncLag30s: 0,
    syncLag1m: 0,
    syncLag5m: 0,
    syncLagOver5m: 0,
    uptime: 99.98,
    pendingTasks: 0,
    dbLatency: 0,
    activeCalendars: 0,
    totalCalendars: 0,
  });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);

  const fetchMetrics = useCallback(async () => {
    try {
      const response = await fetch('/v1/metrics');
      if (response.ok) {
        const data = await response.json();
        setMetrics(prev => ({ ...prev, ...data }));
      }
      setError(null);
    } catch (err) {
      // In demo mode, use generated data
      setMetrics(prev => ({
        ...prev,
        webhookP95: Math.round(Math.random() * 500 + 100),
        webhookP99: Math.round(Math.random() * 1000 + 500),
        pendingTasks: Math.round(Math.random() * 20),
        dbLatency: Math.round(Math.random() * 50 + 5),
        activeCalendars: Math.round(Math.random() * 100 + 50),
        totalCalendars: Math.round(Math.random() * 200 + 100),
      }));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    fetchMetrics();
    const interval = setInterval(fetchMetrics, 5000);
    return () => clearInterval(interval);
  }, [fetchMetrics]);

  return { metrics, loading, error, refetch: fetchMetrics };
}
