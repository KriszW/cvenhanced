import { Badge, Button, Group, Stack, Table, Text, Title, VisuallyHidden } from '@mantine/core';
import { IconExternalLink } from '@tabler/icons-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import { placeText, salaryText, scopeText } from './describe';
import classes from './DiscoverPage.module.css';
import type { ListingDetail, Source } from './queries';
import { WorkModeBadge } from './WorkModeBadge';

interface ListingDetailViewProps {
  listing: ListingDetail;
  sources: readonly Source[] | undefined;
  now: number;
}

export function ListingDetailView({ listing, sources, now }: ListingDetailViewProps) {
  const { t } = useTranslation('discover');
  const f = useFormatters();
  const notStated = t('detail.notStated');
  const salary = listing.salary === undefined ? '' : salaryText(listing.salary, t, f);
  const attribution = new Map((sources ?? []).map((s) => [s.key, s.attribution]));

  const rows: [string, ReactNode][] = [
    [t('detail.field.company'), listing.company],
    [t('detail.field.workMode'), <WorkModeBadge key="mode" mode={listing.work_mode} />],
  ];
  if (listing.work_mode !== 'remote' || listing.cities.length > 0 || listing.countries.length > 0) {
    rows.push([t('detail.field.where'), placeText(listing, t, f)]);
  }
  if (listing.work_mode === 'remote') {
    rows.push([t('detail.field.remoteScope'), scopeText(listing.remote_scope, t, f, t('scope.unknown'))]);
  }
  rows.push(
    [t('detail.field.location'), listing.location === '' ? notStated : listing.location],
    [t('detail.field.seniority'), t(`seniority.${listing.seniority}`)],
    [t('detail.field.employmentType'), t(`employmentType.${listing.employment_type}`)],
    [t('detail.field.salary'), salary === '' ? notStated : salary],
  );
  if (listing.salary_text !== undefined && listing.salary_text !== '') {
    rows.push([t('detail.field.salaryText'), listing.salary_text]);
  }
  rows.push(
    [
      t('detail.field.tech'),
      listing.tech.length === 0 ? (
        notStated
      ) : (
        <Group key="tech" gap={4} wrap="wrap">
          {listing.tech.map((name) => (
            <Badge key={name} variant="default" size="md" tt="none" fw={500}>
              {name}
            </Badge>
          ))}
        </Group>
      ),
    ],
    [
      t('detail.field.languages'),
      listing.required_languages.length === 0
        ? notStated
        : f.list(listing.required_languages.map((code) => f.language(code))),
    ],
    [
      t('detail.field.posted'),
      <span key="posted">
        <time dateTime={listing.posted_at}>
          {t('detail.postedAt', { relative: f.relative(listing.posted_at, now), absolute: f.dateTime(listing.posted_at) })}
        </time>
        {listing.posted_at_estimated ? (
          <Text size="xs" c="dimmed" component="span" display="block" data-testid="estimated">
            {t('detail.estimatedNote')}
          </Text>
        ) : null}
      </span>,
    ],
    [
      t('detail.field.discovered'),
      <time key="discovered" dateTime={listing.discovered_at}>
        {f.dateTime(listing.discovered_at)}
      </time>,
    ],
  );

  return (
    <Stack gap="lg">
      <section aria-labelledby="discover-listing-sources">
        <Title order={3} size="h4" id="discover-listing-sources" mb="sm">
          {t('detail.sources')}
        </Title>
        <ul className={classes['sourceList']}>
          {listing.sources.map((s) => {
            const note = attribution.get(s.key);
            const noteId = `attribution-${s.key}`;
            return (
              <li key={s.key} className={classes['sourceItem']}>
                <Button
                  component="a"
                  href={s.url}
                  target="_blank"
                  rel="noopener noreferrer"
                  variant="light"
                  rightSection={<IconExternalLink size={16} aria-hidden />}
                >
                  {t('detail.openOn', { name: s.name })}
                  <VisuallyHidden component="span">{t('detail.newTab')}</VisuallyHidden>
                </Button>
                {note !== undefined && note !== '' ? (
                  <Text size="xs" c="dimmed" data-testid={noteId}>
                    {note}
                  </Text>
                ) : null}
              </li>
            );
          })}
        </ul>
      </section>

      <section aria-labelledby="discover-listing-facts">
        <Title order={3} size="h4" id="discover-listing-facts" mb="sm">
          {t('detail.facts')}
        </Title>
        <Table variant="vertical" layout="fixed" withTableBorder withRowBorders className={classes['facts']}>
          <Table.Tbody>
            {rows.map(([label, value]) => (
              <Table.Tr key={label}>
                <Table.Th scope="row" w="36%" className={classes['factLabel']}>
                  {label}
                </Table.Th>
                <Table.Td className={classes['value']}>{value}</Table.Td>
              </Table.Tr>
            ))}
          </Table.Tbody>
        </Table>
      </section>

      <section aria-labelledby="discover-listing-description">
        <Title order={3} size="h4" id="discover-listing-description" mb="sm">
          {t('detail.description')}
        </Title>
        {listing.description.trim() === '' ? (
          <Text c="dimmed">{t('detail.noDescription')}</Text>
        ) : (
          <Text className={classes['description']} data-testid="description">
            {listing.description}
          </Text>
        )}
      </section>
    </Stack>
  );
}
