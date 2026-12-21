import { useEffect, useState } from 'react';
import { fetchEngineHistory } from '../api/client';
import type { EnginePlatform, IGHistoryRun } from '../types';
import { formatPlatformLabel } from '../utils/format';

type InstagramHistoryStatus = 'loading' | 'success' | 'empty' | 'failure';

export function useInstagramHistory(tag: string, reloadKey: string, platform: EnginePlatform = 'instagram') {
  const [status, setStatus] = useState<InstagramHistoryStatus>('loading');
  const [runs, setRuns] = useState<IGHistoryRun[]>([]);
  const [errorMsg, setErrorMsg] = useState('');
  const [retryTick, setRetryTick] = useState(0);

  useEffect(() => {
    const ac = new AbortController();
    setStatus((prev) => (prev === 'success' || prev === 'empty' ? prev : 'loading'));
    fetchEngineHistory(platform, tag, ac.signal)
      .then((history) => {
        if (ac.signal.aborted) return;
        setRuns(history.runs);
        setStatus(history.runs.length > 0 ? 'success' : 'empty');
      })
      .catch((err: unknown) => {
        if (ac.signal.aborted || (err as { name?: string })?.name === 'AbortError') return;
        setRuns([]);
        setErrorMsg(err instanceof Error ? err.message : `Gagal memuat riwayat run ${formatPlatformLabel(platform)}.`);
        setStatus('failure');
      });
    return () => ac.abort();
  }, [tag, reloadKey, retryTick, platform]);

  return { status, runs, errorMsg, retry: () => setRetryTick((n) => n + 1) };
}
