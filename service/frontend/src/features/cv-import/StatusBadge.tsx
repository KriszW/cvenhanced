import { Badge } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';

const colors: Record<Schemas['CvImportStatus'], string> = {
  pending: 'blue',
  ready: 'accent',
  failed: 'red',
  applied: 'brand',
  discarded: 'gray',
};

/** An import's status; the text always names it (the colour only helps). */
export function StatusBadge({ status }: { status: Schemas['CvImportStatus'] }) {
  const { t } = useTranslation('cv-import');
  return (
    <Badge variant="light" color={colors[status]} style={{ flexShrink: 0 }}>
      {t(`status.${status}`)}
    </Badge>
  );
}

/** Where an import came from when it is not a file: the owner's profile, read by the extension. */
export function SourceBadge() {
  const { t } = useTranslation('cv-import');
  return (
    <Badge size="sm" variant="outline" color="brand" tt="none" style={{ flexShrink: 0 }} data-testid="import-source">
      {t('format.linkedin_profile')}
    </Badge>
  );
}
