import { useCallback, useEffect, useRef, useState } from 'react';
import {
  ApiError,
  fetchInstagramHashtag,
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
  const [starting, setStarting] = useState(false);
  const [startError, setStartError] = useState('');
  const [stopStatus, setStopStatus] = useState<InstagramStopStatus>('idle');
  const [finishSearchState, setFinishSearchState] = useState<InstagramFinishSearchState>({ status: 'idle' });

  const runIdRef = useRef<number | null>(null);
  const lastHashtagRef = useRef('');
  const timerRef = useRef<number | null>(null);
  const watchRef = useRef<AbortController | null>(null);
  const startRef = useRef<AbortController | null>(null);
  const pausedRef = useRef(false);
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
      pausedRef.current = false;
      const controller = new AbortController();
      watchRef.current = controller;
      runIdRef.current = runId;
      const release = () => {
        if (watchRef.current === controller) watchRef.current = null;
      };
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
          release();
          setStopStatus('idle');
          onFinishedRef.current(next.run.hashtag);
        } catch (err) {
          if (controller.signal.aborted) return;
          release();
          setErrorMsg(messageOf(err, 'Gagal memantau run Instagram.'));
          setStatus('error');
        }
      };
      void tick();
    },
    [clearWatch],
  );

  const monitor = useCallback((runId: number) => {
    setStatus('starting');
    setDetail(null);
    setErrorMsg('');
    setStartError('');
    setStopStatus('idle');
    setFinishSearchState({ status: 'idle' });
    watch(runId);
  }, [watch]);

  const start = useCallback(
    async (hashtag: string) => {
      startRef.current?.abort();
      const controller = new AbortController();
      startRef.current = controller;
      setStarting(true);
      setStartError('');
      const showing = runIdRef.current !== null;
      if (!showing) {
        setStatus('starting');
        setErrorMsg('');
      }
      try {
        const { id } = await startInstagramRun(hashtag, controller.signal);
        if (controller.signal.aborted) return;
        lastHashtagRef.current = hashtag;
        monitor(id);
      } catch (err) {
        if (controller.signal.aborted) return;
        if (err instanceof ApiError && err.status === 409) {
          try {
            const overview = await fetchInstagramHashtag(hashtag, controller.signal);
            if (controller.signal.aborted) return;
            if (overview.activeRun) {
              lastHashtagRef.current = overview.activeRun.hashtag;
              monitor(overview.activeRun.id);
              return;
            }
          } catch {
            if (controller.signal.aborted) return;
          }
        }
        const message = messageOf(err, 'Gagal memulai run Instagram.');
        if (showing) {
          setStartError(message);
          return;
        }
        lastHashtagRef.current = hashtag;
        setDetail(null);
        setErrorMsg(message);
        setStatus('error');
      } finally {
        if (startRef.current === controller) {
          startRef.current = null;
          setStarting(false);
        }
      }
    },
    [monitor],
  );

  const stop = useCallback(async () => {
    const runId = runIdRef.current;
    if (runId === null) return;
    setStopStatus('pending');
    setErrorMsg('');
    try {
      await stopInstagramRun(runId);
    } catch (err) {
      if (runIdRef.current !== runId) return;
      setErrorMsg(messageOf(err, 'Gagal menghentikan run.'));
      setStopStatus('failed');
    }
  }, []);

  const finishSearch = useCallback(async () => {
    const runId = runIdRef.current;
    if (runId === null) return;
    setFinishSearchState({ status: 'pending' });
    try {
      await finishInstagramSearch(runId);
    } catch (err) {
      if (runIdRef.current !== runId) return;
      setFinishSearchState({
        status: 'failed',
        message: messageOf(err, 'Gagal mengakhiri pencarian.'),
      });
    }
  }, []);

  const retry = useCallback(() => {
    const runId = runIdRef.current;
    setErrorMsg('');
    setStopStatus('idle');
    setFinishSearchState({ status: 'idle' });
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
    pausedRef.current = false;
    runIdRef.current = null;
    setStatus('idle');
    setDetail(null);
    setErrorMsg('');
    setStartError('');
    setStopStatus('idle');
    setFinishSearchState({ status: 'idle' });
  }, [clearWatch]);

  const clearStartError = useCallback(() => setStartError(''), []);

  useEffect(() => {
    if (!enabled) {
      if (watchRef.current !== null) {
        clearWatch();
        pausedRef.current = true;
      }
      return;
    }
    if (pausedRef.current && runIdRef.current !== null) {
      watch(runIdRef.current);
      return;
    }
    const ac = new AbortController();
    fetchInstagramRuns(ac.signal)
      .then((runs) => {
        if (ac.signal.aborted || watchRef.current !== null || startRef.current !== null) return;
        const active =
          runs.find((r) => r.status === 'running') ?? runs.find((r) => r.status === 'queued');
        if (active) monitor(active.id);
      })
      .catch(() => {});
    return () => ac.abort();
  }, [enabled, clearWatch, monitor, watch]);

  useEffect(() => () => {
    startRef.current?.abort();
    clearWatch();
  }, [clearWatch]);

  return {
    status, detail, errorMsg, starting, startError, stopStatus, finishSearchState,
    start, stop, finishSearch, retry, dismiss, monitor, clearStartError,
  };
}
