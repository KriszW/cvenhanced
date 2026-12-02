import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { meQueryKey } from '@/shared/auth/queries';
import { applyLocale } from '@/shared/i18n';
import { reminderSettingsKey, tokensQueryKey } from './queries';

export interface ProfileInput {
  display_name: string;
  locale: Schemas['Locale'];
}

/** PATCH /api/v1/me; the new language applies at once. */
export function useUpdateProfile() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: ProfileInput) => call(api.PATCH('/api/v1/me', { body: input })),
    onSuccess: async (_data, input) => {
      await applyLocale(input.locale);
      await queryClient.invalidateQueries({ queryKey: meQueryKey });
    },
  });
}

/** POST /api/v1/tokens: the answer is the only time the token's secret is seen. */
export function useCreateToken() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => call(api.POST('/api/v1/tokens', { body: { name } })),
    // The answer holds the secret: drop it from the cache as soon as nothing shows it.
    gcTime: 0,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: tokensQueryKey }),
  });
}

/** DELETE /api/v1/tokens/{id}. */
export function useRevokeToken() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => call(api.DELETE('/api/v1/tokens/{id}', { params: { path: { id } } })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: tokensQueryKey }),
  });
}

/** PUT /api/v1/jobs/reminder-settings. */
export function useSaveReminderSettings() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: Schemas['ReminderSettings']) => call(api.PUT('/api/v1/jobs/reminder-settings', { body })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: reminderSettingsKey }),
  });
}
