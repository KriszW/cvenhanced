import { Box, Stack, Text } from '@mantine/core';
import { useElementSize } from '@mantine/hooks';
import { useTranslation } from 'react-i18next';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { useCvPreview } from '../queries';

// The preview page's own width: the paper (A4 794 px, Letter 816 px at 96 dpi) and the desk around it.
const pageWidthPx = { A4: 794, Letter: 816 } as const;
const deskPx = 48;

export interface PreviewPaneProps {
  revision: number;
  pageSize: 'A4' | 'Letter';
  /** Height of the pane in CSS pixels. */
  height: number;
}

/**
 * The saved CV's HTML in a sandboxed srcdoc frame (no scripts, no same-origin access): the app's
 * proxy forbids framing any /api answer, so the page is fetched and handed over as srcdoc. The
 * frame keeps the paper's real width and is scaled down to fit the pane.
 */
export function PreviewPane({ revision, pageSize, height }: PreviewPaneProps) {
  const { t } = useTranslation('cv');
  const preview = useCvPreview(revision);
  const { ref, width } = useElementSize();
  const natural = pageWidthPx[pageSize] + deskPx;
  const scale = width > 0 ? Math.min(1, width / natural) : 1;

  return (
    <Stack gap="xs">
      <Text size="xs" c="dimmed">
        {t('preview.note')}
      </Text>
      <Box ref={ref} style={{ height, overflow: 'hidden', borderRadius: 'var(--mantine-radius-md)' }}>
        {preview.isPending ? <LoadingState /> : null}
        {preview.isError ? <ErrorDisplay error={preview.error} onRetry={() => void preview.refetch()} /> : null}
        {preview.data !== undefined ? (
          <iframe
            title={t('preview.frameTitle')}
            sandbox=""
            srcDoc={preview.data}
            data-revision={revision}
            style={{
              border: 0,
              width: natural,
              height: height / scale,
              transform: `scale(${String(scale)})`,
              transformOrigin: 'top left',
              display: 'block',
            }}
          />
        ) : null}
      </Box>
    </Stack>
  );
}
