import type {
  EnginePlatform,
  HashtagSummary,
  HealthResponse,
  IGHashtagHistory,
  IGHashtagOverview,
  IGHistoryRun,
  IGRun,
  IGRunDetail,
  IGTotal,
  IGTotalReel,
  Platform,
  RateLimitsResponse,
  RateLimitStatus,
  TikTokFetchResponse,
  TrackedHashtag,
} from '../types';

const API_BASE = import.meta.env.VITE_API_BASE ?? '';

export class ApiError extends Error {
  status: number;
  rateLimit?: RateLimitStatus;

  constructor(message: string, status: number, rateLimit?: RateLimitStatus) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.rateLimit = rateLimit;
  }
}

async function requestJSON<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${API_BASE}${path}`, init);
  const text = await res.text();
  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      throw new ApiError(`Respons server tidak valid (${res.status})`, res.status);
    }
  }
  if (!res.ok) {
    const obj = typeof parsed === 'object' && parsed !== null ? (parsed as Record<string, unknown>) : null;
    const errMsg = obj && 'error' in obj ? String(obj.error) : `HTTP ${res.status}`;
    const rl = obj && 'rateLimit' in obj ? (obj.rateLimit as RateLimitStatus) : undefined;
    throw new ApiError(errMsg, res.status, rl);
  }
  return parsed as T;
}

export function fetchHealth(signal?: AbortSignal): Promise<HealthResponse> {
  return requestJSON<HealthResponse>('/api/health', { signal });
}

export function fetchRateLimits(signal?: AbortSignal): Promise<RateLimitsResponse> {
  return requestJSON<RateLimitsResponse>('/api/rate-limits', { signal });
}

export async function fetchTrackedHashtags(
  platform: Platform,
  signal?: AbortSignal,
): Promise<TrackedHashtag[]> {
  const data = await requestJSON<{ hashtags: TrackedHashtag[] }>(
    `/api/hashtags?platform=${encodeURIComponent(platform)}`,
    { signal },
  );
  return data.hashtags;
}

export function fetchHashtagSummary(
  tag: string,
  platform: Platform,
  signal?: AbortSignal,
): Promise<HashtagSummary> {
  return requestJSON<HashtagSummary>(
    `/api/hashtags/${encodeURIComponent(tag)}/summary?platform=${encodeURIComponent(platform)}`,
    { signal },
  );
}

export function fetchTikTokHashtag(hashtag: string, force = false): Promise<TikTokFetchResponse> {
  return requestJSON<TikTokFetchResponse>('/api/tiktok/fetch', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(force ? { hashtag, force: true } : { hashtag }),
  });
}

export function getExportUrl(tag: string, format: 'csv' | 'xlsx' | 'json', platform: Platform): string {
  const sp = new URLSearchParams({ format, platform });
  return `${API_BASE}/api/hashtags/${encodeURIComponent(tag)}/export?${sp.toString()}`;
}

// Runs of our own engine. Instagram and Facebook share the routes under
// /api/<platform>/ and the shapes below; Facebook's own fields are mapped onto them.

interface FBTotalReelPayload {
  videoId: string;
  permalink: string;
  ownerId: string;
  ownerName: string;
  caption: string;
  postedAt: string;
  views: number | null;
  viewsLabel: string | null;
  countedAt: string | null;
  status: string;
  checkedAt: string;
  new: boolean;
  seenThisRun: boolean;
}

type EngineTotalPayload = Omit<IGTotal, 'reels'> & { reels: Array<IGTotalReel | FBTotalReelPayload> };
type EngineRunPayload = Omit<IGRun, 'ownersSkipped'> & { ownersSkipped?: number };

function engineRun<T extends EngineRunPayload>(run: T): T & IGRun {
  return { ...run, ownersSkipped: run.ownersSkipped ?? 0 };
}

function engineTotal(total: EngineTotalPayload | null): IGTotal | null {
  if (!total) return null;
  return {
    ...total,
    reels: total.reels.map((reel) =>
      'videoId' in reel
        ? {
            code: reel.videoId,
            permalink: reel.permalink,
            ownerUsername: reel.ownerName,
            caption: reel.caption,
            takenAt: reel.postedAt,
            views: reel.views,
            viewsLabel: reel.viewsLabel,
            countedAt: reel.countedAt,
            status: reel.status,
            checkedAt: reel.checkedAt,
            new: reel.new,
            seenThisRun: reel.seenThisRun,
          }
        : reel,
    ),
  };
}

const enginePath = (platform: EnginePlatform) => `/api/${platform}`;

export function startEngineRun(platform: EnginePlatform, hashtag: string, signal?: AbortSignal): Promise<{ id: number }> {
  return requestJSON<{ id: number }>(`${enginePath(platform)}/runs`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ hashtag }),
    signal,
  });
}

export async function fetchEngineRuns(platform: EnginePlatform, signal?: AbortSignal): Promise<IGRun[]> {
  const data = await requestJSON<{ runs: EngineRunPayload[] }>(`${enginePath(platform)}/runs`, { signal });
  return data.runs.map(engineRun);
}

export async function fetchEngineRun(platform: EnginePlatform, runId: number, signal?: AbortSignal): Promise<IGRunDetail> {
  const data = await requestJSON<Omit<IGRunDetail, 'run' | 'total' | 'activeOwners'> & {
    run: EngineRunPayload;
    total: EngineTotalPayload | null;
    activeOwners?: IGRunDetail['activeOwners'];
  }>(`${enginePath(platform)}/runs/${runId}`, { signal });
  return { ...data, run: engineRun(data.run), total: engineTotal(data.total), activeOwners: data.activeOwners ?? [] };
}

export function stopEngineRun(platform: EnginePlatform, runId: number): Promise<{ id: number }> {
  return requestJSON<{ id: number }>(`${enginePath(platform)}/runs/${runId}/stop`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: '{}',
  });
}

export function finishEngineSearch(platform: EnginePlatform, runId: number): Promise<{ id: number }> {
  return requestJSON<{ id: number }>(`${enginePath(platform)}/runs/${runId}/finish-search`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: '{}',
  });
}

export async function fetchEngineHashtag(
  platform: EnginePlatform,
  tag: string,
  signal?: AbortSignal,
): Promise<IGHashtagOverview> {
  const data = await requestJSON<{
    hashtag: string;
    total: EngineTotalPayload | null;
    lastRun: EngineRunPayload | null;
    activeRun: EngineRunPayload | null;
  }>(`${enginePath(platform)}/hashtags/${encodeURIComponent(tag)}`, { signal });
  return {
    hashtag: data.hashtag,
    total: engineTotal(data.total),
    lastRun: data.lastRun && engineRun(data.lastRun),
    activeRun: data.activeRun && engineRun(data.activeRun),
  };
}

export async function fetchEngineHistory(
  platform: EnginePlatform,
  tag: string,
  signal?: AbortSignal,
): Promise<IGHashtagHistory> {
  const data = await requestJSON<{ hashtag: string; runs: Array<Omit<IGHistoryRun, 'ownersSkipped'> & { ownersSkipped?: number }> }>(
    `${enginePath(platform)}/hashtags/${encodeURIComponent(tag)}/history`,
    { signal },
  );
  return { hashtag: data.hashtag, runs: data.runs.map(engineRun) };
}
