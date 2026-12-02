import { Badge, Grid, Paper, Stack, Text, Title, VisuallyHidden } from '@mantine/core';
import { Fragment } from 'react';
import { useTranslation } from 'react-i18next';
import { itemLabel, itemSections, itemText, sectionItems, wordDiff, type CvDocument, type Item, type ItemSection } from '../model';

const removedStyle = {
  background: 'var(--mantine-color-red-light)',
  color: 'var(--mantine-color-red-light-color)',
  textDecoration: 'line-through',
} as const;
const addedStyle = {
  background: 'var(--mantine-color-brand-light)',
  color: 'var(--mantine-color-brand-light-color)',
  textDecoration: 'none',
} as const;

/** A text with the words the other side does not have marked (removed on the left, added on the right). */
function Marked({ before, after, side }: { before: string; after: string; side: 'main' | 'tailored' }) {
  const { t } = useTranslation('tailoring');
  const parts = wordDiff(before, after);
  return (
    <Text size="sm" style={{ whiteSpace: 'pre-line', overflowWrap: 'anywhere' }}>
      {parts.map((p, i) => {
        if (p.kind === 'same') return <Fragment key={i}>{p.text}</Fragment>;
        if (p.kind === 'removed' && side === 'main') {
          return (
            <del key={i} style={removedStyle}>
              <VisuallyHidden>{t('compare.removed')} </VisuallyHidden>
              {p.text}
            </del>
          );
        }
        if (p.kind === 'added' && side === 'tailored') {
          return (
            <ins key={i} style={addedStyle}>
              <VisuallyHidden>{t('compare.added')} </VisuallyHidden>
              {p.text}
            </ins>
          );
        }
        return null;
      })}
    </Text>
  );
}

function Pair({ title, before, after, leftOut }: { title: string; before: string; after: string | null; leftOut?: boolean }) {
  const { t } = useTranslation('tailoring');
  return (
    <Paper withBorder p="sm" component="article" aria-label={title}>
      <Text fw={600} size="sm" mb={6} style={{ overflowWrap: 'anywhere' }}>
        {title}
      </Text>
      <Grid gap="sm">
        <Grid.Col span={{ base: 12, sm: 6 }}>
          <Text size="xs" c="dimmed" mb={2}>
            {t('compare.main')}
          </Text>
          {after === null ? (
            <Text size="sm" style={{ whiteSpace: 'pre-line', overflowWrap: 'anywhere' }}>
              {before}
            </Text>
          ) : (
            <Marked before={before} after={after} side="main" />
          )}
        </Grid.Col>
        <Grid.Col span={{ base: 12, sm: 6 }}>
          <Text size="xs" c="dimmed" mb={2}>
            {t('compare.tailored')}
          </Text>
          {leftOut === true || after === null ? (
            <Badge color="gray" variant="light">
              {t('compare.leftOut')}
            </Badge>
          ) : before === after ? (
            <Text size="sm" c="dimmed">
              {t('compare.unchanged')}
            </Text>
          ) : (
            <Marked before={before} after={after} side="tailored" />
          )}
        </Grid.Col>
      </Grid>
    </Paper>
  );
}

/** The main CV next to the tailored one, entry by entry, rephrased words marked. */
export function ComparePanel({ source, doc }: { source: CvDocument; doc: CvDocument }) {
  const { t } = useTranslation('tailoring');
  const byId = (section: ItemSection) => new Map(sectionItems(doc, section).map((i) => [i.id, i] as const));
  return (
    <Stack gap="md">
      <Text size="sm">{t('compare.intro')}</Text>
      <Pair title={t('compare.summary')} before={source.basics.summary} after={doc.basics.summary} />
      {itemSections.map((section) => {
        const items = sectionItems(source, section);
        if (items.length === 0) return null;
        const tailored = byId(section);
        return (
          <Stack key={section} gap="xs" component="section" aria-labelledby={`compare-${section}`}>
            <Title order={2} size="h4" id={`compare-${section}`}>
              {t(`honesty.sections.${section}`)}
            </Title>
            {items.map((item: Item) => {
              const other = tailored.get(item.id);
              return (
                <Pair
                  key={item.id}
                  title={itemLabel(section, item)}
                  before={itemText(section, item)}
                  after={other ? itemText(section, other) : null}
                  leftOut={!other}
                />
              );
            })}
          </Stack>
        );
      })}
    </Stack>
  );
}
