import { useCallback, useEffect, useRef, useState } from 'react';
import {
  fetchInstagramRun,
  fetchInstagramRuns,
  finishInstagramSearch,
  startInstagramRun,
  stopInstagramRun,
} from '../api/client';
import type { IGRunDetail, IGRunStatus } from '../types';

export const IG_POLL_MS = 1500;

export type InstagramRunViewStatus = 'idle' | 'starting' | IGRunStatus | 'error';
export type InstagramStopStatus = 'idle' | 'pending' | 'failed';
export type InstagramFinishSearchState =
  | { status: 'idle' | 'pending' }
  | { status: 'failed'; message: string };

function messageOf(err: unknown, fallback: string): string {
  return err instanceof Error && err.message ? err.message : fallback;
}

export function useInstagramRun(enabled: boolean, onFinished: (hashtag: string) => void) {
  const [status, setStatus] = useState<InstagramRunViewStatus>('idle');
  const [detail, setDetail] = useState<IGRunDetail | null>(null);
  const [errorMsg, setErrorMsg] = useState('');
  const [stopStatus, setStopStatus] = useState<InstagramStopStatus>('idle');
  const [finishSearchState, setFinishSearchState] = useState<InstagramFinishSearchState>({ status: 'idle' });

  const runIdRef = useRef<number | null>(null);
  const lastHashtagRef = useRef('');
  const timerRef = useRef<number | null>(null);
  const watchRef = useRef<AbortController | null>(null);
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
          const next = await fetchInstagramRun(runId, controller.signal);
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
          setErrorMsg(messageOf(err, 'Gagal memantau run Instagram.'));
          setStatus('error');
        }
      };
      void tick();
    },
    [clearWatch],
  );

  const start = useCallback(
    async (hashtag: string) => {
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
        const { id } = await startInstagramRun(hashtag, controller.signal);
        if (!controller.signal.aborted) watch(id);
      } catch (err) {
        if (controller.signal.aborted) return;
        setErrorMsg(messageOf(err, 'Gagal memulai run Instagram.'));
        setStatus('error');
      }
    },
    [clearWatch, watch],
  );

  const stop = useCallback(async () => {
    const runId = runIdRef.current;
    const watchController = watchRef.current;
    if (runId === null || !watchController || watchController.signal.aborted) return;
    setStopStatus('pending');
    setErrorMsg('');
    try {
      await stopInstagramRun(runId);
    } catch (err) {
      if (watchController.signal.aborted) return;
      setErrorMsg(messageOf(err, 'Gagal menghentikan run.'));
      setStopStatus('failed');
    }
  }, []);

  const finishSearch = useCallback(async () => {
    const runId = runIdRef.current;
    const watchController = watchRef.current;
    if (runId === null || !watchController || watchController.signal.aborted) return;
    setFinishSearchState({ status: 'pending' });
    try {
      await finishInstagramSearch(runId);
    } catch (err) {
      if (watchController.signal.aborted) return;
      setFinishSearchState({
        status: 'failed',
        message: messageOf(err, 'Gagal mengakhiri pencarian.'),
      });
    }
  }, []);

  const monitor = useCallback((runId: number) => {
    setStatus('starting');
    setDetail(null);
    setErrorMsg('');
    setStopStatus('idle');
    setFinishSearchState({ status: 'idle' });
    watch(runId);
  }, [watch]);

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
    clearWatch();
    runIdRef.current = null;
    setStatus('idle');
    setDetail(null);
    setErrorMsg('');
    setStopStatus('idle');
    setFinishSearchState({ status: 'idle' });
  }, [clearWatch]);

  useEffect(() => {
    if (!enabled) return;
    const ac = new AbortController();
    fetchInstagramRuns(ac.signal)
      .then((runs) => {
        if (ac.signal.aborted || watchRef.current !== null) return;
        const active =
          runs.find((r) => r.status === 'running') ?? runs.find((r) => r.status === 'queued');
        if (active) monitor(active.id);
      })
      .catch(() => {});
    return () => ac.abort();
  }, [enabled, monitor]);

  useEffect(() => clearWatch, [clearWatch]);

  return {
    status, detail, errorMsg, stopStatus, finishSearchState,
    start, stop, finishSearch, retry, dismiss, monitor,
  };
}
