import type { EnginePlatform, IGRunStatus, IGStopReason, IGTotal } from '../types';
import { formatNumber } from './format';

type StopText = { reason: string; next: string };

const ENGINE_SETUP: Record<EnginePlatform, { label: string; cookie: string; probe: string }> = {
  instagram: { label: 'Instagram', cookie: 'IG_SESSION_COOKIE', probe: 'make ig-probe' },
  facebook: { label: 'Facebook', cookie: 'FB_SESSION_COOKIE', probe: 'make fb-probe' },
};

function stopReasons(platform: EnginePlatform): Record<IGStopReason, StopText> {
  const { label, cookie, probe } = ENGINE_SETUP[platform];
  return {
    login_required: {
      reason: `Sesi ${label} akun dummy sudah kedaluwarsa.`,
      next: `Minta developer memperbarui cookie sesi (${cookie}) dan mengeceknya dengan ${probe}-session, lalu mulai lagi.`,
    },
    checkpoint: {
      reason: `${label} meminta verifikasi akun dummy.`,
      next: 'Minta developer membuka akun dummy di browser dan menyelesaikan verifikasinya.',
    },
    login_failed: {
      reason: 'Login otomatis ke akun dummy ditolak.',
      next: 'Minta developer memeriksa akun dummy dan cookie sesinya.',
    },
    two_factor_required: {
      reason: 'Akun dummy meminta kode verifikasi dua langkah.',
      next: 'Minta developer login ke akun dummy di browser, lalu perbarui cookie sesi.',
    },
    rate_limited: {
      reason: `${label} membatasi permintaan dari akun dummy.`,
      next: 'Beri jeda beberapa jam sebelum mulai lagi, supaya akun dummy tidak makin dibatasi.',
    },
    unrecognized_response: {
      reason: `${label} menjawab dengan sesuatu yang tidak dikenali; bisa jadi ada yang berubah di sisi ${label}.`,
      next: `Minta developer memeriksanya dengan ${probe}.`,
    },
    limit_reached: {
      reason: 'Batas request per run atau per hari tercapai.',
      next: 'Coba lagi besok, atau mulai dengan hashtag yang lebih kecil.',
    },
    unreachable: {
      reason: `${label} tidak bisa dihubungi.`,
      next: 'Periksa koneksi internet, lalu mulai lagi.',
    },
    server_error: {
      reason: `${label} menolak permintaan (error 500), padahal koneksi internet aman.`,
      next: `Buka ${label} sebagai akun dummy di browser. Kalau di browser normal, sesi yang tersimpan rusak: minta developer memperbarui cookie sesi (${cookie}) lalu restart server. Kalau di browser juga error, ${label} sedang bermasalah; coba lagi nanti.`,
    },
    cancelled: {
      reason: 'Run dihentikan.',
      next: 'Reel yang sudah dibaca tersimpan dan masuk ke total hashtag. Mulai lagi kapan saja.',
    },
    cooldown: {
      reason: `Run tidak dijalankan karena ${label} sedang dalam masa jeda.`,
      next: 'Mulai lagi kapan saja.',
    },
  };
}

export const IG_STOP_REASONS = stopReasons('instagram');
const STOP_REASONS: Record<EnginePlatform, Record<IGStopReason, StopText>> = {
  instagram: IG_STOP_REASONS,
  facebook: stopReasons('facebook'),
};

export const IG_RUN_STATUS_LABELS: Record<IGRunStatus, string> = {
  queued: 'Segera dimulai',
  running: 'Berjalan',
  succeeded: 'Selesai',
  stopped: 'Berhenti',
  failed: 'Gagal',
};

function leftOutLabels(platform: EnginePlatform): Record<string, string> {
  return {
    views_hidden: 'views disembunyikan',
    private: 'akun privat',
    not_found: 'tidak ditemukan',
    limit_reached: 'terlalu lama di tab Reels',
    blocked: 'terhenti karena blokir',
    unreachable: `${ENGINE_SETUP[platform].label} tidak terhubung`,
    cancelled: 'run dihentikan',
  };
}

