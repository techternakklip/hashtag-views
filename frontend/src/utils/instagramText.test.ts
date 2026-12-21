import { describe, expect, it } from 'vitest';
import { igStopReasonText } from './instagramText';

describe('igStopReasonText', () => {
  it('tells a server error (the platform answered 500) apart from a network failure', () => {
    const server = igStopReasonText('server_error', 'facebook');
    expect(server.reason).toBe('Facebook menolak permintaan (error 500), padahal koneksi internet aman.');
    expect(server.next).toContain('FB_SESSION_COOKIE');
    expect(server.next).not.toContain('koneksi internet');

    const network = igStopReasonText('unreachable', 'facebook');
    expect(network.reason).toBe('Facebook tidak bisa dihubungi.');
    expect(network.next).toContain('koneksi internet');
  });

  it('names the Instagram cookie for an Instagram server error', () => {
    const server = igStopReasonText('server_error', 'instagram');
    expect(server.reason).toContain('Instagram menolak permintaan');
    expect(server.next).toContain('IG_SESSION_COOKIE');
  });
});
