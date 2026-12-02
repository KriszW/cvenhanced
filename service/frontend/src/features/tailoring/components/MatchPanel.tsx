import { Badge, Group, List, Paper, RingProgress, Stack, Text, Title } from '@mantine/core';
import { useTranslation } from 'react-i18next';
import type { CvDocument, HonestyFinding, Tailoring } from '../model';
import { findItem, itemLabel } from '../model';

function Keywords({ items, color, empty }: { items: readonly string[]; color: string; empty: string }) {
  if (items.length === 0) {
    return (
      <Text size="sm" c="dimmed">
        {empty}
      </Text>
    );
  }
  return (
    <Group gap={6} component="ul" m={0} p={0} style={{ listStyle: 'none' }}>
      {items.map((k) => (
        <Badge component="li" key={k} variant="light" color={color} tt="none">
          {k}
        </Badge>
      ))}
    </Group>
  );
}

/** The match score as a ring with the number in it (a meter for assistive technology). */
export function ScoreGauge({ score, size = 120 }: { score: number; size?: number }) {
  const { t } = useTranslation('tailoring');
  return (
    <div role="meter" aria-valuemin={0} aria-valuemax={100} aria-valuenow={score} aria-label={t('match.score')}>
      <RingProgress
        size={size}
        thickness={size / 10}
        roundCaps
        sections={[{ value: score, color: score >= 70 ? 'brand' : score >= 40 ? 'accent' : 'red' }]}
        label={
          <Text ta="center" fw={700} size="xl" aria-hidden>
            {t('match.scoreValue', { score })}
          </Text>
        }
      />
    </div>
  );
}

function labelOf(doc: CvDocument | undefined, id: string): string | null {
  if (!doc) return null;
  const found = findItem(doc, id);
  return found ? itemLabel(found.section, found.item) || null : null;
}

/** The match analysis: score, keywords, gaps, requirement coverage with evidence, notes. */
export function MatchPanel({ tailoring }: { tailoring: Tailoring }) {
  const { t } = useTranslation('tailoring');
  const match = tailoring.match;
  if (!match) return null;
  return (
    <Stack gap="md">
      <Paper withBorder p="md" component="section" aria-labelledby="match-title">
        <Title order={2} size="h4" id="match-title" mb="sm">
          {t('match.title')}
        </Title>
        <Group align="flex-start" gap="lg" wrap="wrap">
          <ScoreGauge score={match.score} />
          <Stack gap="sm" style={{ flex: '1 1 16rem', minWidth: 0 }}>
            <div>
              <Text size="sm" fw={600} mb={4}>
                {t('match.matched')}
              </Text>
              <Keywords items={match.matched_keywords} color="brand" empty={t('match.none')} />
            </div>
            <div>
              <Text size="sm" fw={600} mb={4}>
                {t('match.gaps')}
              </Text>
              <Keywords items={match.missing_keywords} color="accent" empty={t('match.none')} />
              <Text size="xs" c="dimmed" mt={4}>
                {t('match.gapsHint')}
              </Text>
            </div>
          </Stack>
        </Group>
      </Paper>
      <Paper withBorder p="md" component="section" aria-labelledby="match-requirements">
        <Title order={2} size="h4" id="match-requirements" mb="sm">
          {t('match.requirements')}
        </Title>
        {match.requirement_coverage.length === 0 ? (
          <Text size="sm" c="dimmed">
            {t('match.none')}
          </Text>
        ) : (
          <Stack component="ul" gap="xs" m={0} p={0} style={{ listStyle: 'none' }}>
            {match.requirement_coverage.map((c) => {
              const evidence = c.evidence_item_ids.map((id) => labelOf(tailoring.source_document, id)).filter((l): l is string => l !== null);
              return (
                <li key={c.requirement}>
                  <Group gap="xs" wrap="nowrap" align="flex-start">
                    <Badge color={c.covered ? 'brand' : 'accent'} variant="light" style={{ flexShrink: 0 }}>
                      {c.covered ? t('match.covered') : t('match.gap')}
                    </Badge>
                    <Stack gap={2} style={{ minWidth: 0 }}>
                      <Text size="sm" style={{ overflowWrap: 'anywhere' }}>
                        {c.requirement}
                      </Text>
                      {evidence.length > 0 ? (
                        <Text size="xs" c="dimmed">
                          {t('match.evidence', { items: evidence.join('; ') })}
                        </Text>
                      ) : null}
                    </Stack>
                  </Group>
                </li>
              );
            })}
          </Stack>
        )}
      </Paper>
      {match.notes.length > 0 ? (
        <Paper withBorder p="md" component="section" aria-labelledby="match-notes">
          <Title order={2} size="h4" id="match-notes" mb="sm">
            {t('match.notes')}
          </Title>
          <List size="sm" spacing={4}>
            {match.notes.map((n) => (
              <List.Item key={n}>{n}</List.Item>
            ))}
          </List>
        </Paper>
      ) : null}
    </Stack>
  );
}

