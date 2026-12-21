import type { ReactNode } from 'react';
import { AlertCircle, AlertTriangle, CheckCircle2, Clock, Loader2, RotateCcw, Square, X } from 'lucide-react';
import type { InstagramFinishSearchState, InstagramRunViewStatus, InstagramStopStatus } from '../../hooks/useInstagramRun';
import type { EnginePlatform, IGActiveOwner, IGRun, IGRunDetail } from '../../types';
import { ownerText, viewsText } from '../../utils/engine';
import { formatNumber, formatPlatformLabel, formatShortTime } from '../../utils/format';
import { igLeftOutText, igStopReasonText, reelsReadText } from '../../utils/instagramText';

interface InstagramRunPanelProps {
  status: InstagramRunViewStatus;
  detail: IGRunDetail | null;
  errorMsg: string;
  stopStatus: InstagramStopStatus;
  finishSearchState: InstagramFinishSearchState;
  onStop: () => void;
  onFinishSearch: () => void;
  onRestart: (hashtag: string) => void;
  onRetry: () => void;
  onDismiss: () => void;
  platform?: EnginePlatform;
}

const actionCls =
  'inline-flex h-8 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-full px-3.5 text-xs font-medium transition-all duration-200 active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-50';

function pageText(page: number): string {
  return `halaman ke-${Math.max(1, page)}`;
}

function stepText(run: IGRun, activeOwners: IGActiveOwner[], platform: EnginePlatform): string {
  if (run.step === 'owners') {
    if (activeOwners.length > 1) {
      return `Langkah 2 dari 2: membuka tab Reels ${activeOwners.length} akun sekaligus`;
    }
    const [only] = activeOwners;
    if (only) {
      return `Langkah 2 dari 2: membuka tab Reels ${ownerText(platform, only.owner)}, ${pageText(only.page)}`;
    }
    return run.currentOwner
      ? `Langkah 2 dari 2: membuka tab Reels ${ownerText(platform, run.currentOwner)}, ${pageText(run.page)}`
      : 'Langkah 2 dari 2: pindah ke akun berikutnya…';
  }
  return run.searchPages > 0
    ? `Langkah 1 dari 2: membaca halaman pencarian ke-${run.searchPages}`
    : `Langkah 1 dari 2: memulai pencarian di ${formatPlatformLabel(platform)}…`;
}

function Shell({ tone, children }: { tone: 'neutral' | 'error'; children: ReactNode }) {
  return (
    <section
      aria-live="polite"
      className={`animate-panel-in space-y-3 rounded-[28px] px-6 py-5 text-sm text-zinc-700 ${
        tone === 'error' ? 'glass-alert-error' : 'glass-card'
      }`}
    >
      {children}
    </section>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="glass-surface rounded-2xl px-3 py-2">
      <p className="text-[11px] text-zinc-500">{label}</p>
      <p className="tabular-nums text-base font-semibold text-zinc-950">{value}</p>
    </div>
  );
}

function DismissButton({ onDismiss }: { onDismiss: () => void }) {
  return (
    <button type="button" onClick={onDismiss} className={`glass-button-muted text-zinc-800 ${actionCls}`}>
      <X className="h-3.5 w-3.5" />
      Tutup
    </button>
  );
}

function StopButton({
  run,
  stopStatus,
  onStop,
}: {
  run: IGRun;
  stopStatus: InstagramStopStatus;
  onStop: () => void;
}) {
  const pending = stopStatus === 'pending' || run.stopRequested;
  return (
    <button
      type="button"
      onClick={onStop}
      disabled={pending}
      className={`glass-button-muted text-rose-700 ${actionCls}`}
    >
      {pending ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Square className="h-3.5 w-3.5" />}
      {pending ? 'Menghentikan…' : 'Hentikan run'}
    </button>
  );
}

