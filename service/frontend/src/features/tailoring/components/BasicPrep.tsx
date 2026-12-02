import { Accordion, Button, Group, List, Paper, Stack, Text, Title } from '@mantine/core';
import { IconPlayerPlay } from '@tabler/icons-react';
import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { evidenceLabels, groupByCategory, type BasicInterviewPrep, type PracticeCard } from '../interviewPrep';
import type { CvDocument, Tailoring } from '../model';
import { useBasicInterviewPrep } from '../queries';
import { CardDetails, PracticeMode } from './PracticeMode';

/** The questions by category, each one expandable; `extra` renders under a question (the notes). */
export function QuestionGroups({ cards, extra, id }: { cards: PracticeCard[]; extra?: (card: PracticeCard) => ReactNode; id: string }) {
  const { t } = useTranslation('tailoring');
  return (
    <>
      {groupByCategory(cards).map((g) => (
        <Paper key={g.category} withBorder p="md" component="section" aria-labelledby={`${id}-${g.category}`}>
          <Title order={2} size="h4" id={`${id}-${g.category}`} mb="sm">
            {t(`prep.categories.${g.category}`)}
          </Title>
          <Accordion multiple variant="separated" chevronPosition="right">
            {g.questions.map((card) => (
              <Accordion.Item key={card.id} value={card.id}>
                <Accordion.Control>
                  <Text size="sm" fw={600} style={{ overflowWrap: 'anywhere' }}>
                    {card.question}
                  </Text>
                </Accordion.Control>
                <Accordion.Panel>
                  <Stack gap="md">
                    <CardDetails card={card} />
                    {extra ? extra(card) : null}
                  </Stack>
                </Accordion.Panel>
              </Accordion.Item>
            ))}
          </Accordion>
        </Paper>
      ))}
    </>
  );
}

/** A plain list section (questions to ask them, the basic checklist). */
export function TextListSection({ id, title, items, hint }: { id: string; title: string; items: readonly string[]; hint?: string }) {
  if (items.length === 0) return null;
  return (
    <Paper withBorder p="md" component="section" aria-labelledby={id}>
      <Title order={2} size="h4" id={id} mb="xs">
        {title}
      </Title>
      {hint ? (
        <Text size="sm" c="dimmed" mb="xs">
          {hint}
        </Text>
      ) : null}
      <List size="sm" spacing={4}>
        {items.map((item) => (
          <List.Item key={item}>{item}</List.Item>
        ))}
      </List>
    </Paper>
  );
}

/** The basic set's questions as cards, worded in the interface language from their codes. */
function useBasicCards(basic: BasicInterviewPrep | undefined, doc: CvDocument | undefined): PracticeCard[] {
  const { t } = useTranslation('tailoring');
  return useMemo(() => {
    if (!basic) return [];
    return basic.questions.map((q) => {
      const key = q.code === 'why_this_role' && !q.params.title ? 'why_this_role_general' : q.code;
      return {
        id: q.id,
        category: q.category,
        question: t(`prep.basic.questions.${key}`, {
          requirement: q.params.requirement ?? '',
          title: q.params.title ?? '',
          company: q.params.company ?? '',
        }),
        points: evidenceLabels(doc, q.evidence_item_ids).map((label) => ({ text: label, from: [] })),
        hint: t(`prep.basic.hints.${q.hint_code}`),
      };
    });
  }, [basic, doc, t]);
}

/** The AI-free basic preparation (shown when AI is not set up). */
export function BasicPrepView({ tailoring }: { tailoring: Tailoring }) {
  const { t } = useTranslation('tailoring');
  const query = useBasicInterviewPrep(tailoring.id, true);
  const cards = useBasicCards(query.data, tailoring.source_document);
  const [practice, setPractice] = useState(false);
  if (query.isPending) return <LoadingState />;
  if (query.isError) return <ErrorDisplay error={query.error} onRetry={() => void query.refetch()} />;
  const basic = query.data;
  return (
    <Stack gap="md">
      <Paper withBorder p="md" component="section" aria-labelledby="prep-basic-title">
        <Group justify="space-between" wrap="wrap" gap="xs" mb="xs">
          <Title order={2} size="h4" id="prep-basic-title">
            {t('prep.basic.title')}
          </Title>
          <Button
            variant="light"
            leftSection={<IconPlayerPlay size={16} aria-hidden />}
            disabled={practice || cards.length === 0}
            onClick={() => {
              setPractice(true);
            }}
          >
            {t('prep.practice.start')}
          </Button>
        </Group>
        <Text size="sm">{t('prep.basic.intro')}</Text>
      </Paper>
      {practice ? (
        <PracticeMode
          cards={cards}
          onEnd={() => {
            setPractice(false);
          }}
        />
      ) : (
        <QuestionGroups cards={cards} id="prep-basic" />
      )}
      <TextListSection
        id="prep-basic-ask"
        title={t('prep.askThem')}
        items={basic.questions_to_ask_them.map((code) => t(`prep.basic.ask.${code}`))}
      />
      <TextListSection
        id="prep-basic-checklist"
        title={t('prep.checklist')}
        items={basic.checklist.map((code) => t(`prep.basic.checklist.${code}`))}
      />
    </Stack>
  );
}
