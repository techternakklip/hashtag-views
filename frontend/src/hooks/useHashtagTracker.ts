import { useCallback, useEffect, useRef, useState } from 'react';
import {
  ApiError,
  fetchHashtagSummary,
  fetchHealth,
  fetchRateLimits,
  fetchTikTokHashtag,
  fetchTrackedHashtags,
} from '../api/client';
import { isEnginePlatform } from '../utils/engine';
import { formatPlatformLabel } from '../utils/format';
import type {
  EnginePlatform,
  HashtagSummary,
  HealthResponse,
  Platform,
  RateLimitStatus,
  TrackedHashtag,
} from '../types';

const PLATFORM_FADE_OUT_MS = 270;

function sleepWithSignal(ms: number, signal: AbortSignal): Promise<void> {
  if (ms <= 0) return Promise.resolve();
  return new Promise((resolve) => {
    if (signal.aborted) {
      resolve();
      return;
    }
    const timer = window.setTimeout(() => {
      signal.removeEventListener('abort', onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      window.clearTimeout(timer);
      resolve();
    };
    signal.addEventListener('abort', onAbort, { once: true });
  });
}

function prefersReducedMotion(): boolean {
  return (
    typeof window !== 'undefined' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  );
}

export function useHashtagTracker() {
  const [enabledPlatforms, setEnabledPlatforms] = useState<Platform[]>([
    'instagram',
    'facebook',
    'tiktok',
  ]);
  const [isBootstrapping, setIsBootstrapping] = useState(true);
  const [activePlatform, setActivePlatform] = useState<Platform>('instagram');
  const [displayedPlatform, setDisplayedPlatform] = useState<Platform>('instagram');
  const [isPlatformFading, setIsPlatformFading] = useState(false);
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [trackedTags, setTrackedTags] = useState<TrackedHashtag[]>([]);
  const [selectedTag, setSelectedTag] = useState('');
  const [summary, setSummary] = useState<HashtagSummary | null>(null);


  const [isSubmitting, setIsSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [rateLimits, setRateLimits] = useState<Partial<Record<Platform, RateLimitStatus>>>({});
  const [nowMs, setNowMs] = useState(() => Date.now());

  const skipNextSummaryFetchRef = useRef<string | null>(null);
  const selectedTagRef = useRef(selectedTag);
  selectedTagRef.current = selectedTag;
  const expiredSyncKeyRef = useRef('');
  const switchAbortRef = useRef<AbortController | null>(null);
  const instagramTagsAbortRef = useRef<AbortController | null>(null);
  const switchSeqRef = useRef(0);
  const activePlatformRef = useRef(activePlatform);

  const refreshRateLimits = useCallback(async (signal?: AbortSignal) => {
    const res = await fetchRateLimits(signal);
    setRateLimits(res.limits);
    setNowMs(Date.now());
  }, []);

  const loadTrackedList = useCallback(
    async (platform: Platform, preferredTag?: string, signal?: AbortSignal) => {
      const tags = await fetchTrackedHashtags(platform, signal);
      if (signal?.aborted || activePlatformRef.current !== platform) return;
      setTrackedTags(tags);
      setSelectedTag((prev) => {
        if (preferredTag && tags.some((t) => t.hashtag === preferredTag)) {
          return preferredTag;
        }
        if (prev && tags.some((t) => t.hashtag === prev)) {
          return prev;
        }
        return tags.length > 0 ? tags[0].hashtag : '';
      });
    },
    [],
  );

  const refreshEngineTags = useCallback(async (platform: EnginePlatform) => {
    instagramTagsAbortRef.current?.abort();
    const controller = new AbortController();
    instagramTagsAbortRef.current = controller;
    try {
      const tags = await fetchTrackedHashtags(platform, controller.signal);
      if (!controller.signal.aborted && activePlatformRef.current === platform) setTrackedTags(tags);
    } catch (err) {
      if (!controller.signal.aborted) {
        setErrorMsg(err instanceof Error ? err.message : `Gagal memuat daftar hashtag ${formatPlatformLabel(platform)}`);
      }
    }
  }, []);

  useEffect(() => {
    const ac = new AbortController();
    fetchHealth(ac.signal)
      .then((h) => {
        const enabled: Platform[] =
          h.enabledPlatforms && h.enabledPlatforms.length > 0
            ? h.enabledPlatforms
            : ['instagram', 'facebook', 'tiktok'];
        setHealth(h);
        setEnabledPlatforms(enabled);
        activePlatformRef.current = enabled[0];
        setActivePlatform(enabled[0]);
        setDisplayedPlatform(enabled[0]);
        if (h.rateLimits) {
          setRateLimits(h.rateLimits);
          setNowMs(Date.now());
        }
        return loadTrackedList(enabled[0], undefined, ac.signal);
      })
      .catch((err: unknown) => {
        if ((err as { name?: string })?.name === 'AbortError') return;
        setErrorMsg(err instanceof Error ? err.message : 'Gagal terhubung ke server');
      })
      .finally(() => {
        if (!ac.signal.aborted) {
          setIsBootstrapping(false);
        }
      });
    return () => ac.abort();
  }, [loadTrackedList]);

  const activeRateLimit = rateLimits[displayedPlatform];
  const cooldownUntilMs = activeRateLimit?.cooldownUntil
    ? Date.parse(activeRateLimit.cooldownUntil)
    : 0;
  const resetAtMs = activeRateLimit?.resetAt ? Date.parse(activeRateLimit.resetAt) : 0;
  const hasActiveCountdown = cooldownUntilMs > nowMs || resetAtMs > nowMs;

  useEffect(() => {
    if (!hasActiveCountdown) return;
    const id = window.setInterval(() => setNowMs(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [hasActiveCountdown]);

  useEffect(() => {
    const targetMs = cooldownUntilMs > 0 ? cooldownUntilMs : resetAtMs;
    if (!targetMs || targetMs > nowMs) return;
    const key = `${displayedPlatform}:${targetMs}`;
    if (expiredSyncKeyRef.current === key) return;

    const ac = new AbortController();
    let retryTimer: number | null = null;
    let attempts = 0;

    const syncAfterExpiry = () => {
      attempts += 1;
      refreshRateLimits(ac.signal)
        .then(() => {
          if (!ac.signal.aborted) {
            expiredSyncKeyRef.current = key;
          }
        })
        .catch((err: unknown) => {
          if (ac.signal.aborted || (err as { name?: string })?.name === 'AbortError') return;
          if (attempts < 3) {
            retryTimer = window.setTimeout(syncAfterExpiry, attempts * 1500);
            return;
          }
          expiredSyncKeyRef.current = key;
          setErrorMsg(err instanceof Error ? err.message : 'Gagal memperbarui status kuota');
        });
    };

    syncAfterExpiry();
    return () => {
      ac.abort();
      if (retryTimer !== null) {
        window.clearTimeout(retryTimer);
      }
    };
  }, [displayedPlatform, cooldownUntilMs, resetAtMs, nowMs, refreshRateLimits]);

  useEffect(() => {
    if (!selectedTag || isEnginePlatform(displayedPlatform)) {
      setSummary(null);
      return;
    }
    const cacheKey = `${displayedPlatform}:${selectedTag}`;
    if (skipNextSummaryFetchRef.current === cacheKey) {
      skipNextSummaryFetchRef.current = null;
      return;
    }
    const ac = new AbortController();
    fetchHashtagSummary(selectedTag, displayedPlatform, ac.signal)
      .then(setSummary)
      .catch((err: unknown) => {
        if ((err as { name?: string })?.name === 'AbortError') return;
        setErrorMsg(err instanceof Error ? err.message : 'Gagal memuat ringkasan views');
      });
    return () => ac.abort();
  }, [selectedTag, displayedPlatform]);

  useEffect(() => {
    return () => {
      switchAbortRef.current?.abort();
      instagramTagsAbortRef.current?.abort();
    };
  }, []);

  const fetchTikTok = useCallback(async (hashtag: string, force = false) => {
    setErrorMsg('');
    setIsSubmitting(true);
    try {
      const res = await fetchTikTokHashtag(hashtag, force);
      if (res.rateLimit) {
        setRateLimits((prev) => ({ ...prev, tiktok: res.rateLimit! }));
        setNowMs(Date.now());
      }
      if (activePlatformRef.current !== 'tiktok') return;
      if (selectedTagRef.current !== res.hashtag) {
        skipNextSummaryFetchRef.current = `tiktok:${res.hashtag}`;
      }
      setDisplayedPlatform('tiktok');
      setIsPlatformFading(false);
      setSummary(res.summary);
      setSelectedTag(res.hashtag);
      const tags = await fetchTrackedHashtags('tiktok');
      if (activePlatformRef.current === 'tiktok') setTrackedTags(tags);
    } catch (err) {
      if (err instanceof ApiError && err.rateLimit) {
        setRateLimits((prev) => ({ ...prev, tiktok: err.rateLimit! }));
        setNowMs(Date.now());
      }
      if (activePlatformRef.current === 'tiktok') {
        setErrorMsg(err instanceof Error ? err.message : 'Gagal mengambil data TikTok');
      }
    } finally {
      setIsSubmitting(false);
    }
  }, []);

  const selectPlatform = useCallback(
    (platform: Platform) => {
      if (platform === activePlatform || !enabledPlatforms.includes(platform)) return;

      switchAbortRef.current?.abort();
      instagramTagsAbortRef.current?.abort();
      const ac = new AbortController();
      switchAbortRef.current = ac;
      const seq = ++switchSeqRef.current;

      skipNextSummaryFetchRef.current = null;
      setNowMs(Date.now());
      setErrorMsg('');
      activePlatformRef.current = platform;
      setActivePlatform(platform);
      setIsPlatformFading(true);

      const fadeWait = sleepWithSignal(prefersReducedMotion() ? 0 : PLATFORM_FADE_OUT_MS, ac.signal);

      const loadTarget = async () => {
        const tags = await fetchTrackedHashtags(platform, ac.signal);
        const nextTag = tags.length > 0 ? tags[0].hashtag : '';
        if (!nextTag || isEnginePlatform(platform)) {
          return { tags, nextTag, nextSummary: null as HashtagSummary | null };
        }
        const nextSummary = await fetchHashtagSummary(nextTag, platform, ac.signal);
        return { tags, nextTag, nextSummary };
      };

      void Promise.all([fadeWait, loadTarget()])
        .then(([, data]) => {
          if (ac.signal.aborted || seq !== switchSeqRef.current) return;
          if (data.nextTag && !isEnginePlatform(platform)) {
            skipNextSummaryFetchRef.current = `${platform}:${data.nextTag}`;
          }
          setDisplayedPlatform(platform);
          setTrackedTags(data.tags);
          setSelectedTag(data.nextTag);
          setSummary(data.nextSummary);

          window.requestAnimationFrame(() => {
            window.requestAnimationFrame(() => {
              if (seq === switchSeqRef.current) {
                setIsPlatformFading(false);
              }
            });
          });
        })
        .catch((err: unknown) => {
          if (ac.signal.aborted || seq !== switchSeqRef.current) return;
          if ((err as { name?: string })?.name === 'AbortError') return;
          setDisplayedPlatform(platform);
          setTrackedTags([]);
          setSelectedTag('');
          setSummary(null);
          setIsPlatformFading(false);
          setErrorMsg(err instanceof Error ? err.message : 'Gagal memuat data platform');
        });
    },
    [activePlatform, enabledPlatforms],
  );

  const selectTag = useCallback((tag: string) => {
    skipNextSummaryFetchRef.current = null;
    setErrorMsg('');
    setSelectedTag(tag);
  }, []);

  const clearError = useCallback(() => setErrorMsg(''), []);

  const cooldownSeconds =
    cooldownUntilMs > nowMs ? Math.ceil((cooldownUntilMs - nowMs) / 1000) : 0;
  const resetSeconds = resetAtMs > nowMs ? Math.ceil((resetAtMs - nowMs) / 1000) : 0;

  return {
    enabledPlatforms,
    isBootstrapping,
    activePlatform,
    displayedPlatform,
    isPlatformFading,
    selectPlatform,
    health,
    trackedTags,
    selectedTag,
    summary,
    isSubmitting,
    errorMsg,
    activeRateLimit,
    cooldownSeconds,
    resetSeconds,
    fetchTikTok,
    selectTag,
    refreshEngineTags,
    clearError,
  };
}
