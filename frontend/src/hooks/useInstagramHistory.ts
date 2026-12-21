import { useEffect, useState } from 'react';
import { fetchInstagramHistory } from '../api/client';
import type { IGHistoryRun } from '../types';

type InstagramHistoryStatus = 'loading' | 'success' | 'empty' | 'failure';

export function useInstagramHistory(tag: string, reloadKey: string) {
  const [status, setStatus] = useState<InstagramHistoryStatus>('loading');
  const [runs, setRuns] = useState<IGHistoryRun[]>([]);
  const [errorMsg, setErrorMsg] = useState('');
  const [retryTick, setRetryTick] = useState(0);

  useEffect(() => {
    const ac = new AbortController();
    // A reload keeps the list shown until the new answer is in.
    setStatus((prev) => (prev === 'success' || prev === 'empty' ? prev : 'loading'));
    fetchInstagramHistory(tag, ac.signal)
      .then((history) => {
        if (ac.signal.aborted) return;
        setRuns(history.runs);
        setStatus(history.runs.length > 0 ? 'success' : 'empty');
      })
      .catch((err: unknown) => {
        if (ac.signal.aborted || (err as { name?: string })?.name === 'AbortError') return;
        setRuns([]);
        setErrorMsg(err instanceof Error ? err.message : 'Gagal memuat riwayat run Instagram.');
        setStatus('failure');
      });
    return () => ac.abort();
  }, [tag, reloadKey, retryTick]);

  return { status, runs, errorMsg, retry: () => setRetryTick((n) => n + 1) };
}
