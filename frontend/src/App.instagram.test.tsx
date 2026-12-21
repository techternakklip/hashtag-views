import { act, cleanup, configure, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { IG_POLL_MS } from './hooks/useInstagramRun';
import type { IGRun, IGRunDetail, IGTotal, Platform } from './types';

const tag = 'starwars';
const now = '2026-12-09T07:00:00Z';
const runsPath = '/api/instagram/runs';
const hashtagPath = `/api/instagram/hashtags/${tag}`;

configure({ asyncUtilTimeout: 4000 });

function run(status: IGRun['status'], fields: Partial<IGRun> = {}): IGRun {
  return {
    id: 1, hashtag: tag, status, stopReason: null, errorMessage: null, step: null,
    ownersDone: 0, ownersTotal: 0, ownersSkipped: 0, reelsFound: 0, reelsRead: 0,
    searchPages: 0, requestsSent: 0, queuePosition: null, currentOwner: null, page: 0,
    stopRequested: false, createdAt: now, startedAt: null,
    searchedAt: null, progressAt: null, finishedAt: null,
    ...fields,
  };
}

function detail(current: IGRun, fields: Partial<IGRunDetail> = {}): IGRunDetail {
  return { run: current, gathered: null, total: null, events: [], activeOwners: [], ...fields };
}

function json(payload: unknown, status = 200) {
  return new Response(JSON.stringify(payload), { status });
}

type Routes = (path: string, init?: RequestInit) => Response | Promise<Response> | undefined;

function mockServer(routes: Routes, platforms: Platform[] = ['instagram']) {
  const fetch = vi.fn(async (path: string, init?: RequestInit) => {
    const response = routes(path, init);
    if (response) return response;
    if (path === '/api/health') {
      return json({ status: 'ok', enabledPlatforms: platforms });
    }
    if (path.startsWith('/api/hashtags?')) return json({ hashtags: [] });
    if (path === runsPath && init?.method !== 'POST') return json({ runs: [] });
    if (path === hashtagPath) return json({ hashtag: tag, total: null, lastRun: null, activeRun: null });
    if (path === `${hashtagPath}/history`) return json({ hashtag: tag, runs: [] });
    throw new Error(`Unexpected request: ${init?.method ?? 'GET'} ${path}`);
  });
  vi.stubGlobal('fetch', fetch);
  return fetch;
}

async function submit(platform: string, hashtag = tag) {
  const input = await screen.findByRole('textbox', { name: `Ketik hashtag ${platform}` });
  fireEvent.change(input, { target: { value: hashtag } });
  fireEvent.click(screen.getByRole('button', { name: 'Cek Views' }));
}

beforeEach(() => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true })));
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('Instagram in the dashboard', () => {
  it('starts a run, polls queued and running, and shows the cumulative estimate, Reels, and history', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const queued = run('queued', { queuePosition: 2 });
    const running = run('running', {
      step: 'owners', currentOwner: 'creator', page: 2, ownersDone: 1, ownersTotal: 2,
    });
    const succeeded = run('succeeded', { finishedAt: now, reelsFound: 3 });
    const reel = {
      code: 'one', permalink: 'https://www.instagram.com/reel/one/', ownerUsername: 'creator',
      caption: '#starwars', takenAt: now, views: 3400, countedAt: now, status: 'counted',
      checkedAt: now, new: true, seenThisRun: true,
    };
    const total: IGTotal = {
      hashtag: tag, at: now, totalViews: 3400, counted: 2, stale: 1,
      leftOut: { private: 1 },
      reels: [
        reel,
        {
          ...reel, code: 'two', permalink: 'https://www.instagram.com/reel/two/',
          ownerUsername: 'private_creator', views: null, countedAt: null, status: 'private',
        },
        {
          ...reel, code: 'three', permalink: 'https://www.instagram.com/reel/three/',
          ownerUsername: 'zero_creator', views: 0, status: 'views_hidden',
        },
      ],
    };
    let finishStart: (response: Response) => void = () => {};
    let polls = 0;
    const fetch = mockServer((path, init) => {
      if (path === runsPath && init?.method === 'POST') {
        return new Promise<Response>((resolve) => { finishStart = resolve; });
      }
      if (path === `${runsPath}/1`) {
        polls += 1;
        if (polls === 1) return json(detail(queued));
        if (polls === 2) return json(detail(running));
        return json(detail(succeeded, { total }));
      }
      if (path === hashtagPath && polls >= 3) return json({ hashtag: tag, total });
      if (path === `${hashtagPath}/history` && polls >= 3) {
        return json({ runs: [
          { ...succeeded, counted: 2, totalAfter: 3400, reelsAfter: 2 },
          { ...run('stopped', { id: 2, stopReason: 'cancelled' }), counted: 1, viewsRead: 200, totalAfter: null },
        ] });
      }
    });

    await act(async () => { render(<App />); });
    expect(screen.queryByText('Menyiapkan run Instagram…')).toBeNull();
    fireEvent.change(screen.getByRole('textbox', { name: 'Ketik hashtag Instagram' }), {
      target: { value: '#StarWars' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Cek Views' }));
    expect(screen.getByText('Menyiapkan run Instagram…')).toBeTruthy();
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Mencari...' }).disabled).toBe(true);
    await act(async () => { finishStart(json({ id: 1 }, 202)); });

    expect(screen.getByText('#starwars segera dimulai')).toBeTruthy();
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByRole('progressbar', { name: 'Akun yang sudah dicek' })).toBeTruthy();
    expect(screen.getByText(/membuka tab Reels @creator, halaman ke-2/)).toBeTruthy();
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText('Perkiraan total views #starwars')).toBeTruthy();
    expect(screen.getByText('Run #starwars selesai')).toBeTruthy();
    expect(screen.getByText('2 dari 3 Reels terbaca').getAttribute('title')).toBe('Belum terbaca: 1 akun privat');

    const filter = screen.getByRole('combobox', { name: 'Status Reel' });
    const list = filter.closest('details')!;
    expect(list.open).toBe(false);
    expect(screen.queryByText('0 views')).toBeNull();
    list.open = true;
    fireEvent(list, new Event('toggle'));
    expect(screen.getByText('0 views')).toBeTruthy();
    expect(screen.queryByText(/masih dihitung memakai views/)).toBeNull();
    fireEvent.change(filter, { target: { value: 'private' } });
    expect(screen.getByText('Views belum terbaca')).toBeTruthy();
    expect(screen.getByRole('link', { name: '@private_creator' }).getAttribute('href'))
      .toBe('https://www.instagram.com/reel/two/');
    expect(screen.queryByRole('link', { name: '@creator' })).toBeNull();
    const history = screen.getByRole('table');
    expect(within(history).getByText('akumulasi')).toBeTruthy();
    expect(within(history).getByText('sebagian')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Unduh CSV' }).getAttribute('href'))
      .toBe('/api/hashtags/starwars/export?format=csv&platform=instagram');
    expect(screen.getByRole('link', { name: 'Unduh Excel' }).getAttribute('href'))
      .toBe('/api/hashtags/starwars/export?format=xlsx&platform=instagram');
    expect(fetch.mock.calls.find(([path, init]) => path === runsPath && init?.method === 'POST')?.[1]?.body)
      .toBe(JSON.stringify({ hashtag: 'StarWars' }));
    expect(fetch.mock.calls.some(([path]) => path === '/api/runs' || /\/summary\?|\/videos\?/.test(path))).toBe(false);
  });

  it('restores an active run and shows the partial result and stop reason', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const active = run('running');
    let stopped = false;
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [active] });
      if (path === `${runsPath}/1/stop`) {
        stopped = true;
        return json({ id: 1 }, 202);
      }
      if (path === `${runsPath}/1`) {
        return stopped
          ? json(detail(run('stopped', { stopReason: 'cancelled' }), {
            gathered: { counted: 1, views: 250, new: 1, refreshed: 0, leftOut: {} },
          }))
          : json(detail(active));
      }
    });

    await act(async () => { render(<App />); });
    fireEvent.click(screen.getByRole('button', { name: 'Hentikan run' }));
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Menghentikan…' }).disabled).toBe(true);
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText('Run #starwars berhenti')).toBeTruthy();
    expect(screen.getByText('Run dihentikan.')).toBeTruthy();
    expect(screen.getByText('Hasil sebagian · 250 views dari 1 Reels yang sempat dibaca.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Mulai lagi' })).toBeTruthy();
  });

  it('ends only the search and keeps the same run open for reading views', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const search = run('running', { step: 'search', reelsFound: 2, searchPages: 1 });
    const owners = run('running', { step: 'owners', reelsFound: 2, currentOwner: 'creator' });
    let current = search;
    const fetch = mockServer((path) => {
      if (path === runsPath) return json({ runs: [search] });
      if (path === `${runsPath}/1`) return json(detail(current));
      if (path === `${runsPath}/1/finish-search`) return json({ id: 1 }, 202);
      if (path === `${runsPath}/1/stop`) {
        current = run('stopped', { stopReason: 'cancelled' });
        return json({ id: 1 }, 202);
      }
    });

    await act(async () => { render(<App />); });
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Akhiri pencarian, cek views' }));
    });
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Mengakhiri pencarian…' }).disabled).toBe(true);
    expect(screen.getByRole<HTMLButtonElement>('button', { name: 'Hentikan run' }).disabled).toBe(false);
    expect(fetch).toHaveBeenCalledWith(`${runsPath}/1/finish-search`, expect.objectContaining({ method: 'POST' }));

    current = owners;
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText(/membuka tab Reels @creator/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: /pencarian/ })).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'Hentikan run' }));
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText('Run #starwars berhenti')).toBeTruthy();
    expect(fetch).toHaveBeenCalledWith(`${runsPath}/1/stop`, expect.objectContaining({ method: 'POST' }));
  });

  it('lists every owner being crawled at once with its page, and reads as before with one', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const owners = run('running', { step: 'owners', reelsFound: 9, ownersTotal: 5, currentOwner: 'cara', page: 1 });
    let active = [{ owner: 'adi', page: 2 }, { owner: 'budi', page: 1 }, { owner: 'cara', page: 1 }];
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [owners] });
      if (path === `${runsPath}/1`) return json(detail(owners, { activeOwners: active }));
    });

    await act(async () => { render(<App />); });
    expect(screen.getByText('Langkah 2 dari 2: membuka tab Reels 3 akun sekaligus')).toBeTruthy();
    const list = screen.getByRole('list', { name: 'Akun yang sedang dicek' });
    expect(within(list).getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      '@adi · halaman ke-2', '@budi · halaman ke-1', '@cara · halaman ke-1',
    ]);

    active = [{ owner: 'budi', page: 3 }];
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText('Langkah 2 dari 2: membuka tab Reels @budi, halaman ke-3')).toBeTruthy();
    expect(screen.queryByRole('list', { name: 'Akun yang sedang dicek' })).toBeNull();
  });

  it('shows that the run found zero Reels after ending its search', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const search = run('running', { step: 'search' });
    let finished = false;
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [search] });
      if (path === `${runsPath}/1`) return json(detail(finished ? run('succeeded', { step: 'owners' }) : search));
      if (path === `${runsPath}/1/finish-search`) {
        finished = true;
        return json({ id: 1 }, 202);
      }
    });

    await act(async () => { render(<App />); });
    fireEvent.click(screen.getByRole('button', { name: 'Akhiri pencarian, cek views' }));
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText('Run ini belum menemukan Reel untuk #starwars.')).toBeTruthy();
  });

  it('shows a failed run and restarts it with a new run ID', async () => {
    let starts = 0;
    mockServer((path, init) => {
      if (path === runsPath && init?.method === 'POST') return json({ id: ++starts }, 202);
      if (path === `${runsPath}/1`) return json(detail(run('failed', { errorMessage: 'Penyimpanan gagal.' })));
      if (path === `${runsPath}/2`) return json(detail(run('queued', { id: 2, queuePosition: 1 })));
    });

    await act(async () => { render(<App />); });
    await submit('Instagram');
    expect(await screen.findByText('Run #starwars gagal')).toBeTruthy();
    expect(screen.getByText('Penyimpanan gagal.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Mulai lagi' }));
    expect(await screen.findByText('#starwars segera dimulai')).toBeTruthy();
    expect(starts).toBe(2);
  });

  it('retries a start error and resumes an interrupted poll without creating another run', async () => {
    let starts = 0;
    let reads = 0;
    mockServer((path, init) => {
      if (path === runsPath && init?.method === 'POST') {
        starts += 1;
        return starts === 1 ? json({ error: 'Gagal mengantre.' }, 503) : json({ id: 1 }, 202);
      }
      if (path === `${runsPath}/1`) {
        reads += 1;
        return reads === 1 ? json({ error: 'Gagal memuat status.' }, 500) : json(detail(run('queued')));
      }
    });

    render(<App />);
    await submit('Instagram');
    expect(await screen.findByText('Gagal mengantre.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Coba lagi' }));
    expect(await screen.findByText('Gagal memuat status.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Coba lagi' }));
    expect(await screen.findByText('#starwars segera dimulai')).toBeTruthy();
    expect(starts).toBe(2);
  });

  it('retries the overview and history independently and renders empty results', async () => {
    let overviewReads = 0;
    let historyReads = 0;
    mockServer((path) => {
      if (path === '/api/hashtags?platform=instagram') return json({ hashtags: [{ hashtag: tag }] });
      if (path === hashtagPath && ++overviewReads === 1) {
        return json({ error: 'Hasil gagal dimuat.' }, 500);
      }
      if (path === `${hashtagPath}/history` && ++historyReads === 1) {
        return json({ error: 'Riwayat gagal dimuat.' }, 500);
      }
    });

    render(<App />);
    expect(await screen.findByText('Hasil gagal dimuat.')).toBeTruthy();
    expect(await screen.findByText('Riwayat gagal dimuat.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Muat ulang riwayat' }));
    expect(await screen.findByText('Belum ada riwayat pengecekan.')).toBeTruthy();
    expect(screen.getByText('Hasil gagal dimuat.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Muat ulang hasil' }));
    expect(await screen.findByText('Belum ada Reels tersimpan untuk #starwars.')).toBeTruthy();
    expect(historyReads).toBe(2);
    expect(overviewReads).toBe(2);
  });

  it('sends Facebook to its own engine and keeps TikTok on its route', async () => {
    const fetch = mockServer((path, init) => {
      if (path === '/api/facebook/runs' && init?.method === 'POST') return json({ error: 'Facebook response' }, 503);
      if (path === '/api/facebook/runs') return json({ runs: [] });
      if (path === '/api/tiktok/fetch') return json({ error: 'TikTok response' }, 503);
    }, ['instagram', 'facebook', 'tiktok']);

    render(<App />);
    expect(await screen.findByRole('tab', { name: 'Instagram Beta' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Lengkap' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Opsi' })).toBeNull();
    expect(screen.getByRole('main').className).toContain('max-w-xl');
    fireEvent.click(screen.getByRole('tab', { name: /Facebook/ }));
    await submit('Facebook');
    expect(await screen.findByText('Facebook response')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Lengkap' })).toBeNull();
    expect(screen.getByRole('main').className).toContain('max-w-xl');
    fireEvent.click(screen.getByRole('tab', { name: /TikTok/ }));
    expect(await screen.findByRole('button', { name: 'Lengkap' })).toBeTruthy();
    await submit('TikTok');
    expect(await screen.findByText('TikTok response')).toBeTruthy();
    expect(fetch.mock.calls.some(([path, init]) => path === runsPath && init?.method === 'POST')).toBe(false);
    expect(fetch.mock.calls.some(([path]) => path === '/api/runs')).toBe(false);
  });

  it('keeps Instagram selected when an earlier TikTok request finishes', async () => {
    let finishTikTok: (response: Response) => void = () => {};
    const fetch = mockServer((path) => {
      if (path === '/api/tiktok/fetch') {
        return new Promise<Response>((resolve) => { finishTikTok = resolve; });
      }
      if (path === '/api/hashtags?platform=instagram') return json({ hashtags: [{ hashtag: tag }] });
    }, ['tiktok', 'instagram']);

    render(<App />);
    await submit('TikTok');
    fireEvent.click(screen.getByRole('tab', { name: /Instagram/ }));
    expect(await screen.findByRole('heading', { name: 'Riwayat pengecekan #starwars' })).toBeTruthy();
    await act(async () => finishTikTok(json({ hashtag: 'other' })));
    expect(screen.getByRole('textbox', { name: 'Ketik hashtag Instagram' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Riwayat pengecekan #starwars' })).toBeTruthy();
    expect(fetch.mock.calls.filter(([path]) => path === '/api/hashtags?platform=tiktok')).toHaveLength(1);
  });

  it('does not show a Facebook start error after moving to Instagram', async () => {
    let finishFacebook: (response: Response) => void = () => {};
    mockServer((path) => {
      if (path === '/api/runs') {
        return new Promise<Response>((resolve) => { finishFacebook = resolve; });
      }
      if (path === '/api/hashtags?platform=instagram') return json({ hashtags: [{ hashtag: tag }] });
    }, ['facebook', 'instagram']);

    render(<App />);
    await submit('Facebook');
    fireEvent.click(screen.getByRole('tab', { name: /Instagram/ }));
    expect(await screen.findByRole('heading', { name: 'Riwayat pengecekan #starwars' })).toBeTruthy();
    await act(async () => finishFacebook(json({ error: 'Facebook response' }, 503)));
    expect(screen.queryByText('Facebook response')).toBeNull();
    expect(screen.getByRole('heading', { name: 'Riwayat pengecekan #starwars' })).toBeTruthy();
  });
});

describe('Instagram run polling and start errors', () => {
  it('pauses polling while another platform is open and resumes it on return', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    let reads = 0;
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [run('running')] });
      if (path === `${runsPath}/1`) {
        reads += 1;
        return json(detail(run('running')));
      }
      if (path.startsWith('/api/hashtags/')) return json({ error: 'not used' }, 404);
    }, ['instagram', 'facebook']);

    await act(async () => { render(<App />); });
    expect(screen.getByText('Menghitung views #starwars di Instagram')).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: /Facebook/ }));
    const readsWhenLeft = reads;
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS * 5); });
    expect(reads).toBe(readsWhenLeft);

    fireEvent.click(screen.getByRole('tab', { name: /Instagram/ }));
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(reads).toBeGreaterThan(readsWhenLeft);
    expect(screen.getByText('Menghitung views #starwars di Instagram')).toBeTruthy();
  });

  it('restores a run started elsewhere after the shown run has finished', async () => {
    let other = false;
    mockServer((path, init) => {
      if (path === runsPath && init?.method === 'POST') return json({ id: 1 }, 202);
      if (path === runsPath) return json({ runs: other ? [run('running', { id: 2, hashtag: 'cars' })] : [] });
      if (path === `${runsPath}/1`) return json(detail(run('succeeded', { finishedAt: now })));
      if (path === `${runsPath}/2`) return json(detail(run('running', { id: 2, hashtag: 'cars' })));
      if (path.startsWith('/api/hashtags/')) return json({ error: 'not used' }, 404);
      if (path.startsWith('/api/instagram/hashtags/cars')) return json({ hashtag: 'cars', total: null, lastRun: null, activeRun: null, runs: [] });
    }, ['instagram', 'facebook']);

    render(<App />);
    await submit('Instagram');
    expect(await screen.findByText('Run #starwars selesai')).toBeTruthy();
    other = true;
    fireEvent.click(screen.getByRole('tab', { name: /Facebook/ }));
    fireEvent.click(screen.getByRole('tab', { name: /Instagram/ }));
    expect(await screen.findByText('Menghitung views #cars di Instagram')).toBeTruthy();
  });

  it('shows the run already going for a hashtag when starting it again is refused', async () => {
    mockServer((path, init) => {
      if (path === runsPath && init?.method === 'POST') return json({ error: '#starwars sudah ada di antrean atau sedang berjalan.' }, 409);
      if (path === hashtagPath) return json({ hashtag: tag, total: null, lastRun: null, activeRun: run('running', { id: 7 }) });
      if (path === `${runsPath}/7`) return json(detail(run('running', { id: 7 })));
    });

    render(<App />);
    await submit('Instagram');
    expect(await screen.findByText('Menghitung views #starwars di Instagram')).toBeTruthy();
    expect(screen.queryByText('#starwars sudah ada di antrean atau sedang berjalan.')).toBeNull();
  });

  it('keeps the shown run when another start fails, and checks the hashtag before sending', async () => {
    const fetch = mockServer((path, init) => {
      if (path === runsPath && init?.method === 'POST') return json({ error: 'Gagal mengantre.' }, 503);
      if (path === runsPath) return json({ runs: [run('running')] });
      if (path === `${runsPath}/1`) return json(detail(run('running')));
    });

    render(<App />);
    expect(await screen.findByText('Menghitung views #starwars di Instagram')).toBeTruthy();
    expect(await screen.findByRole('heading', { name: 'Riwayat pengecekan #starwars' })).toBeTruthy();
    await submit('Instagram', 'cars');
    expect(await screen.findByText('Gagal mengantre.')).toBeTruthy();
    expect(screen.getByText('Menghitung views #starwars di Instagram')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Hentikan run' })).toBeTruthy();

    const posts = () => fetch.mock.calls.filter(([path, init]) => path === runsPath && init?.method === 'POST').length;
    const before = posts();
    await submit('Instagram', 'star-wars');
    expect(screen.getByText('Hashtag Instagram hanya boleh berisi huruf, angka, dan _ (maksimal 100 karakter).')).toBeTruthy();
    expect(posts()).toBe(before);
  });

  it('does not leave the stop button locked when the poll is retried during a stop', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    let reads = 0;
    let failStop: (response: Response) => void = () => {};
    mockServer((path) => {
      if (path === runsPath) return json({ runs: [run('running')] });
      if (path === `${runsPath}/1/stop`) return new Promise<Response>((resolve) => { failStop = resolve; });
      if (path === `${runsPath}/1`) {
        reads += 1;
        return reads === 2 ? json({ error: 'Gagal memuat status.' }, 500) : json(detail(run('running')));
      }
    });

    await act(async () => { render(<App />); });
    fireEvent.click(screen.getByRole('button', { name: 'Hentikan run' }));
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS); });
    expect(screen.getByText('Gagal memuat status.')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Coba lagi' }));
    await act(async () => { await vi.advanceTimersByTimeAsync(0); });
    await act(async () => failStop(json({ error: 'Gagal menghentikan.' }, 500)));

    const stopButton = screen.getByRole<HTMLButtonElement>('button', { name: 'Hentikan run' });
    expect(stopButton.disabled).toBe(false);
    expect(screen.getByText('Gagal menghentikan.')).toBeTruthy();
  });
});

