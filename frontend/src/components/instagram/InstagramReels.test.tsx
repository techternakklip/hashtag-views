import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { IGTotalReel } from '../../types';
import { InstagramReels, REELS_PER_PAGE } from './InstagramReels';

const now = '2026-12-18T07:00:00Z';

function reels(n: number): IGTotalReel[] {
  return Array.from({ length: n }, (_, i) => ({
    code: `r${i + 1}`, permalink: `https://www.facebook.com/reel/${i + 1}/`, ownerUsername: `owner${i + 1}`,
    caption: '', takenAt: now, views: 1000, viewsLabel: '1K', countedAt: now,
    status: (i + 1) % 3 === 0 ? 'not_found' : 'counted', checkedAt: now, new: false, seenThisRun: false,
  }));
}

function owners(): string[] {
  return screen.getAllByRole('link').map((a) => a.textContent ?? '');
}

const pager = () => screen.getByRole('navigation', { name: 'Halaman daftar Reels' });

afterEach(cleanup);

describe('the Reels list', () => {
  it('shows one page at a time and moves between pages', () => {
    render(<InstagramReels reels={reels(60)} detailed platform="facebook" rounded />);

    expect(owners()).toHaveLength(REELS_PER_PAGE);
    expect(owners()[0]).toBe('owner1');
    expect(pager().textContent).toContain('1–25 dari 60 Reels');
    expect(pager().textContent).toContain('Halaman 1 dari 3');
    expect(within(pager()).getByRole('button', { name: /Sebelumnya/ }).hasAttribute('disabled')).toBe(true);

    fireEvent.click(within(pager()).getByRole('button', { name: /Berikutnya/ }));
    expect(owners()[0]).toBe('owner26');
    fireEvent.click(within(pager()).getByRole('button', { name: /Berikutnya/ }));
    expect(owners()).toHaveLength(10);
    expect(owners()[9]).toBe('owner60');
    expect(pager().textContent).toContain('51–60 dari 60 Reels');
    expect(within(pager()).getByRole('button', { name: /Berikutnya/ }).hasAttribute('disabled')).toBe(true);

    fireEvent.click(within(pager()).getByRole('button', { name: /Sebelumnya/ }));
    expect(owners()[0]).toBe('owner26');
  });

  it('goes back to the first page when the status filter changes, and pages the filtered list', () => {
    render(<InstagramReels reels={reels(60)} detailed platform="facebook" rounded />);
    fireEvent.click(within(pager()).getByRole('button', { name: /Berikutnya/ }));

    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'counted' } });

    expect(owners()).toHaveLength(REELS_PER_PAGE);
    expect(owners()[0]).toBe('owner1');
    expect(pager().textContent).toContain('Halaman 1 dari 2');
    fireEvent.click(within(pager()).getByRole('button', { name: /Berikutnya/ }));
    expect(owners()).toHaveLength(15);

    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'not_found' } });
    expect(owners()).toHaveLength(20);
    expect(owners()[0]).toBe('owner3');
    expect(screen.queryByRole('navigation', { name: 'Halaman daftar Reels' })).toBeNull();
  });

  it('stays on the last page there is when the list shrinks', () => {
    const { rerender } = render(<InstagramReels reels={reels(60)} detailed platform="facebook" rounded />);
    fireEvent.click(within(pager()).getByRole('button', { name: /Berikutnya/ }));
    fireEvent.click(within(pager()).getByRole('button', { name: /Berikutnya/ }));

    rerender(<InstagramReels reels={reels(30)} detailed platform="facebook" rounded />);

    expect(owners()[0]).toBe('owner26');
    expect(pager().textContent).toContain('Halaman 2 dari 2');
  });

  it('says a Reel was not checked again instead of reading as if the Reel were blocked', () => {
    const at = '2026-12-18T06:42:02Z';
    const base = reels(1)[0];
    render(
      <InstagramReels
        reels={[
          { ...base, code: 'a', ownerUsername: 'Afghan Putra', views: 117, countedAt: at, status: 'blocked' },
          { ...base, code: 'b', ownerUsername: 'Lost Reel', views: 50, countedAt: at, status: 'not_found' },
          { ...base, code: 'c', ownerUsername: 'Never Read', views: null, countedAt: null, status: 'blocked' },
          { ...base, code: 'd', ownerUsername: 'Fresh', views: 10, countedAt: at, status: 'counted' },
        ]}
        detailed
        platform="facebook"
        rounded
      />,
    );
    const row = (owner: string) => screen.getByRole('link', { name: owner }).closest('li')?.textContent ?? '';

    expect(row('Afghan Putra')).toContain('Belum dicek ulang');
    expect(row('Afghan Putra')).toContain('run terakhir berhenti karena blokir · views dari pengecekan');
    expect(row('Afghan Putra')).not.toContain('terhenti karena blokir');
    expect(row('Lost Reel')).toContain('Dicek ulang: tidak ditemukan');
    expect(row('Lost Reel')).toContain('Views dari pengecekan');
    expect(row('Never Read')).toContain('Views belum terbaca');
    expect(row('Never Read')).toContain('Terhenti karena blokir');
    expect(row('Never Read')).not.toContain('dicek ulang');
    expect(row('Fresh')).toContain('Terbaca');
    expect(row('Fresh')).not.toContain('pengecekan');
  });

  it('names Facebook when the latest run lost the connection', () => {
    const base = reels(1)[0];
    render(<InstagramReels reels={[{ ...base, views: 5, status: 'unreachable' }]} detailed platform="facebook" rounded />);

    expect(screen.getByText(/run terakhir berhenti karena Facebook tidak terhubung/)).toBeTruthy();
  });

  it('has no pager when every Reel fits on one page', () => {
    render(<InstagramReels reels={reels(REELS_PER_PAGE)} detailed platform="facebook" rounded />);

    expect(owners()).toHaveLength(REELS_PER_PAGE);
    expect(screen.queryByRole('navigation', { name: 'Halaman daftar Reels' })).toBeNull();
  });
});

