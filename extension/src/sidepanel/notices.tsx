import { Alert, Anchor, Stack, Text } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import { apiStatusOf, useErrorText } from '../shared/ui/app';

/** AI is not set up on the backend: what that means here and how to set it up. */
export function AiNotConfigured({ backendUrl, purpose }: { backendUrl: string; purpose: 'tailor' | 'extract' }) {
  const { t } = useTranslation();
  return (
    <Alert color="accent" variant="light" title={t('panel.ai.notConfiguredTitle')} data-testid="ai-not-configured">
      <Stack gap={4}>
        <Text size="sm">{purpose === 'tailor' ? t('panel.ai.tailorNeedsAi') : t('panel.ai.extractNeedsAi')}</Text>
        <Text size="sm">{t('panel.ai.howTo')}</Text>
        <Anchor href={`${backendUrl}/about`} target="_blank" rel="noopener noreferrer" size="sm" c="inherit" underline="always" fw={600}>
          {t('panel.ai.openAbout')}
        </Anchor>
      </Stack>
    </Alert>
  );
}

/** Tailoring starts from the main CV, which is not saved yet. */
export function MainCvMissing({ backendUrl }: { backendUrl: string }) {
  const { t } = useTranslation();
  return (
    <Alert color="accent" variant="light" data-testid="main-cv-missing">
      <Stack gap={4}>
        <Text size="sm">{t('panel.cv.mainCvMissing')}</Text>
        <Anchor href={`${backendUrl}/cv`} target="_blank" rel="noopener noreferrer" size="sm" c="inherit" underline="always" fw={600}>
          {t('panel.cv.openCvEditor')}
        </Anchor>
      </Stack>
    </Alert>
  );
}

/** A failed action: AI and main-CV problems get their own help, anything else its text. */
export function ActionError({ error, backendUrl, purpose }: { error: unknown; backendUrl: string; purpose: 'tailor' | 'extract' }) {
  const errorText = useErrorText();
  const status = apiStatusOf(error);
  if (status === 'AI_NOT_CONFIGURED') return <AiNotConfigured backendUrl={backendUrl} purpose={purpose} />;
  if (status === 'TAILORING_MAIN_CV_MISSING') return <MainCvMissing backendUrl={backendUrl} />;
  return (
    <Alert color="red" variant="light" role="alert">
      {errorText(error)}
    </Alert>
  );
}
