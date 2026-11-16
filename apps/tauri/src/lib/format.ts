export function duration(value: number): string {
  const seconds = Math.max(0, Math.floor(value));
  return `${Math.floor(seconds / 60)
    .toString()
    .padStart(2, '0')}:${(seconds % 60).toString().padStart(2, '0')}`;
}
export function remoteName(uri: string): string {
  const display = uri.match(/^\s*"?([^"<]+)"?\s*</)?.[1]?.trim();
  const label =
    display ||
    uri
      .replace(/^sips?:/i, '')
      .replace(/[<>]/g, '')
      .split('@')[0] ||
    uri;
  return Array.from(label.replace(/[\x00-\x1f\x7f-\x9f\u202a-\u202e\u2066-\u2069]/g, '').trim())
    .slice(0, 64)
    .join('');
}
export function initials(name: string): string {
  return (
    name
      .trim()
      .split(/\s+/)
      .map((x) => Array.from(x)[0] ?? '')
      .slice(0, 2)
      .join('')
      .toUpperCase() || '?'
  );
}
export function sanitizePaste(text: string): string {
  const clean = text.replace(/[\x00-\x1f\x7f]/g, '').trim();
  return /^[+\d\s().\-#*]+$/.test(clean) ? clean.replace(/[\s().\-]/g, '') : clean;
}
export function timestamp(value: number, locale = 'en'): string {
  if (!Number.isFinite(value) || value <= 0) return '—';
  return new Intl.DateTimeFormat(locale, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date(value * 1000));
}
