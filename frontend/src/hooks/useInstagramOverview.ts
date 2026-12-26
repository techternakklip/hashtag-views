import { useEffect, useState } from 'react';
import { fetchEngineHashtag } from '../api/client';
import type { EnginePlatform, IGHashtagOverview } from '../types';
import { formatPlatformLabel } from '../utils/format';

type OverviewState =
  | { status: 'loading' }
  | { status: 'success'; overview: IGHashtagOverview }
  | { status: 'failure'; message: string };

export function useInstagramOverview(tag: string, reloadKey: number, platform: EnginePlatform = 'instagram') {
  const [state, setState] = useState<OverviewState>({ status: 'loading' });
  const [retryTick, setRetryTick] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setState((prev) => (prev.status === 'success' ? prev : { status: 'loading' }));
    fetchEngineHashtag(platform, tag, controller.signal)
      .then((overview) => {
        if (!controller.signal.aborted) setState({ status: 'success', overview });
      })
      .catch((err: unknown) => {
        if (controller.signal.aborted) return;
        setState((prev) => (prev.status === 'success' ? prev : {
          status: 'failure',
          message: err instanceof Error ? err.message : `Gagal memuat hasil ${formatPlatformLabel(platform)}.`,
        }));
      });
    return () => controller.abort();
  }, [tag, reloadKey, retryTick, platform]);

  return { state, retry: () => setRetryTick((n) => n + 1) };
}