/** One section name of a finding ("work", "custom:<id>", …) in the interface language. */
function useSectionName(): (section: string) => string {
  const { t } = useTranslation('tailoring');
  return (section) => {
    const key = section.startsWith('custom:') ? 'custom' : section;
    switch (key) {
      case 'basics':
      case 'work':
      case 'education':
      case 'skills':
      case 'projects':
      case 'certifications':
      case 'languages':
      case 'awards':
      case 'publications':
      case 'volunteer':
      case 'interests':
      case 'custom_sections':
      case 'cover_letter':
      case 'custom':
        return t(`honesty.sections.${key}`);
      default:
        return section;
    }
  };
}

/** Findings of the honesty check: what was reverted (or, for the owner's edits, reported) and why. */
export function FindingList({ findings, id }: { findings: readonly HonestyFinding[]; id: string }) {
  const { t } = useTranslation('tailoring');
  const sectionName = useSectionName();
  return (
    <Stack component="ul" gap="sm" m={0} p={0} style={{ listStyle: 'none' }} aria-labelledby={id}>
      {findings.map((f, i) => (
        <li key={`${String(i)}-${f.rule}`}>
          <Stack gap={2}>
            <Text size="sm" fw={600}>
              {t(`honesty.rules.${f.rule}`)}
              {f.values.length > 0 ? ` ${t('honesty.values', { values: f.values.join(', ') })}` : ''}
            </Text>
            <Text size="xs" c="dimmed">
              {sectionName(f.section)}
            </Text>
            {f.after ? (
              <Text size="sm" style={{ overflowWrap: 'anywhere' }}>
                {t('honesty.proposed', { text: f.after })}
              </Text>
            ) : null}
            {f.before ? (
              <Text size="sm" style={{ overflowWrap: 'anywhere' }}>
                {t('honesty.kept', { text: f.before })}
              </Text>
            ) : null}
          </Stack>
        </li>
      ))}
    </Stack>
  );
}

/** The honesty report: the AI changes reverted, and the owner's edits the main CV lacks. */
export function HonestyPanel({ tailoring }: { tailoring: Tailoring }) {
  const { t } = useTranslation('tailoring');
  const report = tailoring.honesty_report;
  if (!report) return null;
  return (
    <Stack gap="md">
      <Paper withBorder p="md" component="section" aria-labelledby="honesty-title">
        <Title order={2} size="h4" id="honesty-title" mb="xs">
          {t('honesty.title')}
        </Title>
        <Text size="sm" mb="sm">
          {t('honesty.intro')}
        </Text>
        {report.rejected_changes.length === 0 ? (
          <Text size="sm" c="dimmed">
            {t('honesty.none')}
          </Text>
        ) : (
          <FindingList findings={report.rejected_changes} id="honesty-title" />
        )}
      </Paper>
      {report.user_unverified.length > 0 ? (
        <Paper withBorder p="md" component="section" aria-labelledby="honesty-user">
          <Title order={2} size="h4" id="honesty-user" mb="xs">
            {t('honesty.userTitle')}
          </Title>
          <Text size="sm" mb="sm">
            {t('honesty.userIntro')}
          </Text>
          <FindingList findings={report.user_unverified} id="honesty-user" />
        </Paper>
      ) : null}
    </Stack>
  );
}
