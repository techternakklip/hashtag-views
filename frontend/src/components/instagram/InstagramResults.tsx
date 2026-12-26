import { getExportUrl } from '../../api/client';
import { useInstagramOverview } from '../../hooks/useInstagramOverview';
import type { EnginePlatform } from '../../types';
import { viewsText } from '../../utils/engine';
import { formatNumber } from '../../utils/format';
import { igLeftOutText, reelsReadText } from '../../utils/instagramText';
import { InstagramHistory } from './InstagramHistory';
import { InstagramReels } from './InstagramReels';

export function InstagramResults({
  tag,
  detailed,
  reloadKey,
  historyKey,
  showTotal,
  onMonitor,
  platform = 'instagram',
}: {
  tag: string;
  detailed: boolean;
  reloadKey: number;
  historyKey: string;
  showTotal: boolean;
  onMonitor: (id: number) => void;
  platform?: EnginePlatform;
}) {
  const { state, retry } = useInstagramOverview(tag, reloadKey, platform);
  const total = state.status === 'success' ? state.overview.total : null;
  const read = total ? reelsReadText(total, platform) : null;
  const leftOutTitle = total && Object.keys(total.leftOut).length > 0
    ? `Belum terbaca: ${igLeftOutText(total.leftOut, platform)}`
    : undefined;
  const rounded = total?.rounded ?? false;

  return (
    <div className="space-y-4">
      {state.status === 'loading' && (
        <p role="status" className="glass-card rounded-[28px] px-6 py-4 text-xs text-zinc-600">Memuat hasil Reels…</p>
      )}
      {state.status === 'failure' && (
        <div className="glass-alert-error rounded-[28px] px-6 py-4 text-xs text-rose-800">
          <p role="alert">{state.message}</p>
          <button type="button" onClick={retry} className="glass-button-muted mt-2 rounded-full px-3 py-1.5">
            Muat ulang hasil
          </button>
        </div>
      )}
      {state.status === 'success' && !total && showTotal && (
        <p className="glass-card rounded-[28px] px-6 py-4 text-xs text-zinc-600">
          Belum ada Reels tersimpan untuk #{tag}.
        </p>
      )}
      {total && (
        <>
          <section className="glass-card space-y-2 rounded-[28px] px-6 py-4">
            {showTotal && (
              <>
                <h2 className="text-sm font-medium">Perkiraan total views #{tag}</h2>
                {total.counted > 0 ? (
                  <>
                    <p className="text-2xl font-semibold tabular-nums">{viewsText(total.totalViews, rounded, formatNumber)}</p>
                    <p className="text-xs text-zinc-600" title={read?.title}>{read?.text}</p>
                  </>
                ) : (
                  <p className="text-xs text-zinc-600" title={leftOutTitle}>
                    Views belum terbaca untuk Reel yang tersimpan.
                  </p>
                )}
              </>
            )}
            <div className="flex flex-wrap gap-2 text-xs">
              <a className="glass-button-excel rounded-full px-3 py-1.5 text-emerald-800" href={getExportUrl(tag, 'xlsx', platform)}>
                Unduh Excel
              </a>
              <a className="glass-button-muted rounded-full px-3 py-1.5" href={getExportUrl(tag, 'csv', platform)}>
                Unduh CSV
              </a>
              <a className="glass-button-muted rounded-full px-3 py-1.5" href={getExportUrl(tag, 'json', platform)}>
                Unduh JSON
              </a>
            </div>
          </section>
          {total.reels.length > 0 && <InstagramReels reels={total.reels} detailed={detailed} platform={platform} rounded={rounded} />}
        </>
      )}
      <InstagramHistory tag={tag} reloadKey={historyKey} onMonitor={onMonitor} platform={platform} />
    </div>
  );
}
