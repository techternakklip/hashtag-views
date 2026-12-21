import { useEffect, useMemo, useState } from 'react';
import { ExternalLink } from 'lucide-react';
import type { IGTotalReel } from '../../types';
import { formatDateTime, formatNumber } from '../../utils/format';
import { IG_LEFT_OUT_LABELS } from '../../utils/instagramText';

// The list shows this many Reels at a time; a long hashtag can have thousands.
export const IG_REELS_PAGE = 100;

// Only an Instagram https link becomes a link; anything else is shown as text.
function safeReelUrl(permalink: string): string | null {
  try {
    const url = new URL(permalink);
    return url.protocol === 'https:' && url.hostname === 'www.instagram.com' ? url.href : null;
  } catch {
    return null;
  }
}

function statusLabel(status: string): string {
  return status === 'counted' ? 'Terbaca' : (IG_LEFT_OUT_LABELS[status] ?? status);
}

export function InstagramReels({ reels, detailed }: { reels: IGTotalReel[]; detailed: boolean }) {
  const [filter, setFilter] = useState('');
  const [open, setOpen] = useState(detailed);
  const [shown, setShown] = useState(IG_REELS_PAGE);
  useEffect(() => setOpen(detailed), [detailed]);

  const counts = useMemo(() => {
    const byStatus = new Map<string, number>();
    for (const reel of reels) byStatus.set(reel.status, (byStatus.get(reel.status) ?? 0) + 1);
    return byStatus;
  }, [reels]);
  const activeFilter = counts.has(filter) ? filter : '';
  const visible = useMemo(
    () => (activeFilter ? reels.filter((reel) => reel.status === activeFilter) : reels),
    [reels, activeFilter],
  );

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
              setShown(IG_REELS_PAGE);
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
          {visible.slice(0, shown).map((reel) => {
            const href = safeReelUrl(reel.permalink);
            const name = reel.ownerUsername ? `@${reel.ownerUsername}` : reel.code;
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
                    {reel.views === null ? 'Views belum terbaca' : `${formatNumber(reel.views)} views`}
                  </p>
                  <p className="mt-1 text-zinc-600">{statusLabel(reel.status)}</p>
                  {reel.views !== null && reel.status !== 'counted' && (
                    <p className="text-zinc-500">Views terakhir · {formatDateTime(reel.countedAt)}</p>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}
      {open && visible.length > shown && (
        <div className="border-t border-zinc-900/[0.06] px-6 py-3">
          <button
            type="button"
            onClick={() => setShown((n) => n + IG_REELS_PAGE)}
            className="glass-button-muted rounded-full px-3 py-1.5 text-xs"
          >
            Tampilkan {formatNumber(Math.min(IG_REELS_PAGE, visible.length - shown))} Reels lagi
          </button>
        </div>
      )}
    </details>
  );
}
