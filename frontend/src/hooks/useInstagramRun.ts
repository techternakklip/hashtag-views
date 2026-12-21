import { useCallback, useEffect, useRef, useState } from 'react';
import {
  fetchEngineRun,
  fetchEngineRuns,
  finishEngineSearch,
  startEngineRun,
  stopEngineRun,
} from '../api/client';
import type { EnginePlatform, IGRunDetail, IGRunStatus } from '../types';
import { formatPlatformLabel } from '../utils/format';

export const IG_POLL_MS = 1500;

export type InstagramRunViewStatus = 'idle' | 'starting' | IGRunStatus | 'error';
export type InstagramStopStatus = 'idle' | 'pending' | 'failed';
export type InstagramFinishSearchState =
  | { status: 'idle' | 'pending' }
  | { status: 'failed'; message: string };

function messageOf(err: unknown, fallback: string): string {
  return err instanceof Error && err.message ? err.message : fallback;
}

export function useInstagramRun(
  enabled: boolean,
  onFinished: (hashtag: string) => void,
  platform: EnginePlatform = 'instagram',
) {
  const label = formatPlatformLabel(platform);
  const [status, setStatus] = useState<InstagramRunViewStatus>('idle');
  const [detail, setDetail] = useState<IGRunDetail | null>(null);
  const [errorMsg, setErrorMsg] = useState('');
  const [stopStatus, setStopStatus] = useState<InstagramStopStatus>('idle');
  const [finishSearchState, setFinishSearchState] = useState<InstagramFinishSearchState>({ status: 'idle' });

  const runIdRef = useRef<number | null>(null);
  const lastHashtagRef = useRef('');
  const timerRef = useRef<number | null>(null);
  const watchRef = useRef<AbortController | null>(null);
  const followRef = useRef<AbortController | null>(null);
  const onFinishedRef = useRef(onFinished);
  onFinishedRef.current = onFinished;

  const clearWatch = useCallback(() => {
    watchRef.current?.abort();
    watchRef.current = null;
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  }, []);

  const watch = useCallback(
    (runId: number) => {
      clearWatch();
      const controller = new AbortController();
      watchRef.current = controller;
      runIdRef.current = runId;
      const tick = async () => {
        if (controller.signal.aborted) return;
        try {
          const next = await fetchEngineRun(platform, runId, controller.signal);
          if (controller.signal.aborted) return;
          setDetail(next);
          setStatus(next.run.status);
          if (next.run.status !== 'running' || next.run.step !== 'search') {
            setFinishSearchState({ status: 'idle' });
          }
          lastHashtagRef.current = next.run.hashtag;
          if (next.run.status === 'queued' || next.run.status === 'running') {
            timerRef.current = window.setTimeout(tick, IG_POLL_MS);
            return;
          }
          controller.abort();
          setStopStatus('idle');
          onFinishedRef.current(next.run.hashtag);
        } catch (err) {
          if (controller.signal.aborted) return;
          setErrorMsg(messageOf(err, `Gagal memantau run ${label}.`));
          setStatus('error');
        }
      };
      void tick();
    },
    [clearWatch, platform, label],
  );

  const cancelFollow = useCallback(() => {
    followRef.current?.abort();
    followRef.current = null;
  }, []);

  const start = useCallback(
    async (hashtag: string) => {
      cancelFollow();
      clearWatch();
      const controller = new AbortController();
      watchRef.current = controller;
      runIdRef.current = null;
      lastHashtagRef.current = hashtag;
      setStatus('starting');
      setDetail(null);
      setErrorMsg('');
      setStopStatus('idle');
      setFinishSearchState({ status: 'idle' });
      try {
        const { id } = await startEngineRun(platform, hashtag, controller.signal);
        if (!controller.signal.aborted) watch(id);
      } catch (err) {
        if (controller.signal.aborted) return;
        setErrorMsg(messageOf(err, `Gagal memulai run ${label}.`));
        setStatus('error');
      }
    },
    [cancelFollow, clearWatch, watch, platform, label],
  );

  const stop = useCallback(async () => {
    const runId = runIdRef.current;
    const watchController = watchRef.current;
    if (runId === null || !watchController || watchController.signal.aborted) return;
    setStopStatus('pending');
    setErrorMsg('');
    try {
      await stopEngineRun(platform, runId);
    } catch (err) {
      if (watchController.signal.aborted) return;
      setErrorMsg(messageOf(err, 'Gagal menghentikan run.'));
      setStopStatus('failed');
    }
  }, [platform]);

  const finishSearch = useCallback(async () => {
    const runId = runIdRef.current;
    const watchController = watchRef.current;
    if (runId === null || !watchController || watchController.signal.aborted) return;
    setFinishSearchState({ status: 'pending' });
    try {
      await finishEngineSearch(platform, runId);
    } catch (err) {
      if (watchController.signal.aborted) return;
      setFinishSearchState({
        status: 'failed',
        message: messageOf(err, 'Gagal mengakhiri pencarian.'),
      });
    }
  }, [platform]);

  const monitor = useCallback((runId: number) => {
    setStatus('starting');
    setDetail(null);
    setErrorMsg('');
    setStopStatus('idle');
    setFinishSearchState({ status: 'idle' });
    watch(runId);
  }, [watch]);

  // follow watches the hashtag's queued or running run, if it is not the run
  // watched already. Only a hashtag the user picks calls it, so the panel and
  // the picked hashtag never chase each other.
  const follow = useCallback((hashtag: string) => {
    cancelFollow();
    const controller = new AbortController();
    followRef.current = controller;
    fetchEngineRuns(platform, controller.signal)
      .then((runs) => {
        if (controller.signal.aborted) return;
        const mine = runs.filter((r) => r.hashtag === hashtag);
        const active = mine.find((r) => r.status === 'running') ?? mine.find((r) => r.status === 'queued');
        if (active && active.id !== runIdRef.current) monitor(active.id);
      })
      .catch(() => {});
  }, [cancelFollow, monitor, platform]);

  const retry = useCallback(() => {
    const runId = runIdRef.current;
    setErrorMsg('');
    if (runId !== null) {
      setStatus('starting');
      watch(runId);
      return;
    }
    if (lastHashtagRef.current) {
      void start(lastHashtagRef.current);
    }
  }, [start, watch]);

  const dismiss = useCallback(() => {
    cancelFollow();
    clearWatch();
    runIdRef.current = null;
    setStatus('idle');
    setDetail(null);
    setErrorMsg('');
    setStopStatus('idle');
    setFinishSearchState({ status: 'idle' });
  }, [cancelFollow, clearWatch]);

  useEffect(() => {
    if (!enabled) return;
    const ac = new AbortController();
    fetchEngineRuns(platform, ac.signal)
      .then((runs) => {
        if (ac.signal.aborted || watchRef.current !== null) return;
        const active =
          runs.find((r) => r.status === 'running') ?? runs.find((r) => r.status === 'queued');
        if (active) monitor(active.id);
      })
      .catch(() => {});
    return () => ac.abort();
  }, [enabled, monitor, platform]);

  useEffect(() => () => {
    cancelFollow();
    clearWatch();
  }, [cancelFollow, clearWatch]);

  return {
    status, detail, errorMsg, stopStatus, finishSearchState,
    start, stop, finishSearch, retry, dismiss, monitor, follow,
  };
}
