import { Anchor, Badge, Button, Checkbox, Group, Paper, Select, Stack, Text, Title } from '@mantine/core';
import { IconSparkles } from '@tabler/icons-react';
import { useState, type JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router';
import { isApiError } from '@/shared/api/errors';
import { AiError } from './components/common';
import { useDate, useLanguageName } from './hooks';
import { defaultTargetPages, tailoringLanguages, tailoringPath, targetPageOptions, templateIds, type CvTemplateId } from './model';
import { useCreateTailoring } from './mutations';
import { useMatchPreview, useTailorings } from './queries';

const auto = 'auto';
const noLimit = 'none';

function MatchPreview({ listingId }: { listingId: string }) {
  const { t } = useTranslation('tailoring');
  const preview = useMatchPreview(listingId);
  if (preview.isError) {
    if (isApiError(preview.error) && preview.error.statusName === 'TAILORING_MAIN_CV_MISSING') {
      return (
        <Stack gap={4}>
          <Text size="sm">{t('slot.noMainCv')}</Text>
          <Anchor component={Link} to="/cv" size="sm">
            {t('slot.openCv')}
          </Anchor>
        </Stack>
      );
    }
    return null;
  }
  if (!preview.data) return null;
  const m = preview.data;
  if (m.keywords.length === 0) {
    return (
      <Text size="sm" c="dimmed">
        {t('slot.previewNone')}
      </Text>
    );
  }
  return (
    <Stack gap={6}>
      <Text size="sm">{t('slot.preview', { matched: m.matched_keywords.length, total: m.keywords.length, score: m.score })}</Text>
      {m.matched_keywords.length > 0 ? (
        <Group gap={4} aria-label={t('slot.matched')} role="group">
          {m.matched_keywords.map((k) => (
            <Badge key={k} variant="light" color="brand" tt="none">
              {k}
            </Badge>
          ))}
        </Group>
      ) : null}
      {m.missing_keywords.length > 0 ? (
        <Group gap={4} aria-label={t('slot.missing')} role="group">
          {m.missing_keywords.map((k) => (
            <Badge key={k} variant="outline" color="gray" tt="none">
              {k}
            </Badge>
          ))}
        </Group>
      ) : null}
    </Stack>
  );
}

function Earlier({ listingId }: { listingId: string }) {
  const { t } = useTranslation('tailoring');
  const date = useDate();
  const list = useTailorings(listingId, 5);
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  if (items.length === 0) return null;
  return (
    <Stack gap={4}>
      <Text size="sm" fw={600}>
        {t('slot.earlier')}
      </Text>
      <Stack component="ul" gap={2} m={0} p={0} style={{ listStyle: 'none' }}>
        {items.map((item) => (
          <li key={item.id}>
            <Anchor component={Link} to={tailoringPath(item.id)} size="sm">
              {item.score !== undefined
                ? t('slot.earlierScore', { date: date(item.created_at), score: item.score })
                : t('slot.earlierItem', { date: date(item.created_at), status: t(`status.${item.status}`) })}
            </Anchor>
          </li>
        ))}
      </Stack>
    </Stack>
  );
}

/**
 * "Tailor CV" on a job listing's page (the jobs feature's slot jobs.listing.actions): the keyword
 * match without AI, the choice of language, template and cover letter, and the tailorings made
 * for this listing before. Starting one opens its page, which follows it until it is ready.
 */
export default function TailorSlot({ listingId }: { listingId: string; listingTitle: string }): JSX.Element {
  const { t } = useTranslation('tailoring');
  const navigate = useNavigate();
  const create = useCreateTailoring();
  const languageName = useLanguageName();
  const [language, setLanguage] = useState<string>(auto);
  const [template, setTemplate] = useState<string>(auto);
  const [targetPages, setTargetPages] = useState<string>(String(defaultTargetPages));
  const [coverLetter, setCoverLetter] = useState(false);
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="tailor-cv" data-slot="jobs.listing.actions">
      <Group gap="xs" wrap="nowrap" mb="xs">
        <IconSparkles size={18} aria-hidden />
        <Title order={2} size="h4" id="tailor-cv">
          {t('slot.title')}
        </Title>
      </Group>
      <Text size="sm" mb="sm">
        {t('slot.intro')}
      </Text>
      <Stack gap="sm">
        <MatchPreview listingId={listingId} />
        <form
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            create.mutate(
              {
                listing_id: listingId,
                ...(language !== auto ? { language } : {}),
                ...(template !== auto ? { template_id: template as CvTemplateId } : {}),
                ...(targetPages !== noLimit ? { target_pages: Number(targetPages) } : {}),
                include_cover_letter: coverLetter,
              },
              {
                onSuccess: (created) => {
                  void navigate(tailoringPath(created.id));
                },
              },
            );
          }}
        >
          <Stack gap="sm">
            <Select
              label={t('slot.language')}
              data={[{ value: auto, label: t('slot.listingLanguage') }, ...tailoringLanguages.map((l) => ({ value: l, label: languageName(l) }))]}
              value={language}
              allowDeselect={false}
              onChange={(value) => {
                setLanguage(value ?? auto);
              }}
            />
            <Select
              label={t('slot.template')}
              data={[{ value: auto, label: t('slot.cvTemplate') }, ...templateIds.map((id) => ({ value: id, label: t(`templates.${id}`) }))]}
              value={template}
              allowDeselect={false}
              onChange={(value) => {
                setTemplate(value ?? auto);
              }}
            />
            <Select
              label={t('slot.targetPages')}
              data={[
                ...targetPageOptions.map((n) => ({ value: String(n), label: t('slot.pageOption', { count: n }) })),
                { value: noLimit, label: t('slot.noPageLimit') },
              ]}
              value={targetPages}
              allowDeselect={false}
              onChange={(value) => {
                setTargetPages(value ?? String(defaultTargetPages));
              }}
            />
            <Checkbox
              label={t('slot.coverLetter')}
              checked={coverLetter}
              onChange={(event) => {
                setCoverLetter(event.currentTarget.checked);
              }}
            />
            {create.isError ? <AiError error={create.error} /> : null}
            <Group>
              <Button type="submit" leftSection={<IconSparkles size={16} aria-hidden />} loading={create.isPending}>
                {t('slot.submit')}
              </Button>
            </Group>
          </Stack>
        </form>
        <Earlier listingId={listingId} />
      </Stack>
    </Paper>
  );
}
