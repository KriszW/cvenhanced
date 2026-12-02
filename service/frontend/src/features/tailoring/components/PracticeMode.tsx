import { Badge, Button, Group, List, Paper, Stack, Text, Title } from '@mantine/core';
import { IconArrowLeft, IconArrowRight } from '@tabler/icons-react';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { step, type PracticeCard } from '../interviewPrep';

/** Where the arrow keys belong to the field, not to practice mode. */
const textFields = 'textarea, input, select, [contenteditable="true"]';

/** What a card says besides its question: why it is asked, the talking points, the outline, the gap's framing. */
export function CardDetails({ card }: { card: PracticeCard }) {
  const { t } = useTranslation('tailoring');
  return (
    <Stack gap="sm">
      {card.whyTheyAsk ? (
        <div>
          <Text size="sm" fw={600}>
            {t('prep.whyTheyAsk')}
          </Text>
          <Text size="sm">{card.whyTheyAsk}</Text>
        </div>
      ) : null}
      {card.gapRequirement ? (
        <Text size="sm" fw={600}>
          {t('prep.gapRequirement', { requirement: card.gapRequirement })}
        </Text>
      ) : null}
      {card.points.length > 0 ? (
        <div>
          <Text size="sm" fw={600}>
            {t('prep.talkingPoints')}
          </Text>
          <List size="sm" spacing={4}>
            {card.points.map((p, i) => (
              <List.Item key={`${String(i)}-${p.text}`}>
                <Text size="sm" span style={{ overflowWrap: 'anywhere' }}>
                  {p.text}
                </Text>
                {p.from.length > 0 ? (
                  <Text size="xs" c="dimmed">
                    {t('prep.from', { items: p.from.join('; ') })}
                  </Text>
                ) : null}
              </List.Item>
            ))}
          </List>
        </div>
      ) : null}
      {card.outline ? (
        <div>
          <Text size="sm" fw={600}>
            {t('prep.outline')}
          </Text>
          <Text size="sm" style={{ whiteSpace: 'pre-line' }}>
            {card.outline}
          </Text>
        </div>
      ) : null}
      {card.gapStrategy ? (
        <div>
          <Text size="sm" fw={600}>
            {t('prep.gapStrategy')}
          </Text>
          <Text size="sm">{card.gapStrategy}</Text>
        </div>
      ) : null}
      {card.hint ? (
        <div>
          <Text size="sm" fw={600}>
            {t('prep.basic.hint')}
          </Text>
          <Text size="sm">{card.hint}</Text>
        </div>
      ) : null}
    </Stack>
  );
}

/**
 * Practice mode: one question at a time, the outline hidden until "Show", previous and next (also
 * with the arrow keys outside text fields). `extra` renders below the card (the owner's notes).
 */
export function PracticeMode({ cards, onEnd, extra }: { cards: PracticeCard[]; onEnd: () => void; extra?: (card: PracticeCard) => ReactNode }) {
  const { t } = useTranslation('tailoring');
  const [index, setIndex] = useState(0);
  const [shown, setShown] = useState(false);
  const [moved, setMoved] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const current = Math.min(index, Math.max(cards.length - 1, 0));
  const card = cards[current];
  useEffect(() => {
    if (moved) heading.current?.focus();
  }, [current, moved]);
  if (!card) return null;
  const go = (delta: number) => {
    const next = step(current, delta, cards.length);
    if (next === current) return;
    setIndex(next);
    setShown(false);
    setMoved(true);
  };
  return (
    <Paper
      withBorder
      p="md"
      component="section"
      aria-labelledby="practice-title"
      onKeyDown={(e) => {
        const target = e.target as HTMLElement;
        if (target.closest(textFields)) return;
        if (e.key === 'ArrowRight') {
          e.preventDefault();
          go(1);
        } else if (e.key === 'ArrowLeft') {
          e.preventDefault();
          go(-1);
        }
      }}
    >
      <Stack gap="md">
        <Group justify="space-between" wrap="wrap" gap="xs">
          <Title order={2} size="h4" id="practice-title">
            {t('prep.practice.title')}
          </Title>
          <Button variant="default" size="xs" onClick={onEnd}>
            {t('prep.practice.end')}
          </Button>
        </Group>
        <Group gap="xs" wrap="wrap">
          <Text size="sm" aria-live="polite">
            {t('prep.practice.position', { current: current + 1, total: cards.length })}
          </Text>
          <Badge variant="light" color={card.category === 'gap' ? 'accent' : 'brand'}>
            {t(`prep.categories.${card.category}`)}
          </Badge>
        </Group>
        <Title order={3} size="h3" ref={heading} tabIndex={-1} style={{ overflowWrap: 'anywhere' }}>
          {card.question}
        </Title>
        <Text size="sm" c="dimmed">
          {t('prep.practice.keys')}
        </Text>
        <Group>
          <Button
            variant="light"
            aria-expanded={shown}
            aria-controls="practice-answer"
            onClick={() => {
              setShown((s) => !s);
            }}
          >
            {shown ? t('prep.practice.hide') : t('prep.practice.show')}
          </Button>
        </Group>
        <div id="practice-answer" hidden={!shown}>
          {shown ? <CardDetails card={card} /> : null}
        </div>
        {extra ? <div key={card.id}>{extra(card)}</div> : null}
        <Group justify="space-between" wrap="wrap" gap="xs">
          <Button
            variant="default"
            leftSection={<IconArrowLeft size={16} aria-hidden />}
            disabled={current === 0}
            onClick={() => {
              go(-1);
            }}
          >
            {t('prep.practice.previous')}
          </Button>
          <Button
            rightSection={<IconArrowRight size={16} aria-hidden />}
            disabled={current === cards.length - 1}
            onClick={() => {
              go(1);
            }}
          >
            {t('prep.practice.next')}
          </Button>
        </Group>
      </Stack>
    </Paper>
  );
}
