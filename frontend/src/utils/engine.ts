import type { EnginePlatform, Platform } from '../types';

export function isEnginePlatform(platform: Platform): platform is EnginePlatform {
  return platform === 'instagram' || platform === 'facebook';
}

/** How an owner is written: Instagram usernames get "@", Facebook names do not. */
export function ownerText(platform: EnginePlatform, owner: string): string {
  return platform === 'instagram' ? `@${owner}` : owner;
}

/** A view count, with "≈" when the platform rounds it (Facebook). */
export function viewsText(views: number, rounded: boolean | undefined, format: (n: number) => string): string {
  return rounded ? `≈${format(views)}` : format(views);
}