describe('Instagram results reloads', () => {
  it('reloads the history when the run moves on, not on a poll error, a retry or closing the panel', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    let historyReads = 0;
    let phase: 'running' | 'error' | 'succeeded' = 'running';
    mockServer((path) => {
      if (path === '/api/hashtags?platform=instagram') return json({ hashtags: [{ hashtag: tag }] });
      if (path === runsPath) return json({ runs: [run('running')] });
      if (path === `${hashtagPath}/history`) {
        historyReads += 1;
        return json({ hashtag: tag, runs: [] });
      }
      if (path === `${runsPath}/1`) {
        if (phase === 'error') return json({ error: 'Gagal memuat status.' }, 500);
        return json(detail(run(phase, phase === 'succeeded' ? { finishedAt: now } : {})));
      }
    });

    await act(async () => { render(<App />); });
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS * 2); });
    expect(screen.getByText('Menghitung views #starwars di Instagram')).toBeTruthy();
    const settled = historyReads;

    phase = 'error';
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS * 2); });
    expect(screen.getByText('Gagal memuat status.')).toBeTruthy();
    phase = 'running';
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Coba lagi' })); });
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS * 2); });
    expect(historyReads).toBe(settled);

    phase = 'succeeded';
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS * 2); });
    expect(screen.getByText('Run #starwars selesai')).toBeTruthy();
    expect(historyReads).toBeGreaterThan(settled);
    const afterFinish = historyReads;

    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Tutup' })); });
    await act(async () => { await vi.advanceTimersByTimeAsync(IG_POLL_MS * 2); });
    expect(historyReads).toBe(afterFinish);
  });

  it('keeps the results shown while they reload after a run ends', async () => {
    let overviewReads = 0;
    let finish: (response: Response) => void = () => {};
    mockServer((path, init) => {
      if (path === '/api/hashtags?platform=instagram') return json({ hashtags: [{ hashtag: tag }] });
      if (path === runsPath && init?.method === 'POST') return json({ id: 1 }, 202);
      if (path === `${runsPath}/1`) return json(detail(run('succeeded', { finishedAt: now })));
      if (path === hashtagPath) {
        overviewReads += 1;
        if (overviewReads > 1) return new Promise<Response>((resolve) => { finish = resolve; });
        return json({ hashtag: tag, total: null, lastRun: null, activeRun: null });
      }
    });

    render(<App />);
    expect(await screen.findByText('Belum ada Reels tersimpan untuk #starwars.')).toBeTruthy();
    await submit('Instagram');
    expect(await screen.findByText('Run #starwars selesai')).toBeTruthy();
    await vi.waitFor(() => expect(overviewReads).toBeGreaterThan(1));
    await act(async () => {});
    expect(screen.queryByText('Memuat hasil Reels…')).toBeNull();
    await act(async () => finish(json({ hashtag: tag, total: null, lastRun: null, activeRun: null })));
  });

  it('does not reload the hashtag list just because a running run was restored', async () => {
    const fetch = mockServer((path) => {
      if (path === '/api/hashtags?platform=instagram') return json({ hashtags: [{ hashtag: tag }] });
      if (path === runsPath) return json({ runs: [run('running')] });
      if (path === `${runsPath}/1`) return json(detail(run('running')));
    });

    render(<App />);
    expect(await screen.findByText('Menghitung views #starwars di Instagram')).toBeTruthy();
    expect(await screen.findByRole('heading', { name: 'Riwayat pengecekan #starwars' })).toBeTruthy();
    expect(fetch.mock.calls.filter(([path]) => path === '/api/hashtags?platform=instagram')).toHaveLength(1);
  });
});
