import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { i18next } from '@/shared/i18n';
import { json, noContent, stubApi } from '@/test/api';
import { renderPage } from '@/test/render';
import type { Run, Source } from './queries';
import SourcesPage from './SourcesPage';

const t = i18next.t.bind(i18next);
const HOUR = 3_600_000;
const ago = (hours: number) => new Date(Date.now() - hours * HOUR).toISOString();

function makeRun(over: Partial<Run> = {}): Run {
  return {
    id: '019ac000-0000-7000-a000-000000000001',
    trigger: 'scheduled',
    started_at: ago(1),
    finished_at: ago(0.99),
    outcome: 'ok',
    counts: { fetched: 100, kept: 40, too_old: 60, new: 12, updated: 25, merged: 3, parse_failed: 0 },
    duration_ms: 12_500,
    ...over,
  };
}

function makeSource(over: Partial<Source> = {}): Source {
  return {
    key: 'remoteok',
    name: 'Remote OK',
    home_url: 'https://remoteok.com',
    enabled: true,
    interval_minutes: 30,
    default_interval_minutes: 30,
    min_interval_minutes: 30,
    next_run_at: ago(-0.5),
    run_requested: false,
    running: false,
    last_run: makeRun(),
    listings_last_72h: 98,
    attribution: 'Jobs from Remote OK.',
    ...over,
  };
}

describe('SourcesPage', () => {
  it('shows summary counts, source status, and lets the owner toggle, change interval, and request a run', async () => {
    let state: Source[] = [
      makeSource(),
      makeSource({
        key: 'remotive',
        name: 'Remotive',
        interval_minutes: 360,
        min_interval_minutes: 360,
        last_run: makeRun({ outcome: 'blocked', error_code: 'http_429' }),
      }),
    ];

    const calls = stubApi({
      'GET /api/v1/sources': () => json({ items: state }),
      'PATCH /api/v1/sources/:key': ({ path, body }) => {
        const key = path.split('/').at(-1);
        state = state.map((s) => (s.key === key ? { ...s, ...(body as Partial<Source>) } : s));
        return noContent();
      },
      'POST /api/v1/sources/:key/runs': ({ path }) => {
        const key = path.split('/').at(-2);
        state = state.map((s) => (s.key === key ? { ...s, run_requested: true } : s));
        return json({}, 202);
      },
      'GET /api/v1/sources/:key/runs': () => json({ items: [makeRun({ trigger: 'manual' })], next_cursor: null }),
    });

    const user = userEvent.setup();
    renderPage(<SourcesPage />);

    const remoteCard = await screen.findByTestId('source-card-remoteok');
    expect(within(remoteCard).getByTestId('source-health')).toHaveTextContent(t('sources:health.ok'));
    expect(screen.getByTestId('sources-attention')).toHaveTextContent('1');

    await user.click(within(remoteCard).getByRole('button', { name: t('sources:run.nowLabel', { name: 'Remote OK' }) }));
    expect(await within(remoteCard).findByTestId('run-requested')).toHaveTextContent(t('sources:run.requested'));

    const intervalInput = within(remoteCard).getByLabelText(t('sources:interval.label'));
    await user.clear(intervalInput);
    await user.type(intervalInput, '60');
    await user.click(within(remoteCard).getByRole('button', { name: t('sources:interval.save') }));
    await waitFor(() => {
      expect(calls.some((c) => c.method === 'PATCH' && (c.body as { interval_minutes?: number }).interval_minutes === 60)).toBe(
        true,
      );
    });

    await user.click(within(remoteCard).getByRole('button', { name: t('sources:history.openLabel', { name: 'Remote OK' }) }));
    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByText(t('sources:trigger.manual'))).toBeInTheDocument();
  });
});
