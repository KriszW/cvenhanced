import { Alert, Button, Group, Loader, Paper, Select, Stack, Text, Textarea, TextInput, Title } from '@mantine/core';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/shared/api/errors';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { notify } from '@/shared/ui/notify';
import {
  isWorking,
  lengths,
  paragraphsToText,
  textToParagraphs,
  tones,
  type CoverLetter,
  type CoverLetterLength,
  type CoverLetterTone,
  type Tailoring,
} from '../model';
import { useCreateCoverLetter, useSaveCoverLetter } from '../mutations';
import { useErrorCodeText } from '../hooks';
import { AiError, StatusBadge } from './common';
import { Downloads } from './Downloads';
import { FindingList } from './MatchPanel';

function WriteForm({ id, again }: { id: string; again: boolean }) {
  const { t } = useTranslation('tailoring');
  const create = useCreateCoverLetter(id);
  const [tone, setTone] = useState<CoverLetterTone>('formal');
  const [length, setLength] = useState<CoverLetterLength>('medium');
  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        create.mutate({ tone, length });
      }}
    >
      <Stack gap="sm">
        <Group gap="sm" grow wrap="wrap">
          <Select
            label={t('letter.tone')}
            data={tones.map((value) => ({ value, label: t(`letter.tones.${value}`) }))}
            value={tone}
            allowDeselect={false}
            onChange={(value) => {
              if (value) setTone(value);
            }}
          />
          <Select
            label={t('letter.length')}
            data={lengths.map((value) => ({ value, label: t(`letter.lengths.${value}`) }))}
            value={length}
            allowDeselect={false}
            onChange={(value) => {
              if (value) setLength(value);
            }}
          />
        </Group>
        {create.isError ? <AiError error={create.error} /> : null}
        <Group>
          <Button type="submit" variant={again ? 'default' : 'filled'} loading={create.isPending}>
            {again ? t('letter.writeNew') : t('letter.write')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}

function LetterEditor({ id, letter }: { id: string; letter: CoverLetter }) {
  const { t } = useTranslation('tailoring');
  const save = useSaveCoverLetter(id);
  const content = letter.content;
  const [greeting, setGreeting] = useState(content?.greeting ?? '');
  const [body, setBody] = useState(paragraphsToText(content?.paragraphs ?? []));
  const [closing, setClosing] = useState(content?.closing ?? '');
  const [signature, setSignature] = useState(content?.signature ?? '');
  const conflict = isApiError(save.error) && save.error.statusName === 'COVER_LETTER_REVISION_CONFLICT';
  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        // mutateAsync: the saved revision remounts this editor before mutate's callbacks would run.
        save
          .mutateAsync({ revision: letter.revision, content: { greeting, paragraphs: textToParagraphs(body), closing, signature } })
          .then(() => {
            notify({ message: t('letter.saved') });
          })
          .catch(() => undefined);
      }}
    >
      <Stack gap="sm">
        <TextInput
          label={t('letter.greeting')}
          value={greeting}
          maxLength={200}
          onChange={(e) => {
            setGreeting(e.currentTarget.value);
          }}
        />
        <Textarea
          label={t('letter.paragraphs')}
          value={body}
          autosize
          minRows={8}
          maxRows={30}
          onChange={(e) => {
            setBody(e.currentTarget.value);
          }}
        />
        <Group gap="sm" grow wrap="wrap">
          <TextInput
            label={t('letter.closing')}
            value={closing}
            maxLength={200}
            onChange={(e) => {
              setClosing(e.currentTarget.value);
            }}
          />
          <TextInput
            label={t('letter.signature')}
            value={signature}
            maxLength={100}
            onChange={(e) => {
              setSignature(e.currentTarget.value);
            }}
          />
        </Group>
        {conflict ? (
          <Alert color="red" variant="light">
            <Text size="sm">{t('letter.conflict')}</Text>
          </Alert>
        ) : save.isError ? (
          <ErrorDisplay error={save.error} />
        ) : null}
        <Group>
          <Button type="submit" loading={save.isPending} disabled={textToParagraphs(body).length === 0}>
            {t('letter.save')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}

/** The cover letter of a ready tailoring: write one, follow it, edit it, download it. */
export function CoverLetterPanel({ tailoring }: { tailoring: Tailoring }) {
  const { t } = useTranslation('tailoring');
  const errorText = useErrorCodeText();
  const letter = tailoring.cover_letter;
  const working = isWorking(letter?.status);
  return (
    <Stack gap="md">
      <Paper withBorder p="md" component="section" aria-labelledby="letter-title">
        <Group justify="space-between" mb="xs" wrap="wrap" gap="xs">
          <Title order={2} size="h4" id="letter-title">
            {t('detail.tabs.letter')}
          </Title>
          {letter ? <StatusBadge status={letter.status} /> : null}
        </Group>
        <Text size="sm" mb="sm">
          {t('letter.intro')}
        </Text>
        {working ? (
          <Group gap="sm" role="status">
            <Loader size="sm" aria-hidden />
            <Text size="sm">{t('letter.working')}</Text>
          </Group>
        ) : null}
        {letter?.status === 'failed' ? (
          <Alert color="red" variant="light" mb="sm" title={t('letter.failed')}>
            <Text size="sm">{errorText(letter.error_code)}</Text>
          </Alert>
        ) : null}
        {!working ? <WriteForm id={tailoring.id} again={letter?.content !== undefined} /> : null}
      </Paper>
      {letter?.content ? (
        <Paper withBorder p="md" component="section" aria-labelledby="letter-edit">
          <Title order={2} size="h4" id="letter-edit" mb="sm">
            {t('letter.editTitle')}
          </Title>
          <Stack gap="md">
            <LetterEditor key={`${tailoring.id}-${String(letter.revision)}`} id={tailoring.id} letter={letter} />
            <Downloads id={tailoring.id} kind="letter" />
          </Stack>
        </Paper>
      ) : null}
      {letter?.honesty_report && letter.honesty_report.rejected_changes.length > 0 ? (
        <Paper withBorder p="md" component="section" aria-labelledby="letter-honesty">
          <Title order={2} size="h4" id="letter-honesty" mb="sm">
            {t('honesty.letterTitle')}
          </Title>
          <FindingList findings={letter.honesty_report.rejected_changes} id="letter-honesty" />
        </Paper>
      ) : null}
    </Stack>
  );
}
