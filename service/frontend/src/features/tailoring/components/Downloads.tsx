import { Button, Group, Stack, Text } from '@mantine/core';
import { IconDownload } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { fetchExport, type ExportFormat, type ExportKind } from '../queries';

function saveFile(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => {
    URL.revokeObjectURL(url);
  }, 10_000);
}

/** Download the tailored CV (its cover letter, an interview preparation) as PDF and DOCX, under the backend's name. */
export function Downloads({ id, kind, disabled, version }: { id: string; kind: ExportKind; disabled?: boolean; version?: number }) {
  const { t } = useTranslation('tailoring');
  const [busy, setBusy] = useState<ExportFormat | null>(null);
  const [error, setError] = useState<unknown>(null);
  const run = async (format: ExportFormat) => {
    setBusy(format);
    setError(null);
    try {
      const file = await fetchExport(id, kind, format, version);
      saveFile(file.blob, file.filename);
    } catch (e) {
      setError(e);
    } finally {
      setBusy(null);
    }
  };
  return (
    <Stack gap="xs">
      <Group gap="xs" wrap="wrap">
        <Button
          leftSection={<IconDownload size={16} aria-hidden />}
          loading={busy === 'pdf'}
          disabled={disabled === true || busy !== null}
          onClick={() => void run('pdf')}
        >
          {t('downloads.pdf')}
        </Button>
        <Button
          variant="default"
          leftSection={<IconDownload size={16} aria-hidden />}
          loading={busy === 'docx'}
          disabled={disabled === true || busy !== null}
          onClick={() => void run('docx')}
        >
          {t('downloads.docx')}
        </Button>
      </Group>
      {error ? (
        <>
          <Text size="sm">{t('downloads.failed')}</Text>
          <ErrorDisplay error={error} />
        </>
      ) : null}
    </Stack>
  );
}
