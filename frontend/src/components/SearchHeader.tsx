import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { Clock, Loader2, Search } from 'lucide-react';
import type { Platform, RateLimitStatus, TrackedHashtag } from '../types';
import { isEnginePlatform } from '../utils/engine';
import { formatCompact, formatDurationClock, formatPlatformLabel } from '../utils/format';
import { PlatformIcon } from './PlatformIcon';
import { RateLimitBar } from './RateLimitBar';
import { SegmentedControl, type SegmentOption } from './SegmentedControl';

export type ViewMode = 'simple' | 'detailed';

interface SearchHeaderProps {
  enabledPlatforms: Platform[];
  activePlatform: Platform;
  displayedPlatform: Platform;
  isPlatformFading: boolean;
  viewMode: ViewMode;
  showViewMode: boolean;
  isSubmitting: boolean;
  selectedTag: string;
  trackedTags: TrackedHashtag[];
  rateLimit?: RateLimitStatus;
  cooldownSeconds: number;
  resetSeconds: number;
  onSelectPlatform: (platform: Platform) => void;
  onChangeViewMode: (mode: ViewMode) => void;
  onSelectTag: (tag: string) => void;
  onStartEngine: (hashtag: string) => void;
  onFetchTikTok: (hashtag: string, force?: boolean) => void;
}

function betaLabel(platform: 'instagram' | 'facebook', name: string) {
  return (
    <>
      <span aria-hidden="true" className="hidden shrink-0 min-[440px]:inline-flex">
        <PlatformIcon platform={platform} className="h-4 w-4" />
      </span>
      <span className="inline-flex items-center gap-1">
        {name}
        <span className="rounded-full bg-amber-100 px-1.5 py-0.5 text-[9px] font-semibold leading-none text-amber-900">
          Beta
        </span>
      </span>
    </>
  );
}
const ENGINE_HASHTAG = /^[\p{L}\p{M}\p{N}_]{1,100}$/u;

const PLATFORM_OPTIONS: SegmentOption<Platform>[] = [
  { value: 'instagram', label: betaLabel('instagram', 'Instagram') },
  { value: 'facebook', label: betaLabel('facebook', 'Facebook') },
  {
    value: 'tiktok',
    label: (
      <>
        <PlatformIcon platform="tiktok" className="h-4 w-4 shrink-0" />
        TikTok
      </>
    ),
  },
];

const VIEW_MODE_OPTIONS: SegmentOption<ViewMode>[] = [
  { value: 'simple', label: 'Ringkas' },
  { value: 'detailed', label: 'Lengkap' },
];

