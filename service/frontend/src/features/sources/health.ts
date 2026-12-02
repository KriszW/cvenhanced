import type { Source } from './queries';

export type Health = 'off' | 'running' | 'none' | 'ok' | 'partial' | 'failed' | 'blocked';

export function healthOf(source: Source): Health {
  if (!source.enabled) return 'off';
  if (source.running) return 'running';
  if (source.last_run === undefined) return 'none';
  return source.last_run.outcome ?? 'running';
}

export const healthColor: Record<Health, string> = {
  off: 'gray',
  running: 'blue',
  none: 'gray',
  ok: 'brand',
  partial: 'accent',
  failed: 'red',
  blocked: 'accent',
};

export function needsAttention(health: Health): boolean {
  return health === 'partial' || health === 'failed' || health === 'blocked';
}
