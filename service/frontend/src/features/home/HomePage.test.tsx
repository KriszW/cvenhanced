import { screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { i18next } from '@/shared/i18n';
import { createFormatters } from '@/shared/i18n/format';
import { json, owner, stubApi } from '@/test/api';
import { renderPage } from '@/test/render';
import { homeCards } from './cards';
import HomePage from './HomePage';

const t = i18next.t.bind(i18next);

function cv(isSample: boolean) {
  return {
    document: {},
    revision: isSample ? 0 : 3,
    updated_at: isSample ? null : '2026-11-28T09:15:00Z',
    is_sample: isSample,
  };
}

describe('HomePage', () => {
  it('greets the owner by name and links every card to its page', async () => {
    stubApi({ 'GET /api/v1/me': () => json(owner), 'GET /api/v1/cv': () => json(cv(false)) });
    renderPage(<HomePage />);
    expect(await screen.findByRole('heading', { level: 1, name: t('home:greetingNamed', { name: 'Alex Example' }) })).toBeInTheDocument();
    const cards = screen.getAllByRole('article');
    expect(cards).toHaveLength(homeCards.length);
    expect(homeCards.every((card) => card.status === 'ready')).toBe(true);
    for (const card of homeCards) {
      const title = t(`home:cards.${card.key}.title`);
      const article = screen.getByRole('heading', { level: 2, name: title }).closest('article')!;
      const action = card.action ? t(`home:${card.action}`) : t('home:open', { name: title });
      expect(within(article).getByRole('link', { name: action })).toHaveAttribute('href', card.path);
      expect(within(article).queryByText(t('status.coming-soon'))).not.toBeInTheDocument();
    }
    const extension = screen.getByRole('heading', { level: 2, name: t('home:cards.extension.title') }).closest('article')!;
    expect(within(extension).getByRole('link', { name: t('home:pairExtension') })).toHaveAttribute('href', '/settings');
    const mainCv = screen.getByRole('heading', { level: 2, name: t('home:cards.mainCv.title') }).closest('article')!;
    const time = createFormatters('en').dateTime('2026-11-28T09:15:00Z');
    expect(await within(mainCv).findByText(t('home:mainCvUpdated', { time }))).toBeInTheDocument();
    expect(within(mainCv).getByRole('link')).toHaveAttribute('href', '/cv');
  });

  it('says when the main CV is still the sample, and greets without a name until the owner sets one', async () => {
    stubApi({ 'GET /api/v1/me': () => json({ ...owner, display_name: '' }), 'GET /api/v1/cv': () => json(cv(true)) });
    renderPage(<HomePage />);
    expect(await screen.findByRole('heading', { level: 1, name: t('home:greeting') })).toBeInTheDocument();
    expect(await screen.findByText(t('home:mainCvSample'))).toBeInTheDocument();
  });
});
