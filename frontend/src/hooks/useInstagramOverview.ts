import { useEffect, useState } from 'react';
import { fetchInstagramHashtag } from '../api/client';
import type { IGHashtagOverview } from '../types';

type OverviewState =
  | { status: 'loading' }
  | { status: 'success'; overview: IGHashtagOverview }
  | { status: 'failure'; message: string };

export function useInstagramOverview(tag: string, reloadKey: number) {
  const [state, setState] = useState<OverviewState>({ status: 'loading' });
  const [retryTick, setRetryTick] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setState({ status: 'loading' });
    fetchInstagramHashtag(tag, controller.signal)
      .then((overview) => {
        if (!controller.signal.aborted) setState({ status: 'success', overview });
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        setState({
          status: 'failure',
          message: err instanceof Error ? err.message : 'Gagal memuat hasil Instagram.',
        });
      });
    return () => controller.abort();
  }, [tag, reloadKey, retryTick]);

  return { state, retry: () => setRetryTick((n) => n + 1) };
}
