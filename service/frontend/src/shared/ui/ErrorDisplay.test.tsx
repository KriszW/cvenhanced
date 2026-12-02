import { MantineProvider } from '@mantine/core';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { i18next } from '@/shared/i18n';
import { theme } from '@/theme';
import { ApiError } from '../api/errors';
import { ErrorDisplay } from './ErrorDisplay';

const t = i18next.t.bind(i18next);

function show(error: unknown, onRetry?: () => void) {
  return render(
    <MantineProvider theme={theme} env="test">
      <ErrorDisplay error={error} onRetry={onRetry} />
    </MantineProvider>,
  );
}

const notFound = new ApiError({
  kind: 'api',
  httpStatus: 404,
  statusCode: 2003,
  statusName: 'TOKEN_NOT_FOUND',
  traceId: '4bf92f3577b34da6a3ce929d0e0e4736',
});

describe('ErrorDisplay', () => {
  it('shows the text for the status name and a copyable trace id', async () => {
    const user = userEvent.setup();
    show(notFound);
    expect(screen.getByText(t('errors:status.TOKEN_NOT_FOUND'))).toBeInTheDocument();
    expect(screen.getByText('4bf92f3577b34da6a3ce929d0e0e4736')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('error.copyTraceId') }));
    await expect(navigator.clipboard.readText()).resolves.toBe('4bf92f3577b34da6a3ce929d0e0e4736');
  });

  it('speaks the interface language', async () => {
    await i18next.changeLanguage('hu');
    show(notFound);
    expect(screen.getByText(t('errors:status.TOKEN_NOT_FOUND', { lng: 'hu' }))).toBeInTheDocument();
    expect(screen.getByText(t('error.title', { lng: 'hu' }))).toBeInTheDocument();
  });

  it('explains a missing answer and an unexpected error, without a trace id', () => {
    const { unmount } = show(ApiError.network(new TypeError('Failed to fetch')));
    expect(screen.getByText(t('errors:client.NETWORK'))).toBeInTheDocument();
    expect(screen.queryByText(t('error.traceId'))).not.toBeInTheDocument();
    unmount();
    show(new Error('boom'));
    expect(screen.getByText(t('errors:client.UNEXPECTED'))).toBeInTheDocument();
  });

  it('offers to try again', async () => {
    const onRetry = vi.fn();
    const user = userEvent.setup();
    show(new ApiError({ kind: 'http', httpStatus: 502 }), onRetry);
    expect(screen.getByText(t('errors:client.HTTP', { status: 502 }))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('actions.retry') }));
    expect(onRetry).toHaveBeenCalledOnce();
  });
});
