import { cleanup, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { installFakeChrome } from '../../test/chrome';
import { renderPage } from '../../test/render';
import { ExtensionError, type SentView } from '../shared/messages';
import { SentNotice } from './SentNotice';
import type { Sent } from './useSent';

const BACKEND = 'http://localhost:8480';
const LISTING_ID = '0193b3a4-6f3e-7c2a-9d1e-5b8f0c7a2e42';

function makeSent(data: SentView | null, overrides: Partial<Sent> = {}): Sent {
  return {
    data,
    busy: null,
    actionError: null,
    undo: vi.fn(),
    accept: vi.fn(),
    dismiss: vi.fn(),
    ...overrides,
  };
}

beforeEach(() => {
  installFakeChrome();
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('SentNotice', () => {
  it('renders nothing when there is no outcome', async () => {
    const { container } = await renderPage(<SentNotice sent={makeSent({ tabId: 5, paired: true, autoApplied: true, outcome: null })} />);
    expect(container.querySelector('[data-testid]')).toBeNull();
  });

  it('shows an automatically marked listing with Undo, Open tracker and minimal hint, and handles undone', async () => {
    const sent = makeSent({
      tabId: 5,
      paired: true,
      autoApplied: true,
      outcome: {
        kind: 'marked',
        listingId: LISTING_ID,
        title: 'Senior Go Engineer',
        company: 'Example Systems Kft.',
        appliedAt: '2026-11-28T10:00:00Z',
        auto: true,
        minimal: true,
        undone: false,
        trackerUrl: `${BACKEND}/jobs?listing=${LISTING_ID}`,
      },
    });
    await renderPage(<SentNotice sent={sent} />);

    const card = within(screen.getByTestId('sent-marked'));
    expect(card.getByText('Marked as applied')).toBeInTheDocument();
    expect(card.getByText('Senior Go Engineer at Example Systems Kft.')).toBeInTheDocument();
    expect(card.getByTestId('sent-applied-on')).toHaveTextContent(/added automatically/);
    expect(card.getByText(/The application page said little about the job/)).toBeInTheDocument();
    expect(card.getByRole('link', { name: 'Open in the tracker' })).toHaveAttribute('href', `${BACKEND}/jobs?listing=${LISTING_ID}`);

    await userEvent.click(card.getByRole('button', { name: 'Undo' }));
    expect(sent.undo).toHaveBeenCalledTimes(1);

    cleanup();
    await renderPage(
      <SentNotice
        sent={makeSent({
          tabId: 5,
          paired: true,
          autoApplied: true,
          outcome: {
            kind: 'marked',
            listingId: LISTING_ID,
            title: 'Senior Go Engineer',
            company: '',
            appliedAt: '2026-11-28T10:00:00Z',
            auto: true,
            minimal: false,
            undone: true,
            trackerUrl: `${BACKEND}/jobs?listing=${LISTING_ID}`,
          },
        })}
      />,
    );
    expect(screen.getByText('Undone')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Undo' })).not.toBeInTheDocument();
  });

  it('shows the suggestion with Mark as applied, Not now, auto-off note and error feedback', async () => {
    const sent = makeSent(
      {
        tabId: 5,
        paired: true,
        autoApplied: false,
        outcome: {
          kind: 'suggested',
          title: 'Backend Developer',
          company: 'Nordic Pay',
          sentAt: '2026-11-28T10:00:00Z',
        },
      },
      { actionError: new ExtensionError('network') },
    );
    await renderPage(<SentNotice sent={sent} />);

    const card = within(screen.getByTestId('sent-suggestion'));
    expect(card.getByText('Did you just apply?')).toBeInTheDocument();
    expect(card.getByText('Backend Developer at Nordic Pay')).toBeInTheDocument();
    expect(card.getByText(/Adding sent applications automatically is off in the settings/)).toBeInTheDocument();
    expect(card.getByTestId('sent-error')).toBeInTheDocument();

    await userEvent.click(card.getByRole('button', { name: 'Mark as applied' }));
    expect(sent.accept).toHaveBeenCalledTimes(1);
    await userEvent.click(card.getByRole('button', { name: 'Not now' }));
    expect(sent.dismiss).toHaveBeenCalledTimes(1);
  });

  it('speaks Hungarian', async () => {
    await renderPage(
      <SentNotice
        sent={makeSent({
          tabId: 5,
          paired: true,
          autoApplied: true,
          outcome: {
            kind: 'marked',
            listingId: LISTING_ID,
            title: 'Go fejlesztő',
            company: 'Példa Kft.',
            appliedAt: '2026-11-28T10:00:00Z',
            auto: true,
            minimal: false,
            undone: false,
            trackerUrl: `${BACKEND}/jobs?listing=${LISTING_ID}`,
          },
        })}
      />,
      'hu',
    );
    expect(screen.getByText('Jelentkezettnek jelölve')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Visszavonás' })).toBeInTheDocument();
  });
});
