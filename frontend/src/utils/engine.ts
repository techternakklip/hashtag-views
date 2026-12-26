import type { EnginePlatform, Platform } from '../types';

export function isEnginePlatform(platform: Platform): platform is EnginePlatform {
  return platform === 'instagram' || platform === 'facebook';
}

export function ownerText(platform: EnginePlatform, owner: string): string {
  return platform === 'instagram' ? `@${owner}` : owner;
}

export function viewsText(views: number, rounded: boolean | undefined, format: (n: number) => string): string {
  return rounded ? `≈${format(views)}` : format(views);
}
