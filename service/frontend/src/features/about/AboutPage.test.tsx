import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { i18next } from '@/shared/i18n';
import { apiError, json, stubApi } from '@/test/api';
import { renderPage } from '@/test/render';
import AboutPage from './AboutPage';

const t = i18next.t.bind(i18next);
const info = {
  name: 'cvenhanced',
  version: '0.1.0',
  commit: 'abc1234',
  env: 'local',
  login_enabled: false,
  owner_mode: true,
  ai_configured: false,
  ai_provider: null,
};

describe('AboutPage', () => {
  it('shows the backend’s version, commit and environment', async () => {
    stubApi({ 'GET /api/v1/info': () => json(info) });
    renderPage(<AboutPage />);
    expect(await screen.findByText('abc1234')).toBeInTheDocument();
    expect(screen.getByText('0.1.0')).toBeInTheDocument();
    expect(screen.getByText('local')).toBeInTheDocument();
    expect(screen.getByRole('rowheader', { name: t('about:environment') })).toBeInTheDocument();
    expect(screen.getByText(t('about:signInOff'))).toBeInTheDocument();
  });

  it('says AI is not configured and how to turn it on', async () => {
    stubApi({ 'GET /api/v1/info': () => json(info) });
    renderPage(<AboutPage />);
    expect(await screen.findByText(t('about:aiNotConfigured'))).toBeInTheDocument();
    expect(screen.getByText(t('about:aiHint'))).toBeInTheDocument();
  });

  it('names the AI provider when one is configured, without the hint', async () => {
    stubApi({ 'GET /api/v1/info': () => json({ ...info, ai_configured: true, ai_provider: 'anthropic' }) });
    renderPage(<AboutPage />);
    expect(await screen.findByText(t('about:aiConfiguredWith', { provider: 'anthropic' }))).toBeInTheDocument();
    expect(screen.queryByText(t('about:aiHint'))).not.toBeInTheDocument();
  });

  it('shows the error and tries again on request', async () => {
    let fail = true;
    stubApi({ 'GET /api/v1/info': () => (fail ? apiError('UNAVAILABLE', 1503, 503, 'trace-info') : json(info)) });
    const user = userEvent.setup();
    renderPage(<AboutPage />);
    expect(await screen.findByText(t('errors:status.UNAVAILABLE'))).toBeInTheDocument();
    fail = false;
    await user.click(screen.getByRole('button', { name: t('actions.retry') }));
    expect(await screen.findByText('abc1234')).toBeInTheDocument();
  });
});