export const IG_LEFT_OUT_LABELS = leftOutLabels('instagram');
const LEFT_OUT_LABELS: Record<EnginePlatform, Record<string, string>> = {
  instagram: IG_LEFT_OUT_LABELS,
  facebook: leftOutLabels('facebook'),
};

export function leftOutLabel(status: string, platform: EnginePlatform = 'instagram'): string {
  return LEFT_OUT_LABELS[platform][status] ?? status;
}

// Why the latest run did not check a Reel again: it stopped before reaching
// the Reel's owner. A Reel with these statuses was not looked at, unlike
// views_hidden, private or not_found, which are what a check found.
function notRecheckedReasons(platform: EnginePlatform): Record<string, string> {
  return {
    blocked: 'run terakhir berhenti karena blokir',
    unreachable: `run terakhir berhenti karena ${ENGINE_SETUP[platform].label} tidak terhubung`,
    cancelled: 'run terakhir dihentikan',
    limit_reached: 'run terakhir berhenti di batas tab Reels',
  };
}

export type ReelStatusText = { status: string; note: string | null };

/**
 * The status lines of one Reel in the list. A Reel whose views were read by
 * an earlier run says so, instead of reading as if the Reel itself were
 * blocked: its views still count, from that earlier check.
 */
export function reelStatusText(
  reel: { status: string; views: number | null },
  checkedText: string,
  platform: EnginePlatform = 'instagram',
): ReelStatusText {
  if (reel.status === 'counted') return { status: 'Terbaca', note: null };
  const notRechecked = notRecheckedReasons(platform)[reel.status];
  if (reel.views === null) {
    const label = leftOutLabel(reel.status, platform);
    return { status: label.charAt(0).toUpperCase() + label.slice(1), note: null };
  }
  if (notRechecked) {
    return { status: 'Belum dicek ulang', note: `${notRechecked} · views dari pengecekan ${checkedText}` };
  }
  return {
    status: `Dicek ulang: ${leftOutLabel(reel.status, platform)}`,
    note: `Views dari pengecekan ${checkedText}`,
  };
}

/**
 * The line under a hashtag total: how many of the Reels found were read
 * ("286 dari 347 Reels terbaca"), and why the others were not, for a hover
 * title. Every Reel found is either read (its views are in the total) or
 * left out, so nothing is taken away from the total.
 */
export function reelsReadText(
  total: Pick<IGTotal, 'counted' | 'leftOut' | 'rounded'>,
  platform: EnginePlatform = 'instagram',
): { text: string; title: string | undefined } {
  const leftOut = Object.values(total.leftOut).reduce((sum, n) => sum + n, 0);
  const read = leftOut > 0
    ? `${formatNumber(total.counted)} dari ${formatNumber(total.counted + leftOut)} Reels terbaca`
    : `${formatNumber(total.counted)} Reels terbaca`;
  return {
    text: total.rounded ? `${read} · views dibulatkan oleh Facebook` : read,
    title: leftOut > 0 ? `Belum terbaca: ${igLeftOutText(total.leftOut, platform)}` : undefined,
  };
}

export function igStopReasonText(reason: IGStopReason | null, platform: EnginePlatform = 'instagram'): StopText {
  const reasons = STOP_REASONS[platform];
  if (reason && reason in reasons) return reasons[reason];
  return {
    reason: 'Run berhenti tanpa alasan yang dikenali.',
    next: 'Minta developer memeriksa log server.',
  };
}

export function igLeftOutText(leftOut: Record<string, number>, platform: EnginePlatform = 'instagram'): string {
  return Object.entries(leftOut)
    .filter(([, n]) => n > 0)
    .map(([status, n]) => `${n} ${leftOutLabel(status, platform)}`)
    .join(', ');
}
