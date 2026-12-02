/** The days before a deadline offered as choices (0: on the day); a saved other day is offered too. */
export const offeredDays = [0, 1, 2, 3, 5, 7, 14] as const;
/** At most this many deadline reminders (the API's limit). */
export const maxDeadlineReminders = 3;
/** A follow-up comes this many days after applying, at the least and at the most. */
export const followUpRange = { min: 1, max: 60 } as const;

/** Every IANA time zone this browser knows, with UTC and the saved one, sorted. */
export function timeZones(saved: string): string[] {
  const known = typeof Intl.supportedValuesOf === 'function' ? Intl.supportedValuesOf('timeZone') : [];
  return [...new Set([...known, 'UTC', saved])].sort();
}

/** This browser's time zone, or null when it cannot tell. */
export function browserTimeZone(): string | null {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
  } catch {
    return null;
  }
}

/** The day choices: the offered ones and the saved ones, smallest first. */
export function dayChoices(saved: readonly number[]): number[] {
  return [...new Set<number>([...offeredDays, ...saved])].sort((a, b) => a - b);
}

/** A follow-up day count from the input, or null when it is not a whole number in the range. */
export function followUpDaysOf(value: number | string): number | null {
  const n = typeof value === 'number' ? value : Number(value.trim());
  return Number.isInteger(n) && n >= followUpRange.min && n <= followUpRange.max ? n : null;
}
