import { Button, FileInput, Group, Paper, Stack, Text, Title } from '@mantine/core';
import { IconUpload } from '@tabler/icons-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router';
import { AiError } from './AiError';
import { maxImportBytes } from './model';
import { useUploadImport } from './mutations';

/** The types the file picker offers; the backend reads the real type from the content. */
const accept =
  '.pdf,.docx,.json,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document,application/json';

/** Choose a CV file and upload it; the review opens at once. */
export function UploadForm() {
  const { t } = useTranslation('cv-import');
  const navigate = useNavigate();
  const upload = useUploadImport();
  const [file, setFile] = useState<File | null>(null);
  const [problem, setProblem] = useState<string | null>(null);

  const submit = async () => {
    if (!file) {
      setProblem(t('upload.required'));
      return;
    }
    if (file.size > maxImportBytes) {
      setProblem(t('upload.tooLarge'));
      return;
    }
    try {
      const created = await upload.mutateAsync(file);
      await navigate(`?import=${created.id}`);
    } catch {
      // shown below from upload.error
    }
  };

  return (
    <Paper withBorder p="md" component="section" aria-labelledby="import-upload-title">
      <Stack gap="sm">
        <Title order={2} size="h4" id="import-upload-title">
          {t('upload.title')}
        </Title>
        <FileInput
          label={t('upload.label')}
          description={t('upload.description')}
          accept={accept}
          clearable
          clearButtonProps={{ 'aria-label': t('upload.clear') }}
          value={file}
          error={problem}
          onChange={(f) => {
            setFile(f);
            setProblem(null);
            upload.reset();
          }}
        />
        <Group>
          <Button leftSection={<IconUpload size={16} aria-hidden />} loading={upload.isPending} onClick={() => void submit()}>
            {t('upload.submit')}
          </Button>
        </Group>
        {upload.error ? <AiError error={upload.error} /> : null}
        <Text size="xs" c="dimmed">
          {t('privacy')}
        </Text>
      </Stack>
    </Paper>
  );
}
