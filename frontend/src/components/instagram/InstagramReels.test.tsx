import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { IGTotalReel } from '../../types';
import { IG_REELS_PAGE, InstagramReels } from './InstagramReels';

function reel(n: number, fields: Partial<IGTotalReel> = {}): IGTotalReel {
  return {
    code: `code${n}`,
    permalink: `https://www.instagram.com/reel/code${n}/`,
    ownerUsername: `owner${n}`,
    caption: '',
    takenAt: '2026-12-01T00:00:00Z',
    views: 10,
    countedAt: '2026-12-09T07:00:00Z',
    status: 'counted',
    checkedAt: '2026-12-09T07:00:00Z',
    new: false,
    seenThisRun: true,
    ...fields,
  };
}

function reels(count: number): IGTotalReel[] {
  return Array.from({ length: count }, (_, i) => reel(i + 1));
}

function items() {
  return screen.queryAllByRole('listitem');
}

afterEach(cleanup);

describe('Instagram Reels list', () => {
  it('does not render a Reel while the list is closed', () => {
    render(<InstagramReels reels={reels(5)} detailed={false} />);
    expect(items()).toHaveLength(0);
    expect(screen.getByText('Daftar Reels')).toBeTruthy();
  });

  it('renders the Reels once the list is opened', () => {
    const { container } = render(<InstagramReels reels={reels(5)} detailed={false} />);
    const details = container.querySelector('details')!;
    details.open = true;
    fireEvent(details, new Event('toggle'));
    expect(items()).toHaveLength(5);

    details.open = false;
    fireEvent(details, new Event('toggle'));
    expect(items()).toHaveLength(0);
  });

  it('shows a long list a page at a time', () => {
    const total = IG_REELS_PAGE * 2 + 30;
    render(<InstagramReels reels={reels(total)} detailed />);
    expect(items()).toHaveLength(IG_REELS_PAGE);

    fireEvent.click(screen.getByRole('button', { name: `Tampilkan ${IG_REELS_PAGE} Reels lagi` }));
    expect(items()).toHaveLength(IG_REELS_PAGE * 2);

    fireEvent.click(screen.getByRole('button', { name: 'Tampilkan 30 Reels lagi' }));
    expect(items()).toHaveLength(total);
    expect(screen.queryByRole('button', { name: /Reels lagi/ })).toBeNull();
  });

  it('starts from the first page again when the status filter changes', () => {
    const list = [...reels(IG_REELS_PAGE + 10), reel(9999, { status: 'private', views: null })];
    render(<InstagramReels reels={list} detailed />);
    fireEvent.click(screen.getByRole('button', { name: /Reels lagi/ }));
    expect(items()).toHaveLength(list.length);

    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'private' } });
    expect(items()).toHaveLength(1);
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '' } });
    expect(items()).toHaveLength(IG_REELS_PAGE);
  });

  it('links only to Instagram over https', () => {
    const list = [
      reel(1),
      reel(2, { permalink: 'javascript:alert(1)' }),
      reel(3, { permalink: 'http://www.instagram.com/reel/code3/' }),
      reel(4, { permalink: 'https://evil.example/reel/code4/' }),
    ];
    render(<InstagramReels reels={list} detailed />);
    const links = screen.getAllByRole('link');
    expect(links).toHaveLength(1);
    expect(links[0].getAttribute('href')).toBe('https://www.instagram.com/reel/code1/');
    for (const n of [2, 3, 4]) expect(screen.getByText(`@owner${n}`).tagName).toBe('SPAN');
  });
});
