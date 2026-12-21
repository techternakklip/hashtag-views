import { act, cleanup, configure, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { IG_POLL_MS } from './hooks/useInstagramRun';
import type { IGRun, Platform } from './types';

const tag = 'starwars';
const now = '2026-12-09T07:00:00Z';
const runsPath = '/api/facebook/runs';
const hashtagPath = `/api/facebook/hashtags/${tag}`;

configure({ asyncUtilTimeout: 4000 });

function run(status: IGRun['status'], fields: Partial<IGRun> = {}): Omit<IGRun, 'ownersSkipped'> {
  return {
    id: 1, hashtag: tag, status, stopReason: null, errorMessage: null, step: null,
    ownersDone: 0, ownersTotal: 0, reelsFound: 0, reelsRead: 0,
    searchPages: 0, requestsSent: 0, queuePosition: null, currentOwner: null, page: 0,
    stopRequested: false, createdAt: now, startedAt: null,
    searchedAt: null, progressAt: null, finishedAt: null,
    ...fields,
  };
}

function detail(current: ReturnType<typeof run>, fields: Record<string, unknown> = {}) {
  return { run: current, gathered: null, total: null, events: [], ...fields };
}

const fbReel = {
  videoId: '2428235731251548', postId: '1', ownerId: '100044523785847', ownerName: 'Star Wars Fans',
  caption: 'Hari ini #starwars', postedAt: now,
  permalink: 'https://www.facebook.com/reel/2428235731251548/',
  views: 229000, viewsLabel: '229K', countedAt: now, status: 'counted',
  checkedAt: now, new: true, seenThisRun: true,
};

const fbTotal = {
  hashtag: tag, at: now, totalViews: 229000, counted: 1, stale: 0, leftOut: { not_found: 1 },
  rounded: true, reels: [fbReel],
};

function json(payload: unknown, status = 200) {
  return new Response(JSON.stringify(payload), { status });
}

type Routes = (path: string, init?: RequestInit) => Response | Promise<Response> | undefined;

function mockServer(routes: Routes, platforms: Platform[] = ['facebook']) {
  const fetch = vi.fn(async (path: string, init?: RequestInit) => {
    const response = routes(path, init);
    if (response) return response;
    if (path === '/api/health') {
      return json({ status: 'ok', enabledPlatforms: platforms });
    }
    if (path.startsWith('/api/hashtags?')) return json({ hashtags: [] });
    if (/^\/api\/(facebook|instagram)\/runs$/.test(path) && init?.method !== 'POST') return json({ runs: [] });
    if (path === hashtagPath) return json({ hashtag: tag, total: null, lastRun: null, activeRun: null });
    if (path === `${hashtagPath}/history`) return json({ hashtag: tag, runs: [] });
    throw new Error(`Unexpected request: ${init?.method ?? 'GET'} ${path}`);
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

beforeEach(() => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true })));
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('Facebook in the dashboard', () => {
  it('starts a run on the Facebook engine, polls it, and shows the rounded total with "≈"', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const queued = run('queued', { queuePosition: 2 });
    const running = run('running', {
      step: 'owners', currentOwner: 'Star Wars Fans', page: 2, ownersDone: 1, ownersTotal: 2,
    });
    const succeeded = run('succeeded', { finishedAt: now, reelsFound: 2 });
    let polls = 0;
    const fetch = mockServer((path, init) => {
      if (path === runsPath && init?.method === 'POST') return json({ id: 1 }, 202);
      if (path === `${runsPath}/1`) {
        polls += 1;
        if (polls === 1) return json(detail(queued));
        if (polls === 2) return json(detail(running));
        return json(detail(succeeded, { total: fbTotal }));
      }
      if (path === hashtagPath && polls >= 3) return json({ hashtag: tag, total: fbTotal, lastRun: succeeded, activeRun: null });
      if (path === `${hashtagPath}/history` && polls >= 3) {
        return json({ hashtag: tag, runs: [{ ...succeeded, counted: 1, totalAfter: 229000, reelsAfter: 1 }] });
      }
    });

    await act(async () => { render(<App />); });
    fireEvent.change(screen.getByRole('textbox', { name: 'Ketik hashtag Facebook' }), {
      target: { value: '#StarWars' },
    });
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Cek Views' })); });

    expect(screen.getByText('#starwars segera dimulai')).toBeTruthy();
    expect(screen.getByText(/Paling banyak 3 run berjalan bersamaan/)).toBeTruthy();
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText('Menghitung views #starwars di Facebook')).toBeTruthy();
    expect(screen.getByText(/membuka tab Reels Star Wars Fans, halaman ke-2/)).toBeTruthy();
    expect(screen.queryByText(/@Star Wars Fans/)).toBeNull();
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText('Run #starwars selesai')).toBeTruthy();
    expect(screen.getAllByText(/^≈229/).length).toBeGreaterThan(0);
    const read = screen.getByText('1 dari 2 Reels terbaca · views dibulatkan oleh Facebook');
    expect(read.getAttribute('title')).toBe('Belum terbaca: 1 tidak ditemukan');
    expect(screen.queryByText(/Tidak dihitung/)).toBeNull();

    const list = screen.getByRole('combobox', { name: 'Status Reel' }).closest('details')!;
    expect(screen.queryByRole('link', { name: 'Star Wars Fans' })).toBeNull();
    list.open = true;
    fireEvent(list, new Event('toggle'));
    expect(screen.getByRole('link', { name: 'Star Wars Fans' }).getAttribute('href'))
      .toBe('https://www.facebook.com/reel/2428235731251548/');
    expect(screen.getByRole('link', { name: 'Unduh CSV' }).getAttribute('href'))
      .toBe('/api/hashtags/starwars/export?format=csv&platform=facebook');
    expect(screen.getByRole('link', { name: 'Unduh Excel' }).getAttribute('href'))
      .toBe('/api/hashtags/starwars/export?format=xlsx&platform=facebook');
    expect(fetch.mock.calls.find(([path, init]) => path === runsPath && init?.method === 'POST')?.[1]?.body)
      .toBe(JSON.stringify({ hashtag: 'StarWars' }));
    expect(fetch.mock.calls.some(([path]) =>
      path === '/api/runs' || path.startsWith('/api/instagram/') || /\/summary\?|\/videos\?/.test(path),
    )).toBe(false);
  });

  it('stops a restored Facebook run and names the Facebook cookie when the session expires', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const active = run('running', { step: 'owners', currentOwner: 'Star Wars Fans', page: 1 });
    let stopped = false;
    const fetch = mockServer((path) => {
      if (path === runsPath) return json({ runs: [active] });
      if (path === `${runsPath}/1/stop`) {
        stopped = true;
        return json({ id: 1 }, 202);
      }
      if (path === `${runsPath}/1`) {
        return stopped
          ? json(detail(run('stopped', { stopReason: 'login_required' }), {
            gathered: { counted: 1, views: 229000, new: 1, refreshed: 0, leftOut: {} },
          }))
          : json(detail(active));
      }
    });

    await act(async () => { render(<App />); });
    fireEvent.click(screen.getByRole('button', { name: 'Hentikan run' }));
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(fetch).toHaveBeenCalledWith(`${runsPath}/1/stop`, expect.objectContaining({ method: 'POST' }));
    expect(screen.getByText('Run #starwars berhenti')).toBeTruthy();
    expect(screen.getByText('Sesi Facebook akun dummy sudah kedaluwarsa.')).toBeTruthy();
    expect(screen.getByText(/FB_SESSION_COOKIE/)).toBeTruthy();
    expect(screen.getByText(/make fb-probe-session/)).toBeTruthy();
    expect(screen.getByText(/^Hasil sebagian · ≈229/)).toBeTruthy();
  });

  it('lists every Facebook account its workers are reading at once, without an @', async () => {
    const active = run('running', { step: 'owners', currentOwner: 'Star Wars Fans', page: 1, ownersDone: 1, ownersTotal: 5 });
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [active] });
      if (path === `${runsPath}/1`) {
        return json(detail(active, {
          activeOwners: [{ owner: 'Star Wars Fans', page: 1 }, { owner: 'Lucasfilm', page: 3 }],
        }));
      }
    });

    await act(async () => { render(<App />); });
    expect(await screen.findByText(/membuka tab Reels 2 akun sekaligus/)).toBeTruthy();
    const list = screen.getByRole('list', { name: 'Akun yang sedang dicek' });
    expect(list.textContent).toContain('Star Wars Fans · halaman ke-1');
    expect(list.textContent).toContain('Lucasfilm · halaman ke-3');
    expect(list.textContent).not.toContain('@');
  });

  it('follows the hashtag picked when two Facebook runs are running, without "Pantau run"', async () => {
    const first = run('running', { step: 'owners', currentOwner: 'Star Wars Fans', page: 1 });
    const second = run('running', { id: 2, hashtag: 'mandalorian', step: 'owners', currentOwner: 'Mando Fans', page: 4 });
    const tracked = (hashtag: string) => ({ hashtag, grandTotalViews: 0, lastRunAt: now, lastRunStatus: 'running' });
    let calls = 0;
    const fetch = mockServer((path) => {
      calls += 1;
      if (calls > 100) throw new Error(`request loop, last ${path}`);
      if (path === runsPath) return json({ runs: [second, first] });
      if (path === `${runsPath}/1`) return json(detail(first));
      if (path === `${runsPath}/2`) return json(detail(second));
      if (path === '/api/hashtags?platform=facebook') return json({ hashtags: [tracked(tag), tracked('mandalorian')] });
      if (path === hashtagPath) return json({ hashtag: tag, total: null, lastRun: null, activeRun: first });
      if (path === '/api/facebook/hashtags/mandalorian') {
        return json({ hashtag: 'mandalorian', total: null, lastRun: null, activeRun: second });
      }
      if (path === '/api/facebook/hashtags/mandalorian/history') return json({ hashtag: 'mandalorian', runs: [] });
    });

    await act(async () => { render(<App />); });
    expect(await screen.findByText('Menghitung views #mandalorian di Facebook')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: /^#starwars/ }));
    expect(await screen.findByText('Menghitung views #starwars di Facebook')).toBeTruthy();
    expect(screen.getByText(/membuka tab Reels Star Wars Fans, halaman ke-1/)).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: /^#mandalorian/ }));
    expect(await screen.findByText('Menghitung views #mandalorian di Facebook')).toBeTruthy();
    expect(screen.getByText(/membuka tab Reels Mando Fans, halaman ke-4/)).toBeTruthy();
    expect(screen.queryByText('Menghitung views #starwars di Facebook')).toBeNull();
    expect(fetch.mock.calls.some(([path]) => path === `${runsPath}/1`)).toBe(true);
  });

  it('hides the run panel while another hashtag is picked, and the run goes on', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const active = run('running', { step: 'search', searchPages: 19 });
    const tracked = (hashtag: string) => ({ hashtag, grandTotalViews: 0, lastRunAt: now, lastRunStatus: 'succeeded' });
    let polls = 0;
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [active] });
      if (path === `${runsPath}/1`) {
        polls += 1;
        return json(detail(active));
      }
      if (path === '/api/hashtags?platform=facebook') return json({ hashtags: [tracked(tag), tracked('jedi')] });
      if (path === '/api/facebook/hashtags/jedi') return json({ hashtag: 'jedi', total: fbTotal, lastRun: null, activeRun: null });
      if (path === '/api/facebook/hashtags/jedi/history') return json({ hashtag: 'jedi', runs: [] });
    });

    await act(async () => { render(<App />); });
    expect(screen.getByText('Menghitung views #starwars di Facebook')).toBeTruthy();

    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /^#jedi/ })); });
    expect(screen.queryByText(/Menghitung views/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Hentikan run' })).toBeNull();
    expect(screen.getByText('Perkiraan total views #jedi')).toBeTruthy();
    const pollsWhileHidden = polls;
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(polls).toBeGreaterThan(pollsWhileHidden);

    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /^#starwars/ })); });
    expect(screen.getByText('Menghitung views #starwars di Facebook')).toBeTruthy();
    expect(screen.getByText(/membaca halaman pencarian ke-19/)).toBeTruthy();
  });

  it('sums up a saved total in one short line, with the reasons on hover', async () => {
    const tracked = { hashtag: tag, grandTotalViews: 1168096, lastRunAt: now, lastRunStatus: 'stopped' };
    const saved = { ...fbTotal, totalViews: 1168096, counted: 286, stale: 285, leftOut: { blocked: 37, limit_reached: 1, unreachable: 23 } };
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [] });
      if (path === '/api/hashtags?platform=facebook') return json({ hashtags: [tracked] });
      if (path === hashtagPath) return json({ hashtag: tag, total: saved, lastRun: null, activeRun: null });
    });

    await act(async () => { render(<App />); });

    expect(await screen.findByText('≈1.168.096')).toBeTruthy();
    const read = screen.getByText('286 dari 347 Reels terbaca · views dibulatkan oleh Facebook');
    expect(read.getAttribute('title')).toBe(
      'Belum terbaca: 37 terhenti karena blokir, 1 terlalu lama di tab Reels, 23 Facebook tidak terhubung',
    );
    expect(screen.queryByText(/masih dihitung memakai views/)).toBeNull();
    expect(screen.queryByText(/Di luar total|tidak masuk total/)).toBeNull();
  });

  it('says only how many Reels were read when every Reel found was read', async () => {
    const tracked = { hashtag: tag, grandTotalViews: 229000, lastRunAt: now, lastRunStatus: 'succeeded' };
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [] });
      if (path === '/api/hashtags?platform=facebook') return json({ hashtags: [tracked] });
      if (path === hashtagPath) return json({ hashtag: tag, total: { ...fbTotal, leftOut: {} }, lastRun: null, activeRun: null });
    });

    await act(async () => { render(<App />); });

    const read = await screen.findByText('1 Reels terbaca · views dibulatkan oleh Facebook');
    expect(read.getAttribute('title')).toBeNull();
  });

  it('keeps the Instagram and Facebook runs apart when switching tabs', async () => {
    mockServer((path) => {
      if (path === '/api/instagram/runs') {
        return json({ runs: [{ ...run('running', { id: 7, hashtag: 'igtag' }), ownersSkipped: 0 }] });
      }
      if (path === '/api/instagram/runs/7') {
        return json(detail({ ...run('running', { id: 7, hashtag: 'igtag' }), ownersSkipped: 0 } as ReturnType<typeof run>));
      }
      if (path.startsWith('/api/instagram/hashtags/igtag')) {
        return path.endsWith('/history')
          ? json({ hashtag: 'igtag', runs: [] })
          : json({ hashtag: 'igtag', total: null, lastRun: null, activeRun: null });
      }
    }, ['instagram', 'facebook']);

    await act(async () => { render(<App />); });
    expect(await screen.findByText('Menghitung views #igtag di Instagram')).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: /Facebook/ }));
    expect(await screen.findByRole('textbox', { name: 'Ketik hashtag Facebook' })).toBeTruthy();
    expect(screen.queryByText(/#igtag/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Opsi' })).toBeNull();
    expect(screen.getByRole('tab', { name: 'Facebook Beta' })).toBeTruthy();
    expect(screen.getByRole('tab', { name: 'Instagram Beta' })).toBeTruthy();
  });
});
