import { describe, expect, it } from 'vitest';
import enManifest from '../../../public/_locales/en/messages.json';
import huManifest from '../../../public/_locales/hu/messages.json';
import en from './locales/en.json';
import hu from './locales/hu.json';

function keys(value: unknown, prefix = ''): string[] {
  if (typeof value !== 'object' || value === null) return [prefix];
  return Object.entries(value).flatMap(([key, child]) => keys(child, prefix === '' ? key : `${prefix}.${key}`));
}

function leaves(value: unknown): string[] {
  if (typeof value === 'string') return [value];
  if (typeof value !== 'object' || value === null) return [];
  return Object.values(value).flatMap(leaves);
}

describe('message files', () => {
  it('have the same keys in English and Hungarian', () => {
    expect(keys(hu).sort()).toEqual(keys(en).sort());
  });

  it('have no empty texts', () => {
    expect([...leaves(en), ...leaves(hu)].filter((text) => text.trim() === '')).toEqual([]);
  });

  it('use the same placeholders in both languages', () => {
    const placeholders = (text: string) => (text.match(/\{\{\w+\}\}/g) ?? []).sort();
    const enKeys = keys(en);
    for (const key of enKeys) {
      const get = (root: unknown) => key.split('.').reduce<unknown>((node, part) => (node as Record<string, unknown>)[part], root) as string;
      expect(placeholders(get(hu)), key).toEqual(placeholders(get(en)));
    }
  });

  it('give the manifest (chrome.i18n) the same keys in both languages, and a badge that fits', () => {
    expect(Object.keys(huManifest).sort()).toEqual(Object.keys(enManifest).sort());
    expect(enManifest.badgeJob.message.length).toBeLessThanOrEqual(4);
    expect(huManifest.badgeJob.message.length).toBeLessThanOrEqual(4);
  });
});
