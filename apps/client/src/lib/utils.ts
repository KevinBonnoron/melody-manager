import { type ClassValue, clsx } from 'clsx';
import { twMerge } from 'tailwind-merge';

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export function formatDuration(seconds: number, format: 'short' | 'long' = 'short') {
  const totalSeconds = Math.max(0, Math.floor(seconds));
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const secs = totalSeconds % 60;
  if (format === 'short') {
    if (hours > 0) {
      return `${hours}:${String(minutes).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
    }

    return `${minutes}:${String(secs).padStart(2, '0')}`;
  }

  const parts: string[] = [];
  if (hours) {
    parts.push(`${hours}h`);
  }

  if (minutes) {
    parts.push(`${minutes}min`);
  }

  parts.push(`${secs}sec`);
  return parts.join(' ');
}

export function formatListeningTime(totalSeconds: number): { hours: number; minutes: number } {
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  return { hours, minutes };
}

export function formatMonth(monthString: string, locale: string): string {
  const [year, month] = monthString.split('-').map(Number);
  return new Date(year, month - 1).toLocaleDateString(locale, { month: 'short', year: '2-digit' });
}

export function formatTimeAgo(date: Date): { value: number; unit: 'now' | 'minutes' | 'hours' | 'days' } {
  const diffMs = Date.now() - date.getTime();
  const diffMinutes = Math.floor(diffMs / 60000);
  const diffHours = Math.floor(diffMs / 3600000);
  const diffDays = Math.floor(diffMs / 86400000);
  if (diffMinutes < 1) {
    return { value: 0, unit: 'now' };
  }

  if (diffMinutes < 60) {
    return { value: diffMinutes, unit: 'minutes' };
  }

  if (diffHours < 24) {
    return { value: diffHours, unit: 'hours' };
  }

  return { value: diffDays, unit: 'days' };
}

export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad|iPod/.test(navigator.userAgent);

export function getModifierKey(key: string) {
  return isMac ? `⌘${key.toUpperCase()}` : `Ctrl+${key.toUpperCase()}`;
}

export function afterMenuCloses(open: () => void) {
  requestAnimationFrame(open);
}