export function SearchHeader({
  enabledPlatforms,
  activePlatform,
  displayedPlatform,
  isPlatformFading,
  viewMode,
  showViewMode,
  isSubmitting,
  selectedTag,
  trackedTags,
  rateLimit,
  cooldownSeconds,
  resetSeconds,
  onSelectPlatform,
  onChangeViewMode,
  onSelectTag,
  onStartEngine,
  onFetchTikTok,
}: SearchHeaderProps) {
  const [hashtag, setHashtag] = useState(selectedTag || '');
  const [localError, setLocalError] = useState('');
  const railRef = useRef<HTMLDivElement | null>(null);
  const [railFade, setRailFade] = useState({ left: false, right: false });

  const updateRailFade = useCallback(() => {
    const el = railRef.current;
    if (!el) {
      setRailFade((prev) => (prev.left || prev.right ? { left: false, right: false } : prev));
      return;
    }
    const left = el.scrollLeft > 2;
    const right = el.scrollLeft + el.clientWidth < el.scrollWidth - 2;
    setRailFade((prev) => (prev.left === left && prev.right === right ? prev : { left, right }));
  }, []);

  useEffect(() => {
    const frame = requestAnimationFrame(updateRailFade);
    const el = railRef.current;
    if (!el || typeof ResizeObserver === 'undefined') {
      return () => cancelAnimationFrame(frame);
    }
    const observer = new ResizeObserver(() => updateRailFade());
    observer.observe(el);
    return () => {
      cancelAnimationFrame(frame);
      observer.disconnect();
    };
  }, [trackedTags, displayedPlatform, viewMode, updateRailFade]);

  useEffect(() => {
    setLocalError('');
  }, [activePlatform]);

  useEffect(() => {
    setHashtag(selectedTag || '');
  }, [selectedTag, displayedPlatform]);

  const platformLabel = formatPlatformLabel(displayedPlatform);
  const isDetailed = viewMode === 'detailed';

  const showsRateLimit = !isEnginePlatform(displayedPlatform);
  const isCoolingDown = !isEnginePlatform(activePlatform) && cooldownSeconds > 0;
  const submitDisabled = isSubmitting || isCoolingDown ||
    (activePlatform !== displayedPlatform &&
      (isEnginePlatform(activePlatform) || isEnginePlatform(displayedPlatform)));
  const visiblePlatformOptions = useMemo(() => {
    const byValue = new Map(PLATFORM_OPTIONS.map((opt) => [opt.value, opt]));
    return enabledPlatforms
      .map((p) => byValue.get(p))
      .filter((opt): opt is SegmentOption<Platform> => Boolean(opt));
  }, [enabledPlatforms]);
  const railMaskCls =
    railFade.left && railFade.right
      ? 'history-mask-both'
      : railFade.left
        ? 'history-mask-left'
        : railFade.right
          ? 'history-mask-right'
          : '';
  const fadeStageCls = `platform-fade-stage ${
    isPlatformFading ? 'platform-fade-out' : 'platform-fade-in'
  }`;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (submitDisabled) return;
    setLocalError('');
    const cleaned = hashtag.trim().replace(/^#+/, '').replace(/\s+/g, '');
    if (!cleaned) {
      setLocalError('Ketik hashtag terlebih dahulu.');
      return;
    }

    if (isEnginePlatform(activePlatform)) {
      if (!ENGINE_HASHTAG.test(cleaned)) {
        setLocalError(`Hashtag ${formatPlatformLabel(activePlatform)} hanya boleh berisi huruf, angka, dan _ (maksimal 100 karakter).`);
        return;
      }
      onStartEngine(cleaned);
      return;
    }

    onFetchTikTok(cleaned, false);
  };

  return (
    <div className="relative z-20 space-y-5">
      {(visiblePlatformOptions.length > 1 || showViewMode) && (
      <div
        className={`flex flex-wrap items-center gap-3 ${
          visiblePlatformOptions.length > 1
            ? 'justify-between'
            : isDetailed
              ? 'justify-end'
              : 'justify-center'
        }`}
      >
        {visiblePlatformOptions.length > 1 && (
          <SegmentedControl
            role="tablist"
            ariaLabel="Pilih platform"
            value={activePlatform}
            options={visiblePlatformOptions}
            onChange={onSelectPlatform}
            size="md"
          />
        )}

        {showViewMode && (
          <SegmentedControl
            ariaLabel="Mode tampilan"
            value={viewMode}
            options={VIEW_MODE_OPTIONS}
            onChange={onChangeViewMode}
            size="sm"
          />
        )}
      </div>
      )}

      <div className={isDetailed ? 'text-left' : 'text-center'}>
        <h1 className="text-xl font-semibold tracking-[-0.02em] text-zinc-950">
          Cek Total Views Hashtag
        </h1>
      </div>

      <form onSubmit={handleSubmit}>
        <div className="relative z-30 flex flex-col gap-2 sm:flex-row">
          <div className="relative flex-1">
            <label htmlFor="hashtag-input" className="sr-only">
              Ketik hashtag {platformLabel}
            </label>
            <span className="pointer-events-none absolute inset-y-0 left-4 z-10 flex items-center text-base font-medium text-zinc-400">
              #
            </span>
            <input
              id="hashtag-input"
              type="text"
              autoComplete="off"
              spellCheck={false}
              value={hashtag}
              onChange={(e) => setHashtag(e.target.value)}
              placeholder={`Masukkan hashtag ${platformLabel} (contoh: kuliner, skincare)`}
              className="glass-surface h-11 w-full rounded-full pl-9 pr-5 text-sm text-zinc-950 placeholder-zinc-400 transition-all duration-200 focus:border-[#007AFF]/45 focus:bg-white/75 focus:outline-none focus:ring-2 focus:ring-[#007AFF]/18"
            />
          </div>

          <div className="flex items-center gap-2">
            <button
              type="submit"
              disabled={submitDisabled}
              className="glass-button-primary inline-flex h-11 flex-1 items-center justify-center gap-2 rounded-full px-6 text-sm font-medium text-white transition-all duration-200 active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-55 sm:flex-none"
            >
              {isSubmitting ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  Mencari...
                </>
              ) : isCoolingDown ? (
                <>
                  <Clock className="h-4 w-4" />
                  <span className="tabular-nums">Tunggu {formatDurationClock(cooldownSeconds)}</span>
                </>
              ) : (
                <>
                  <Search className="h-4 w-4" />
                  Cek Views
                </>
              )}
            </button>
          </div>
        </div>

        <div className={fadeStageCls}>
          <RateLimitBar
            platform={displayedPlatform}
            status={showsRateLimit ? rateLimit : undefined}
            isSimulated={false}
            isDetailed={isDetailed}
            cooldownSec={cooldownSeconds}
            resetSec={resetSeconds}
          />
        </div>

        {localError && (
          <p className="animate-panel-in mt-2 text-xs font-medium text-rose-600">{localError}</p>
        )}
      </form>

      {trackedTags.length > 0 && (
        <div
          className={`flex w-full items-center gap-2 ${
            isDetailed ? 'justify-start' : 'justify-center'
          } ${fadeStageCls}`}
        >
          <span className="shrink-0 whitespace-nowrap text-xs text-zinc-500">
            Riwayat {platformLabel}:
          </span>
          <div
            ref={railRef}
            onScroll={updateRailFade}
            className={`no-scrollbar -my-2 flex min-w-0 flex-nowrap items-center gap-1.5 overflow-x-auto px-0.5 py-2 ${railMaskCls}`}
          >
            {trackedTags.map((item) => {
              const active = item.hashtag === selectedTag;
              return (
                <button
                  key={item.hashtag}
                  type="button"
                  onClick={() => onSelectTag(item.hashtag)}
                  className={`inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full px-3 py-1 text-xs transition-all duration-200 active:scale-[0.97] ${
                    active
                      ? 'glass-chip-active font-medium text-white'
                      : 'glass-surface text-zinc-700 hover:bg-white/75 hover:text-zinc-950'
                  }`}
                >
                  <span>#{item.hashtag}</span>
                  {isDetailed && (
                    <span className={`tabular-nums ${active ? 'text-white/80' : 'text-zinc-500'}`}>
                      {formatCompact(item.grandTotalViews)}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}
