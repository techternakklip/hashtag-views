import { useEffect, useMemo, useState } from 'react';
import { ChevronLeft, ChevronRight, ExternalLink } from 'lucide-react';
import type { EnginePlatform, IGTotalReel } from '../../types';
import { ownerText, viewsText } from '../../utils/engine';
import { formatDateTime, formatNumber } from '../../utils/format';
import { leftOutLabel, reelStatusText } from '../../utils/instagramText';

export const REELS_PER_PAGE = 25;

const REEL_HOSTS: Record<EnginePlatform, string> = {
  instagram: 'www.instagram.com',
  facebook: 'www.facebook.com',
};

function safeReelUrl(permalink: string, platform: EnginePlatform): string | null {
  try {
    const url = new URL(permalink);
    return url.protocol === 'https:' && url.hostname === REEL_HOSTS[platform] ? url.href : null;
  } catch {
    return null;
  }
}

const pageButtonCls =
  'glass-button-muted inline-flex items-center gap-1 rounded-full px-3 py-1.5 disabled:cursor-not-allowed disabled:opacity-40';

export function InstagramReels({
  reels,
  detailed,
  platform = 'instagram',
  rounded = false,
}: {
  reels: IGTotalReel[];
  detailed: boolean;
  platform?: EnginePlatform;
  rounded?: boolean;
}) {
  const statusLabel = (status: string) => (status === 'counted' ? 'Terbaca' : leftOutLabel(status, platform));
  const [filter, setFilter] = useState('');
  const [page, setPage] = useState(1);
  const [open, setOpen] = useState(detailed);
  useEffect(() => setOpen(detailed), [detailed]);
  const counts = useMemo(() => {
    const byStatus = new Map<string, number>();
    for (const reel of reels) byStatus.set(reel.status, (byStatus.get(reel.status) ?? 0) + 1);
    return byStatus;
  }, [reels]);
  const activeFilter = counts.has(filter) ? filter : '';
  const filtered = useMemo(
    () => (activeFilter ? reels.filter((reel) => reel.status === activeFilter) : reels),
    [reels, activeFilter],
  );
  const pages = Math.max(1, Math.ceil(filtered.length / REELS_PER_PAGE));
  const current = Math.min(page, pages);
  const first = (current - 1) * REELS_PER_PAGE;
  const visible = filtered.slice(first, first + REELS_PER_PAGE);

  return (
    <details
      open={open}
      onToggle={(e) => setOpen(e.currentTarget.open)}
      className="glass-card overflow-hidden rounded-[28px]"
    >
      <summary className="cursor-pointer px-6 py-4 text-sm font-medium">
        Daftar Reels <span className="ml-1 tabular-nums text-xs text-zinc-500">{formatNumber(reels.length)}</span>
      </summary>
      <div className="border-t border-zinc-900/[0.06] px-6 py-3">
        <label className="flex flex-wrap items-center gap-2 text-xs text-zinc-600">
          Status Reel
          <select
            className="glass-surface rounded-full px-3 py-1.5 text-zinc-900"
            value={activeFilter}
            onChange={(e) => {
              setFilter(e.target.value);
              setPage(1);
            }}
          >
            <option value="">Semua status</option>
            {Array.from(counts, ([status, count]) => (
              <option key={status} value={status}>
                {statusLabel(status)} ({formatNumber(count)})
              </option>
            ))}
          </select>
        </label>
      </div>
      {open && (
        <ul className="divide-y divide-zinc-900/[0.05]">
          {visible.map((reel) => {
            const href = safeReelUrl(reel.permalink, platform);
            const name = reel.ownerUsername ? ownerText(platform, reel.ownerUsername) : reel.code;
            return (
              <li key={reel.code} className="flex flex-wrap justify-between gap-x-5 gap-y-2 px-6 py-3 text-xs">
                <div className="min-w-0 flex-1">
                  {href ? (
                    <a
                      href={href}
                      target="_blank"
                      rel="noreferrer"
                      className="inline-flex items-center gap-1.5 break-all font-medium text-zinc-900 hover:underline"
                    >
                      {name}
                      <ExternalLink className="h-3 w-3 shrink-0" aria-hidden="true" />
                    </a>
                  ) : (
                    <span className="break-all font-medium text-zinc-900">{name}</span>
                  )}
                  {reel.caption && <p className="mt-1 line-clamp-2 break-words text-zinc-600">{reel.caption}</p>}
                </div>
                <div className="text-right">
                  <p className="font-medium tabular-nums text-zinc-950">
                    {reel.views === null ? 'Views belum terbaca' : `${viewsText(reel.views, rounded, formatNumber)} views`}
                  </p>
                  {reel.viewsLabel && rounded && <p className="text-zinc-500">{reel.viewsLabel} di Facebook</p>}
                  {(() => {
                    const text = reelStatusText(reel, formatDateTime(reel.countedAt), platform);
                    return (
                      <>
                        <p className="mt-1 text-zinc-600">{text.status}</p>
                        {text.note && <p className="text-zinc-500">{text.note}</p>}
                      </>
                    );
                  })()}
                </div>
              </li>
            );
          })}
        </ul>
      )}
      {open && pages > 1 && (
        <nav
          aria-label="Halaman daftar Reels"
          className="flex flex-wrap items-center justify-between gap-2 border-t border-zinc-900/[0.06] px-6 py-3 text-xs text-zinc-600"
        >
          <span className="tabular-nums">
            {formatNumber(first + 1)}–{formatNumber(first + visible.length)} dari {formatNumber(filtered.length)} Reels
          </span>
          <div className="flex items-center gap-2">
            <button type="button" className={pageButtonCls} disabled={current === 1} onClick={() => setPage(current - 1)}>
              <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
              Sebelumnya
            </button>
            <span className="tabular-nums">Halaman {formatNumber(current)} dari {formatNumber(pages)}</span>
            <button type="button" className={pageButtonCls} disabled={current === pages} onClick={() => setPage(current + 1)}>
              Berikutnya
              <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
            </button>
          </div>
        </nav>
      )}
    </details>
  );
}
