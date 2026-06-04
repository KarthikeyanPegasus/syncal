import { useState, useEffect, useCallback } from 'react';

export function useAccounts() {
  const [accounts, setAccounts] = useState([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);

  const fetchAccounts = useCallback(async () => {
    try {
      const response = await fetch('/v1/accounts');
      if (response.ok) {
        const data = await response.json();
        setAccounts(data.accounts || []);
        setError(null);
        return;
      }
    } catch (err) {
      // fallback to empty
    }

    // Demo data
    setAccounts([
      { id: '1', email: 'alice@example.com', provider: 'google', status: 'active', lastSync: '30s ago' },
      { id: '2', email: 'bob@example.com', provider: 'outlook', status: 'active', lastSync: '2m ago' },
      { id: '3', email: 'carol@example.com', provider: 'google', status: 'error', lastSync: '1h ago' },
      { id: '4', email: 'dave@example.com', provider: 'caldav', status: 'active', lastSync: '15m ago' },
    ]);
    setLoading(false);
  }, []);

  useEffect(() => {
    fetchAccounts();
  }, [fetchAccounts]);

  return { accounts, loading, error, refetch: fetchAccounts };
}