export function InstagramRunPanel({
  status,
  detail,
  errorMsg,
  stopStatus,
  finishSearchState,
  onStop,
  onFinishSearch,
  onRestart,
  onRetry,
  onDismiss,
  platform = 'instagram',
}: InstagramRunPanelProps) {
  if (status === 'idle') return null;
  const label = formatPlatformLabel(platform);
  const rounded = platform === 'facebook';
  const views = (n: number) => viewsText(n, rounded, formatNumber);

  if (status === 'starting' || !detail) {
    if (status === 'error') {
      return (
        <Shell tone="error">
          <p className="flex items-center gap-2 font-medium text-rose-800">
            <AlertCircle className="h-4 w-4 shrink-0" />
            {errorMsg || 'Terjadi kesalahan.'}
          </p>
          <div className="flex flex-wrap gap-2">
            <button type="button" onClick={onRetry} className={`glass-button-muted text-zinc-800 ${actionCls}`}>
              <RotateCcw className="h-3.5 w-3.5" />
              Coba lagi
            </button>
            <DismissButton onDismiss={onDismiss} />
          </div>
        </Shell>
      );
    }
    return (
      <Shell tone="neutral">
        <p className="flex items-center gap-2">
          <Loader2 className="h-4 w-4 animate-spin text-zinc-600" />
          Menyiapkan run {label}…
        </p>
      </Shell>
    );
  }

  const { run, gathered, total, events } = detail;
  const activeOwners = run.step === 'owners' ? (detail.activeOwners ?? []) : [];
  const stopFailed = stopStatus === 'failed' && (
    <p className="text-xs text-rose-700">{errorMsg || 'Gagal menghentikan run.'}</p>
  );

  if (status === 'error') {
    return (
      <Shell tone="error">
        <p className="flex items-center gap-2 font-medium text-rose-800">
          <AlertCircle className="h-4 w-4 shrink-0" />
          {errorMsg || `Gagal memantau run ${label}.`}
        </p>
        <p className="text-xs text-rose-800/80">
          Run #{run.hashtag} mungkin masih berjalan di server. Coba muat ulang statusnya.
        </p>
        <div className="flex flex-wrap gap-2">
          <button type="button" onClick={onRetry} className={`glass-button-muted text-zinc-800 ${actionCls}`}>
            <RotateCcw className="h-3.5 w-3.5" />
            Coba lagi
          </button>
          <DismissButton onDismiss={onDismiss} />
        </div>
      </Shell>
    );
  }

  if (status === 'queued') {
    return (
      <Shell tone="neutral">
        <p className="flex items-center gap-2 font-medium text-zinc-950">
          <Clock className="h-4 w-4 text-zinc-600" />
          #{run.hashtag} segera dimulai
        </p>
        <p className="text-xs text-zinc-600">
          Run dimulai dalam beberapa detik dan bisa berjalan bersamaan dengan run lain.
        </p>
        {stopFailed}
        <StopButton run={run} stopStatus={stopStatus} onStop={onStop} />
      </Shell>
    );
  }

  if (status === 'running') {
    const ownersPct =
      run.ownersTotal > 0 ? Math.round((run.ownersDone / run.ownersTotal) * 100) : 0;
    const recent = events.slice(-5).reverse();
    const canFinishSearch = run.step === 'search' && !run.stopRequested && stopStatus !== 'pending';
    return (
      <Shell tone="neutral">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="flex items-center gap-2 font-medium text-zinc-950">
            <Loader2 className="h-4 w-4 animate-spin text-zinc-600" />
            Menghitung views #{run.hashtag} di {label}
          </p>
        </div>
        <p className="text-xs text-zinc-600">{stepText(run, activeOwners, platform)}</p>
        {activeOwners.length > 1 && (
          <ul aria-label="Akun yang sedang dicek" className="flex flex-wrap gap-1.5 text-xs text-zinc-700">
            {activeOwners.map((a) => (
              <li key={a.owner} className="glass-surface rounded-full px-2.5 py-1 tabular-nums">
                {ownerText(platform, a.owner)} · {pageText(a.page)}
              </li>
            ))}
          </ul>
        )}

        {run.step === 'owners' && run.ownersTotal > 0 && (
          <div
            role="progressbar"
            aria-label="Akun yang sudah dicek"
            aria-valuemin={0}
            aria-valuemax={run.ownersTotal}
            aria-valuenow={run.ownersDone}
            className="h-1.5 w-full overflow-hidden rounded-full bg-zinc-900/[0.06]"
          >
            <div className="h-full rounded-full bg-[#007AFF]/75" style={{ width: `${ownersPct}%` }} />
          </div>
        )}

        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <Stat label="Reels ditemukan" value={formatNumber(run.reelsFound)} />
          <Stat label="Akun dicek" value={`${run.ownersDone} / ${run.ownersTotal}`} />
          <Stat label="Reels terbaca" value={formatNumber(run.reelsRead)} />
          <Stat label="Request terkirim" value={formatNumber(run.requestsSent)} />
        </div>

        {recent.length > 0 && (
          <ul className="space-y-1 text-xs text-zinc-600">
            {recent.map((e, i) => (
              <li key={`${e.at}-${e.owner}-${i}`} className="tabular-nums">
                {formatShortTime(e.at)} · {ownerText(platform, e.owner)}{' '}
                {e.kind === 'checking'
                  ? 'sedang dicek'
                  : e.kind === 'done'
                    ? `selesai · ${e.reels} Reels`
                    : 'dilewati · akun privat'}
              </li>
            ))}
          </ul>
        )}

        {run.stopRequested && (
          <p className="text-xs text-amber-700">
            Run sedang dihentikan. Reel yang sudah dibaca tetap tersimpan.
          </p>
        )}
        {stopFailed}
        {canFinishSearch && finishSearchState.status === 'failed' && (
          <p className="text-xs text-rose-700">{finishSearchState.message}</p>
        )}
        <div className="flex flex-wrap gap-2">
          {canFinishSearch && (
            <button
              type="button"
              onClick={onFinishSearch}
              disabled={finishSearchState.status === 'pending'}
              className={`glass-button-muted text-zinc-800 ${actionCls}`}
            >
              {finishSearchState.status === 'pending'
                ? 'Mengakhiri pencarian…'
                : 'Akhiri pencarian, cek views'}
            </button>
          )}
          <StopButton run={run} stopStatus={stopStatus} onStop={onStop} />
        </div>
      </Shell>
    );
  }

  if (status === 'succeeded') {
    const leftOut = total ? igLeftOutText(total.leftOut, platform) : '';
    return (
      <Shell tone="neutral">
        <p className="flex items-center gap-2 font-medium text-zinc-950">
          <CheckCircle2 className="h-4 w-4 text-emerald-600" />
          Run #{run.hashtag} selesai
        </p>
        {run.reelsFound === 0 && (
          <p className="text-xs text-zinc-600">Run ini belum menemukan Reel untuk #{run.hashtag}.</p>
        )}
        {total && total.counted > 0 ? (
          <div>
            <p className="text-xs text-zinc-500">Perkiraan total views #{run.hashtag}</p>
            <p className="tabular-nums text-2xl font-semibold text-zinc-950">
              {views(total.totalViews)}
            </p>
            {(() => {
              const read = reelsReadText(total, platform);
              return <p className="text-xs text-zinc-600" title={read.title}>{read.text}</p>;
            })()}
          </div>
        ) : (run.reelsFound > 0 || leftOut) && (
          <p className="text-xs text-zinc-600" title={leftOut ? `Belum terbaca: ${leftOut}` : undefined}>
            Belum ada Reel dengan hashtag ini yang terbaca views-nya.
          </p>
        )}
        {gathered && (
          <p className="text-xs text-zinc-500">
            Run ini: {gathered.new} Reels baru, {gathered.refreshed} diperbarui,{' '}
            {run.requestsSent} request.
          </p>
        )}
        <p className="text-xs text-zinc-500">
          {platform === 'facebook'
            ? 'Perkiraan: hanya Reel yang ditampilkan pencarian Facebook yang dihitung.'
            : 'Perkiraan: dihitung dari Reel yang ditampilkan pencarian Instagram, dan hasil pencarian bisa berubah-ubah.'}
        </p>
        <DismissButton onDismiss={onDismiss} />
      </Shell>
    );
  }

  if (status === 'stopped') {
    const text = igStopReasonText(run.stopReason, platform);
    return (
      <Shell tone="neutral">
        <p className="flex items-center gap-2 font-medium text-amber-800">
          <AlertTriangle className="h-4 w-4" />
          Run #{run.hashtag} berhenti
        </p>
        <p className="text-xs text-zinc-700">{text.reason}</p>
        {gathered && gathered.counted > 0 && (
          <p className="text-xs text-zinc-700">
            Hasil sebagian · {views(gathered.views)} views dari{' '}
            {formatNumber(gathered.counted)} Reels yang sempat dibaca.
          </p>
        )}
        <p className="text-xs text-zinc-600">{text.next}</p>
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            onClick={() => onRestart(run.hashtag)}
            className={`glass-button-muted text-zinc-800 ${actionCls}`}
          >
            <RotateCcw className="h-3.5 w-3.5" />
            Mulai lagi
          </button>
          <DismissButton onDismiss={onDismiss} />
        </div>
      </Shell>
    );
  }

  return (
    <Shell tone="error">
      <p className="flex items-center gap-2 font-medium text-rose-800">
        <AlertCircle className="h-4 w-4 shrink-0" />
        Run #{run.hashtag} gagal
      </p>
      <p className="text-xs text-rose-800/80">
        {run.errorMessage || 'Terjadi kesalahan di server.'}
      </p>
      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          onClick={() => onRestart(run.hashtag)}
          className={`glass-button-muted text-zinc-800 ${actionCls}`}
        >
          <RotateCcw className="h-3.5 w-3.5" />
          Mulai lagi
        </button>
        <DismissButton onDismiss={onDismiss} />
      </div>
    </Shell>
  );
}