describe('the Reels list, closed and its links', () => {
  it('renders no Reel while closed, and renders them once opened', () => {
    const { container } = render(<InstagramReels reels={reels(5)} detailed={false} platform="facebook" rounded />);
    expect(screen.queryAllByRole('listitem')).toHaveLength(0);

    const details = container.querySelector('details')!;
    details.open = true;
    fireEvent(details, new Event('toggle'));
    expect(screen.getAllByRole('listitem')).toHaveLength(5);

    details.open = false;
    fireEvent(details, new Event('toggle'));
    expect(screen.queryAllByRole('listitem')).toHaveLength(0);
  });

  it('links only to its own platform over https', () => {
    const base = reels(1)[0];
    const list = [
      { ...base, code: 'a', ownerUsername: 'good', permalink: 'https://www.facebook.com/reel/1/' },
      { ...base, code: 'b', ownerUsername: 'script', permalink: 'javascript:alert(1)' },
      { ...base, code: 'c', ownerUsername: 'plain', permalink: 'http://www.facebook.com/reel/3/' },
      { ...base, code: 'd', ownerUsername: 'other', permalink: 'https://evil.example/reel/4/' },
      { ...base, code: 'e', ownerUsername: 'insta', permalink: 'https://www.instagram.com/reel/e/' },
    ];
    render(<InstagramReels reels={list} detailed platform="facebook" rounded />);

    expect(owners()).toEqual(['good']);
    for (const name of ['script', 'plain', 'other', 'insta']) {
      expect(screen.getByText(name).tagName).toBe('SPAN');
    }
  });

  it('links an Instagram Reel on the Instagram tab', () => {
    const base = reels(1)[0];
    render(
      <InstagramReels
        reels={[{ ...base, ownerUsername: 'ig', permalink: 'https://www.instagram.com/reel/abc/' }]}
        detailed
        platform="instagram"
      />,
    );
    expect(screen.getByRole('link').getAttribute('href')).toBe('https://www.instagram.com/reel/abc/');
  });
});
