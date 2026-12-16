import { getExportUrl } from '../../api/client';
import { useInstagramOverview } from '../../hooks/useInstagramOverview';
import { formatNumber } from '../../utils/format';
import { igLeftOutText } from '../../utils/instagramText';
import { InstagramHistory } from './InstagramHistory';
import { InstagramReels } from './InstagramReels';

export function InstagramResults({
  tag,
  detailed,
  reloadKey,
  historyKey,
  showTotal,
  onMonitor,
}: {
  tag: string;
  detailed: boolean;
  reloadKey: number;
  historyKey: string;
  showTotal: boolean;
  onMonitor: (id: number) => void;
}) {
  const { state, retry } = useInstagramOverview(tag, reloadKey);
  const total = state.status === 'success' ? state.overview.total : null;
  const leftOut = total ? igLeftOutText(total.leftOut) : '';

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
                    <p className="text-2xl font-semibold tabular-nums">{formatNumber(total.totalViews)}</p>
                    <p className="text-xs text-zinc-600">
                      Akumulasi views terakhir dari {formatNumber(total.counted)} Reels yang ditemukan di semua run.
                    </p>
                  </>
                ) : <p className="text-xs text-zinc-600">Views belum terbaca untuk Reel yang tersimpan.</p>}
                {leftOut && <p className="text-xs text-zinc-600">Di luar total · {leftOut}.</p>}
              </>
            )}
            {total.stale > 0 && (
              <p className="text-xs text-zinc-600">
                {formatNumber(total.stale)} Reel masih dihitung memakai views dari pengecekan sebelumnya.
              </p>
            )}
            <div className="flex flex-wrap gap-2 text-xs">
              <a className="glass-button-muted rounded-full px-3 py-1.5" href={getExportUrl(tag, 'csv', 'instagram')}>
                Unduh CSV
              </a>
              <a className="glass-button-muted rounded-full px-3 py-1.5" href={getExportUrl(tag, 'json', 'instagram')}>
                Unduh JSON
              </a>
            </div>
          </section>
          {total.reels.length > 0 && <InstagramReels reels={total.reels} detailed={detailed} />}
        </>
      )}
      <InstagramHistory tag={tag} reloadKey={historyKey} onMonitor={onMonitor} />
    </div>
  );
}
