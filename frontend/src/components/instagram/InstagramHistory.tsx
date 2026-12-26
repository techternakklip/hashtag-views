import { useInstagramHistory } from '../../hooks/useInstagramHistory';
import type { EnginePlatform } from '../../types';
import { viewsText } from '../../utils/engine';
import { formatDateTime, formatNumber } from '../../utils/format';
import { IG_RUN_STATUS_LABELS, igStopReasonText } from '../../utils/instagramText';

export function InstagramHistory({
  tag,
  reloadKey,
  onMonitor,
  platform = 'instagram',
}: {
  tag: string;
  reloadKey: string;
  onMonitor: (id: number) => void;
  platform?: EnginePlatform;
}) {
  const { status, runs, errorMsg, retry } = useInstagramHistory(tag, reloadKey, platform);
  const rounded = platform === 'facebook';

  return (
    <section className="glass-card overflow-hidden rounded-[28px]">
      <h2 className="px-6 py-4 text-sm font-medium">Riwayat pengecekan #{tag}</h2>
      {status === 'loading' && <p role="status" className="px-6 pb-4 text-xs text-zinc-600">Memuat riwayat…</p>}
      {status === 'empty' && <p className="px-6 pb-4 text-xs text-zinc-600">Belum ada riwayat pengecekan.</p>}
      {status === 'failure' && (
        <div className="px-6 pb-4 text-xs text-rose-800">
          <p role="alert">{errorMsg}</p>
          <button type="button" onClick={retry} className="glass-button-muted mt-2 rounded-full px-3 py-1.5">
            Muat ulang riwayat
          </button>
        </div>
      )}
      {status === 'success' && (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="glass-subbar text-zinc-600">
              <tr>
                <th scope="col" className="py-2.5 pl-6 pr-3">Waktu</th>
                <th scope="col" className="p-2.5">Status</th>
                <th scope="col" className="p-2.5 text-right">Reels terbaca</th>
                <th scope="col" className="py-2.5 pl-3 pr-6 text-right">Views</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-900/[0.05]">
              {runs.map((run) => (
                <tr key={run.id}>
                  <td className="py-3 pl-6 pr-3 tabular-nums">{formatDateTime(run.startedAt ?? run.createdAt)}</td>
                  <td className="p-2.5">
                    <p className="font-medium">{IG_RUN_STATUS_LABELS[run.status]}</p>
                    {run.status === 'stopped' && (
                      <p className="mt-1 text-zinc-600">{igStopReasonText(run.stopReason, platform).reason}</p>
                    )}
                    {run.status === 'failed' && run.errorMessage && (
                      <p className="mt-1 text-rose-800">{run.errorMessage}</p>
                    )}
                    {(run.status === 'queued' || run.status === 'running') && (
                      <button type="button" onClick={() => onMonitor(run.id)} className="mt-1 text-blue-700 hover:underline">
                        Pantau run
                      </button>
                    )}
                  </td>
                  <td className="p-2.5 text-right tabular-nums">
                    {formatNumber(run.status === 'running' ? run.reelsRead : run.counted)}
                  </td>
                  <td className="py-3 pl-3 pr-6 text-right tabular-nums">
                    {run.status === 'stopped' && run.counted > 0 ? (
                      <>{viewsText(run.viewsRead, rounded, formatNumber)} <span className="text-zinc-600">sebagian</span></>
                    ) : run.totalAfter !== null && run.reelsAfter > 0 ? (
                      <>{viewsText(run.totalAfter, rounded, formatNumber)} <span className="text-zinc-600">akumulasi</span></>
                    ) : '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
