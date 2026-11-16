import type { OwnAvailability } from './types';

export type ContactPresence = 'unknown' | 'available' | 'busy' | 'away' | 'offline';
export const availabilityValues: OwnAvailability[] = [
  'available',
  'busy',
  'away',
  'do_not_disturb',
];
const labels = {
  en: {
    available: 'Available',
    busy: 'Busy',
    away: 'Away',
    do_not_disturb: 'Do not disturb',
    offline: 'Offline',
    unknown: 'Unknown',
    availability: 'My availability',
    selected: 'Selected availability',
    connected: 'Connected',
    disconnected: 'Not connected',
  },
  fr: {
    available: 'Disponible',
    busy: 'Occupé',
    away: 'Absent',
    do_not_disturb: 'Ne pas déranger',
    offline: 'Hors ligne',
    unknown: 'Inconnu',
    availability: 'Ma disponibilité',
    selected: 'Disponibilité choisie',
    connected: 'Connecté',
    disconnected: 'Non connecté',
  },
} as const;
export function presenceText(key: keyof typeof labels.en, language: string): string {
  return labels[language === 'fr' ? 'fr' : 'en'][key];
}
export function contactPresence(value: string): ContactPresence {
  const normalized = value.toLowerCase();
  return ['available', 'busy', 'away', 'offline'].includes(normalized)
    ? (normalized as ContactPresence)
    : 'unknown';
}
export function isOwnAvailability(value: string | null): value is OwnAvailability {
  return availabilityValues.includes(value as OwnAvailability);
}
