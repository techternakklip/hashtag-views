import { useState } from 'react';
import { ExternalLink } from 'lucide-react';
import type { IGTotalReel } from '../../types';
import { formatDateTime, formatNumber } from '../../utils/format';
import { IG_LEFT_OUT_LABELS } from '../../utils/instagramText';

function statusLabel(status: string): string {
  return status === 'counted' ? 'Terbaca' : (IG_LEFT_OUT_LABELS[status] ?? status);
}

export function InstagramReels({ reels, detailed }: { reels: IGTotalReel[]; detailed: boolean }) {
  const [filter, setFilter] = useState('');
  const counts = new Map<string, number>();
  for (const reel of reels) counts.set(reel.status, (counts.get(reel.status) ?? 0) + 1);
  const activeFilter = counts.has(filter) ? filter : '';
  const visible = activeFilter ? reels.filter((reel) => reel.status === activeFilter) : reels;

  return (
    <details open={detailed} className="glass-card overflow-hidden rounded-[28px]">
      <summary className="cursor-pointer px-6 py-4 text-sm font-medium">
        Daftar Reels <span className="ml-1 tabular-nums text-xs text-zinc-500">{formatNumber(reels.length)}</span>
      </summary>
      <div className="border-t border-zinc-900/[0.06] px-6 py-3">
        <label className="flex flex-wrap items-center gap-2 text-xs text-zinc-600">
          Status Reel
          <select
            className="glass-surface rounded-full px-3 py-1.5 text-zinc-900"
            value={activeFilter}
            onChange={(e) => setFilter(e.target.value)}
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
      <ul className="divide-y divide-zinc-900/[0.05]">
        {visible.map((reel) => (
          <li key={reel.code} className="flex flex-wrap justify-between gap-x-5 gap-y-2 px-6 py-3 text-xs">
            <div className="min-w-0 flex-1">
              <a
                href={reel.permalink}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1.5 break-all font-medium text-zinc-900 hover:underline"
              >
                {reel.ownerUsername ? `@${reel.ownerUsername}` : reel.code}
                <ExternalLink className="h-3 w-3 shrink-0" aria-hidden="true" />
              </a>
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
        ))}
      </ul>
    </details>
  );
}
