import { describe, expect, it } from 'vitest';
import { sharedMessages } from '@/shared/i18n';
import { features } from './registry';

function keys(value: unknown, prefix = ''): string[] {
  if (typeof value !== 'object' || value === null) return [prefix];
  return Object.entries(value).flatMap(([k, v]) => keys(v, prefix ? `${prefix}.${k}` : k));
}

function leaves(value: unknown): unknown[] {
  if (typeof value !== 'object' || value === null) return [value];
  return Object.values(value).flatMap(leaves);
}

const namespaces: [string, unknown, unknown, unknown][] = [
  ['common', sharedMessages.en.common, sharedMessages.hu.common, sharedMessages.de.common],
  ['errors', sharedMessages.en.errors, sharedMessages.hu.errors, sharedMessages.de.errors],
  ...features.map((f): [string, unknown, unknown, unknown] => [f.id, f.messages.en, f.messages.hu, f.messages.de]),
];

describe('message files', () => {
  it.each(namespaces)('%s: en, hu and de have the same keys', (_ns, en, hu, de) => {
    const enKeys = keys(en).sort();
    expect(keys(hu).sort()).toEqual(enKeys);
    expect(keys(de).sort()).toEqual(enKeys);
  });

  it.each(namespaces)('%s: every text is a non-empty string', (_ns, en, hu, de) => {
    for (const text of [...leaves(en), ...leaves(hu), ...leaves(de)]) {
      expect(typeof text).toBe('string');
      expect((text as string).trim()).not.toBe('');
    }
  });

  it.each(namespaces)('%s: hu and de keep the interpolation variables of en', (_ns, en, hu, de) => {
    const vars = (text: unknown) => [...String(text).matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]).sort();
    const enKeys = keys(en);
    const get = (obj: unknown, path: string) =>
      path.split('.').reduce<unknown>((o, k) => (o as Record<string, unknown>)[k], obj);
    for (const key of enKeys) {
      expect(vars(get(hu, key)), `hu:${key}`).toEqual(vars(get(en, key)));
      expect(vars(get(de, key)), `de:${key}`).toEqual(vars(get(en, key)));
    }
  });
});
