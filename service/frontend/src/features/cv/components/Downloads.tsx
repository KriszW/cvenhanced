import { Button, Group, Text } from '@mantine/core';
import { IconDownload, IconFileTypePdf } from '@tabler/icons-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AppModal } from '@/shared/ui/AppModal';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { fetchCvFile, type ExportFormat } from '../queries';

export interface DownloadsProps {
  /** Saves pending changes first; false when they cannot be saved. */
  flush: () => Promise<boolean>;
  compact?: boolean;
}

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

/** Download PDF / DOCX and the PDF preview (a blob: URL in a frame, which the app's CSP allows). */
export function Downloads({ flush, compact }: DownloadsProps) {
  const { t } = useTranslation('cv');
  const [busy, setBusy] = useState<ExportFormat | 'preview' | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [pdfUrl, setPdfUrl] = useState<string | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);

  useEffect(
    () => () => {
      if (pdfUrl) URL.revokeObjectURL(pdfUrl);
    },
    [pdfUrl],
  );

  const run = async (kind: ExportFormat | 'preview') => {
    setBusy(kind);
    setError(null);
    try {
      await flush();
      const file = await fetchCvFile(kind === 'preview' ? 'pdf' : kind);
      if (kind === 'preview') {
        setPdfUrl(URL.createObjectURL(file.blob));
      } else {
        saveFile(file.blob, file.filename);
      }
    } catch (e) {
      setError(e);
    } finally {
      setBusy(null);
    }
  };

  return (
    <>
      <Group gap="xs" wrap="wrap">
        <Button
          size={compact ? 'xs' : 'sm'}
          leftSection={<IconDownload size={16} aria-hidden />}
          loading={busy === 'pdf'}
          disabled={busy !== null}
          onClick={() => void run('pdf')}
        >
          {t('actions.downloadPdf')}
        </Button>
        <Button
          size={compact ? 'xs' : 'sm'}
          variant="default"
          leftSection={<IconDownload size={16} aria-hidden />}
          loading={busy === 'docx'}
          disabled={busy !== null}
          onClick={() => void run('docx')}
        >
          {t('actions.downloadDocx')}
        </Button>
        <Button
          size={compact ? 'xs' : 'sm'}
          variant="default"
          leftSection={<IconFileTypePdf size={16} aria-hidden />}
          loading={busy === 'preview'}
          disabled={busy !== null}
          onClick={() => {
            setPreviewOpen(true);
            void run('preview');
          }}
        >
          {t('actions.pdfPreview')}
        </Button>
      </Group>
      {error && !previewOpen ? (
        <>
          <Text size="sm" mt="xs">
            {t('download.failed')}
          </Text>
          <ErrorDisplay error={error} />
        </>
      ) : null}
      <AppModal
        opened={previewOpen}
        onClose={() => {
          setPreviewOpen(false);
          setPdfUrl(null);
          setError(null);
        }}
        title={t('preview.pdfTitle')}
        size="xl"
      >
        {busy === 'preview' ? <LoadingState /> : null}
        {error ? <ErrorDisplay error={error} /> : null}
        {pdfUrl ? (
          <iframe
            title={t('preview.pdfFrameTitle')}
            src={pdfUrl}
            style={{ border: 0, width: '100%', height: '75vh' }}
          />
        ) : null}
      </AppModal>
    </>
  );
}
