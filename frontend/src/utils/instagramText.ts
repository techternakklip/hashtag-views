import type { IGRunStatus, IGStopReason } from '../types';

export const IG_STOP_REASONS: Record<IGStopReason, { reason: string; next: string }> = {
  login_required: {
    reason: 'Sesi Instagram akun dummy sudah kedaluwarsa.',
    next: 'Minta developer memperbarui cookie sesi (IG_SESSION_COOKIE) dan mengeceknya dengan make ig-probe-session, lalu mulai lagi.',
  },
  checkpoint: {
    reason: 'Instagram meminta verifikasi akun dummy.',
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
    reason: 'Instagram membatasi permintaan dari akun dummy.',
    next: 'Beri jeda beberapa jam sebelum mulai lagi, supaya akun dummy tidak makin dibatasi.',
  },
  unrecognized_response: {
    reason: 'Instagram menjawab dengan sesuatu yang tidak dikenali; bisa jadi ada yang berubah di sisi Instagram.',
    next: 'Minta developer memeriksanya dengan make ig-probe.',
  },
  limit_reached: {
    reason: 'Batas request per run atau per hari tercapai.',
    next: 'Coba lagi besok, atau mulai dengan hashtag yang lebih kecil.',
  },
  unreachable: {
    reason: 'Instagram tidak bisa dihubungi.',
    next: 'Periksa koneksi internet, lalu mulai lagi.',
  },
  cancelled: {
    reason: 'Run dihentikan.',
    next: 'Reel yang sudah dibaca tersimpan dan masuk ke total hashtag. Mulai lagi kapan saja.',
  },
  cooldown: {
    reason: 'Run tidak dijalankan karena Instagram sedang dalam masa jeda.',
    next: 'Mulai lagi kapan saja.',
  },
};

export const IG_RUN_STATUS_LABELS: Record<IGRunStatus, string> = {
  queued: 'Segera dimulai',
  running: 'Berjalan',
  succeeded: 'Selesai',
  stopped: 'Berhenti',
  failed: 'Gagal',
};

export const IG_LEFT_OUT_LABELS: Record<string, string> = {
  views_hidden: 'views disembunyikan',
  private: 'akun privat',
  not_found: 'tidak ditemukan',
  limit_reached: 'terlalu lama di tab Reels',
  blocked: 'terhenti karena blokir',
  unreachable: 'Instagram tidak terhubung',
  cancelled: 'run dihentikan',
};

export function igStopReasonText(reason: IGStopReason | null): { reason: string; next: string } {
  if (reason && reason in IG_STOP_REASONS) return IG_STOP_REASONS[reason];
  return {
    reason: 'Run berhenti tanpa alasan yang dikenali.',
    next: 'Minta developer memeriksa log server.',
  };
}

export function igLeftOutText(leftOut: Record<string, number>): string {
  return Object.entries(leftOut)
    .filter(([, n]) => n > 0)
    .map(([status, n]) => `${n} ${IG_LEFT_OUT_LABELS[status] ?? status}`)
    .join(', ');
}
