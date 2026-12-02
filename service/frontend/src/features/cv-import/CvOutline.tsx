import { Badge, Group, List, Paper, Stack, Text, Title } from '@mantine/core';
import { memo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import { formatCvDate, listSections, type ListSection } from './model';
import type { CvDocument } from './queries';

export interface CvOutlineProps {
  doc: CvDocument;
  /** The outline's heading level (the page has its h1 and the column's h2). */
  headingOrder?: 3 | 4;
  /** Item ids to mark "already in your CV". */
  duplicates?: ReadonlySet<string>;
  /** Item ids to mark "check this". */
  flagged?: ReadonlySet<string>;
  /** Mark the personal details "check this". */
  flaggedBasics?: boolean;
}

interface Entry {
  id: string;
  title: string;
  meta: string;
  bullets: readonly string[];
}

function Markers({ id, duplicates, flagged }: { id: string; duplicates?: ReadonlySet<string>; flagged?: ReadonlySet<string> }) {
  const { t } = useTranslation('cv-import');
  if (!duplicates?.has(id) && !flagged?.has(id)) return null;
  return (
    <Group gap={4}>
      {duplicates?.has(id) ? (
        <Badge size="sm" variant="light" color="gray">
          {t('badges.duplicate')}
        </Badge>
      ) : null}
      {flagged?.has(id) ? (
        <Badge size="sm" variant="light" color="accent">
          {t('badges.check')}
        </Badge>
      ) : null}
    </Group>
  );
}

/** A CV as a readable outline: the personal details, then each section's entries. */
export const CvOutline = memo(function CvOutline({ doc, headingOrder = 3, duplicates, flagged, flaggedBasics }: CvOutlineProps) {
  const { t } = useTranslation('cv-import');
  const { locale } = useFormatters();
  const period = (from?: string, to?: string, current = false) => {
    const start = formatCvDate(from, locale);
    const end = to ? formatCvDate(to, locale) : current ? t('outline.now') : '';
    if (start && end) return t('outline.period', { from: start, to: end });
    return start || end;
  };
  const join = (...parts: (string | undefined)[]) => parts.filter(Boolean).join(' · ');

  const entries = (section: ListSection): Entry[] => {
    switch (section) {
      case 'work':
        return doc.work.map((w) => ({
          id: w.id,
          title: join(w.position, w.company),
          meta: join(period(w.start_date, w.end_date, true), w.location),
          bullets: w.highlights,
        }));
      case 'education':
        return doc.education.map((e) => ({
          id: e.id,
          title: join(e.study_type, e.area, e.institution),
          meta: join(period(e.start_date, e.end_date), e.score),
          bullets: [...e.highlights, ...e.courses],
        }));
      case 'skills':
        return doc.skills.map((s) => ({ id: s.id, title: join(s.name, s.level), meta: s.keywords.join(', '), bullets: [] }));
      case 'projects':
        return doc.projects.map((p) => ({
          id: p.id,
          title: p.name,
          meta: join(period(p.start_date, p.end_date), p.description),
          bullets: p.highlights,
        }));
      case 'certifications':
        return doc.certifications.map((c) => ({ id: c.id, title: join(c.name, c.issuer), meta: formatCvDate(c.date, locale), bullets: [] }));
      case 'languages':
        return doc.languages.map((l) => ({ id: l.id, title: l.language, meta: t(`outline.fluency.${l.fluency}`), bullets: [] }));
      case 'awards':
        return doc.awards.map((a) => ({ id: a.id, title: join(a.title, a.awarder), meta: formatCvDate(a.date, locale), bullets: [] }));
      case 'publications':
        return doc.publications.map((p) => ({ id: p.id, title: join(p.name, p.publisher), meta: formatCvDate(p.release_date, locale), bullets: [] }));
      case 'volunteer':
        return doc.volunteer.map((v) => ({
          id: v.id,
          title: join(v.position, v.organization),
          meta: period(v.start_date, v.end_date, true),
          bullets: v.highlights,
        }));
      case 'interests':
        return doc.interests.map((i) => ({ id: i.id, title: i.name, meta: i.keywords.join(', '), bullets: [] }));
    }
  };

  const b = doc.basics;
  const contact = join(b.email, b.phone, join(b.location.city, b.location.country_code), b.website);
  const sections: ReactNode[] = [];
  if (b.summary) {
    sections.push(
      <Stack key="summary" gap={4} component="section">
        <Title order={headingOrder} size="h5">
          {t('sections.summary')}
        </Title>
        <Text size="sm" style={{ whiteSpace: 'pre-line' }}>
          {b.summary}
        </Text>
      </Stack>,
    );
  }
  for (const section of listSections) {
    const items = entries(section);
    if (items.length === 0) continue;
    sections.push(
      <Stack key={section} gap={6} component="section">
        <Title order={headingOrder} size="h5">
          {t(`sections.${section}`)}
        </Title>
        <Stack gap={8} component="ul" p={0} m={0} style={{ listStyle: 'none' }}>
          {items.map((item) => (
            <li key={item.id}>
              <Group gap="xs" wrap="wrap" align="center">
                <Text size="sm" fw={600} style={{ overflowWrap: 'anywhere' }}>
                  {item.title}
                </Text>
                <Markers id={item.id} duplicates={duplicates} flagged={flagged} />
              </Group>
              {item.meta ? (
                <Text size="xs" c="dimmed" style={{ overflowWrap: 'anywhere' }}>
                  {item.meta}
                </Text>
              ) : null}
              {item.bullets.length > 0 ? (
                <List size="sm" spacing={2} mt={2}>
                  {item.bullets.map((bullet, i) => (
                    <List.Item key={i}>{bullet}</List.Item>
                  ))}
                </List>
              ) : null}
            </li>
          ))}
        </Stack>
      </Stack>,
    );
  }

  return (
    <Paper withBorder p="md">
      <Stack gap="md">
        <Stack gap={2} component="section">
          <Group gap="xs" wrap="wrap">
            <Text fw={700} size="lg">
              {b.name || t('outline.empty')}
            </Text>
            {flaggedBasics ? (
              <Badge size="sm" variant="light" color="accent">
                {t('badges.check')}
              </Badge>
            ) : null}
          </Group>
          {b.headline ? <Text size="sm">{b.headline}</Text> : null}
          {contact ? (
            <Text size="xs" c="dimmed" style={{ overflowWrap: 'anywhere' }}>
              {contact}
            </Text>
          ) : null}
        </Stack>
        {sections}
      </Stack>
    </Paper>
  );
});
