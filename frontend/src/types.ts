export type Platform = 'instagram' | 'facebook' | 'tiktok';

/** Platforms counted by our own engine (runs, owners, Reels tabs), not by Apify. */
export type EnginePlatform = 'instagram' | 'facebook';
export type RunMode = 'live' | 'mock' | 'direct';
export type RunStatus = 'running' | 'completed' | 'partial' | 'failed';

export interface RateLimitStatus {
  platform: Platform;
  unlimited?: boolean;
  limit: number;
  remaining: number;
  used: number;
  windowSeconds: number;
  resetAt?: string;
  fullResetAt?: string;
  cooldownUntil?: string;
  retryAfterSeconds: number;
  upstreamBlocked?: boolean;
  note?: string;
}

export interface RateLimitsResponse {
  serverTime: string;
  limits: Record<Platform, RateLimitStatus>;
}

export interface HealthResponse {
  status: string;
  enabledPlatforms?: Platform[];
  metricFocus: string;
  databaseEngine: string;
  serverTime?: string;
  rateLimits?: Record<Platform, RateLimitStatus>;
}

export interface RunRecord {
  id: number;
  hashtag: string;
  platforms: Platform[];
  limitPerPlatform: number;
  mode: RunMode;
  status: RunStatus;
  rawItemsCount: number;
  videoItemsCount: number;
  skippedNonVideoCount: number;
  missingViewsCount: number;
  totalViewsSnapshot: number;
  errorMessage?: string;
  startedAt: string;
  finishedAt?: string;
}

export interface PlatformBreakdown {
  platform: Platform;
  totalViews: number;
  totalVideos: number;
  videosWithViews: number;
  videosMissingViews: number;
}

export interface HashtagSummary {
  hashtag: string;
  grandTotalViews: number;
  totalVideos: number;
  videosWithViews: number;
  videosMissingViews: number;
  deltaViews: number | null;
  deltaVideos: number | null;
  previousRunId?: number | null;
  lastUpdatedAt: string;
  platforms: Record<Platform, PlatformBreakdown>;
  runHistory: RunRecord[];
  disclaimer: string;
  isAggregateOnly?: boolean;
}

export interface TikTokFetchResponse {
  hashtag: string;
  summary: HashtagSummary;
  rateLimit?: RateLimitStatus;
  cached?: boolean;
  cacheExpiresAt?: string;
}

export interface TrackedHashtag {
  hashtag: string;
  grandTotalViews: number;
  totalVideos: number;
  videosMissingViews: number;
  instagramViews: number;
  facebookViews: number;
  tiktokViews: number;
  lastRunAt: string;
  lastRunStatus: string;
  lastRunMode: string;
}

export type IGRunStatus = 'queued' | 'running' | 'succeeded' | 'stopped' | 'failed';

export type IGStopReason =
  | 'login_required'
  | 'checkpoint'
  | 'login_failed'
  | 'two_factor_required'
  | 'rate_limited'
  | 'unrecognized_response'
  | 'limit_reached'
  | 'unreachable'
  | 'server_error'
  | 'cancelled'
  | 'cooldown';

export interface IGRun {
  id: number;
  hashtag: string;
  status: IGRunStatus;
  stopReason: IGStopReason | null;
  errorMessage: string | null;
  step: 'search' | 'owners' | null;
  ownersDone: number;
  ownersTotal: number;
  ownersSkipped: number;
  reelsFound: number;
  reelsRead: number;
  searchPages: number;
  requestsSent: number;
  queuePosition: number | null;
  currentOwner: string | null;
  page: number;
  unlimited: boolean;
  stopRequested: boolean;
  createdAt: string;
  startedAt: string | null;
  searchedAt: string | null;
  progressAt: string | null;
  finishedAt: string | null;
}

export interface IGRunEvent {
  at: string;
  kind: 'checking' | 'done' | 'skipped_private';
  owner: string;
  reels: number;
}

export interface IGRunGathered {
  views: number;
  counted: number;
  new: number;
  refreshed: number;
  leftOut: Record<string, number>;
}

export interface IGTotalReel {
  code: string;
  permalink: string;
  ownerUsername: string;
  caption: string;
  takenAt: string;
  views: number | null;
  /** Facebook only: the rounded label Facebook showed ("229K"). */
  viewsLabel?: string | null;
  countedAt: string | null;
  status: string;
  checkedAt: string;
  new: boolean;
  seenThisRun: boolean;
}

export interface IGTotal {
  hashtag: string;
  at: string;
  totalViews: number;
  /** Facebook: every count is rounded by Facebook, so the total is shown with "≈". */
  rounded?: boolean;
  counted: number;
  stale: number;
  leftOut: Record<string, number>;
  reels: IGTotalReel[];
}

export interface IGActiveOwner {
  owner: string;
  page: number;
}

export interface IGRunDetail {
  run: IGRun;
  gathered: IGRunGathered | null;
  total: IGTotal | null;
  events: IGRunEvent[];
  activeOwners: IGActiveOwner[];
}

export interface IGHashtagOverview {
  hashtag: string;
  total: IGTotal | null;
  lastRun: IGRun | null;
  activeRun: IGRun | null;
}

export interface IGHistoryRun extends IGRun {
  found: number;
  new: number;
  refreshed: number;
  counted: number;
  viewsRead: number;
  totalAfter: number | null;
  reelsAfter: number;
  gain: number | null;
}

export interface IGHashtagHistory {
  hashtag: string;
  runs: IGHistoryRun[];
}
