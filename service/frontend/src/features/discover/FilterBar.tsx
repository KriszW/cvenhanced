import { Badge, Button, Chip, Group, MultiSelect, NativeSelect, Paper, SimpleGrid, TextInput } from '@mantine/core';
import { IconFilter, IconSearch, IconX } from '@tabler/icons-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useFormatters } from '@/shared/i18n/format';
import classes from './DiscoverPage.module.css';
import {
  activeFilterCount,
  type ListingFilters,
  type MarkFilter,
  markFilters,
  MAX_LANGUAGES,
  MAX_TECH,
  noFilters,
  seniorities,
  type Seniority,
  windows,
  type Window,
  type WorkMode,
  workModes,
} from './filters';
import type { Source } from './queries';

const COUNTRIES = [
  'HU',
  'AT',
  'DE',
  'CH',
  'SK',
  'CZ',
  'PL',
  'RO',
  'SI',
  'HR',
  'RS',
  'NL',
  'BE',
  'LU',
  'FR',
  'ES',
  'PT',
  'IT',
  'IE',
  'GB',
  'DK',
  'SE',
  'NO',
  'FI',
  'EE',
  'LV',
  'LT',
  'US',
  'CA',
];
const LANGUAGES = [
  'en',
  'hu',
  'de',
  'fr',
  'es',
  'nl',
  'pl',
  'it',
  'cs',
  'sk',
  'ro',
  'pt',
  'sv',
  'da',
  'no',
  'fi',
  'hr',
  'sr',
  'bg',
  'sl',
  'uk',
  'ru',
  'el',
  'tr',
  'ca',
  'zh',
  'ja',
  'ko',
];
const SEARCH_DELAY_MS = 400;

interface FilterBarProps {
  filters: ListingFilters;
  onChange: (next: ListingFilters) => void;
  sources: readonly Source[] | undefined;
  techFacets: readonly { name: string; count: number }[] | undefined;
}

export function FilterBar({ filters, onChange, sources, techFacets }: FilterBarProps) {
  const { t } = useTranslation('discover');
  const f = useFormatters();
  const [open, setOpen] = useState(false);
  const count = activeFilterCount(filters);

  const [text, setText] = useState(filters.q);
  const [committed, setCommitted] = useState(filters.q);
  if (committed !== filters.q) {
    setCommitted(filters.q);
    setText(filters.q);
  }
  useEffect(() => {
    if (text.trim() === filters.q) return;
    const timer = setTimeout(() => {
      onChange({ ...filters, q: text.trim() });
    }, SEARCH_DELAY_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [text, filters, onChange]);

  const sourceOptions = (sources ?? []).map((s) => ({ value: s.key, label: s.name }));
  if (filters.source !== null && !sourceOptions.some((o) => o.value === filters.source)) {
    sourceOptions.push({ value: filters.source, label: filters.source });
  }
  const techOptions = (techFacets ?? []).map((facet) => ({
    value: facet.name,
    label: t('filter.techOption', { name: facet.name, count: facet.count }),
  }));
  for (const name of filters.tech) {
    if (!techOptions.some((o) => o.value === name)) techOptions.push({ value: name, label: name });
  }
  const countryCodes =
    filters.country !== null && !COUNTRIES.includes(filters.country) ? [...COUNTRIES, filters.country] : COUNTRIES;
  const countryOptions = countryCodes
    .map((code) => ({ value: code, label: f.country(code) }))
    .sort((a, b) => a.label.localeCompare(b.label, f.locale));
  const languageCodes = [...new Set([...LANGUAGES, ...filters.languages])];
  const languageOptions = languageCodes.map((code) => ({ value: code, label: f.language(code) }));

  return (
    <Paper component="section" aria-label={t('filter.label')} className={classes['filters']}>
      <form
        role="search"
        onSubmit={(event) => {
          event.preventDefault();
          if (text.trim() !== filters.q) onChange({ ...filters, q: text.trim() });
        }}
      >
        <div className={classes['searchRow']}>
          <TextInput
            className={classes['search']}
            label={t('filter.search')}
            placeholder={t('filter.searchPlaceholder')}
            leftSection={<IconSearch size={16} aria-hidden />}
            type="search"
            enterKeyHint="search"
            value={text}
            maxLength={200}
            onChange={(e) => {
              setText(e.currentTarget.value);
            }}
          />
          <Button
            hiddenFrom="sm"
            variant="default"
            leftSection={<IconFilter size={16} aria-hidden />}
            aria-expanded={open}
            aria-controls="discover-filters"
            onClick={() => {
              setOpen((o) => !o);
            }}
          >
            {count > 0 ? t('filter.showWithCount', { count }) : t('filter.show')}
          </Button>
        </div>
      </form>

      <Group gap="xs" wrap="wrap" role="group" aria-label={t('filter.marks')} className={classes['marks']}>
        {markFilters.map((mark) => (
          <Chip
            key={mark}
            size="sm"
            checked={filters.marks.includes(mark)}
            onChange={(checked) => {
              const marks: MarkFilter[] = markFilters.filter((m) => (m === mark ? checked : filters.marks.includes(m)));
              onChange({ ...filters, marks });
            }}
          >
            {t(`filter.${mark}`)}
          </Chip>
        ))}
        <Chip
          size="sm"
          checked={filters.showDismissed}
          onChange={(showDismissed) => {
            onChange({ ...filters, showDismissed });
          }}
        >
          {t('filter.showDismissed')}
        </Chip>
        <Chip
          size="sm"
          checked={filters.onlyNew}
          onChange={(onlyNew) => {
            onChange({ ...filters, onlyNew });
          }}
        >
          {t('filter.onlyNew')}
        </Chip>
      </Group>

      <div id="discover-filters" className={open ? classes['more'] : `${classes['more']} ${classes['collapsedOnPhone']}`}>
        <SimpleGrid cols={{ base: 1, xs: 2, md: 3, lg: 4 }} spacing="sm">
          <NativeSelect
            label={t('filter.workMode')}
            value={filters.workMode ?? ''}
            data={[
              { value: '', label: t('filter.anyWorkMode') },
              ...workModes.map((m) => ({ value: m, label: t(`workMode.${m}`) })),
            ]}
            onChange={(e) => {
              const v = e.currentTarget.value;
              onChange({ ...filters, workMode: v === '' ? null : (v as WorkMode) });
            }}
          />
          <NativeSelect
            label={t('filter.source')}
            value={filters.source ?? ''}
            data={[{ value: '', label: t('filter.anySource') }, ...sourceOptions]}
            onChange={(e) => {
              const v = e.currentTarget.value;
              onChange({ ...filters, source: v === '' ? null : v });
            }}
          />
          <MultiSelect
            label={t('filter.tech')}
            placeholder={filters.tech.length === 0 ? t('filter.techPlaceholder') : undefined}
            data={techOptions}
            value={[...filters.tech]}
            searchable
            clearable
            maxValues={MAX_TECH}
            nothingFoundMessage={t('filter.techNothingFound')}
            onChange={(tech) => {
              onChange({ ...filters, tech });
            }}
          />
          <NativeSelect
            label={t('filter.seniority')}
            value={filters.seniority ?? ''}
            data={[
              { value: '', label: t('filter.anySeniority') },
              ...seniorities.map((s) => ({ value: s, label: t(`seniority.${s}`) })),
            ]}
            onChange={(e) => {
              const v = e.currentTarget.value;
              onChange({ ...filters, seniority: v === '' ? null : (v as Seniority) });
            }}
          />
          <NativeSelect
            label={t('filter.country')}
            value={filters.country ?? ''}
            data={[{ value: '', label: t('filter.anyCountry') }, ...countryOptions]}
            onChange={(e) => {
              const v = e.currentTarget.value;
              onChange({ ...filters, country: v === '' ? null : v });
            }}
          />
          <MultiSelect
            label={t('filter.languages')}
            placeholder={filters.languages.length === 0 ? t('filter.languagesPlaceholder') : undefined}
            data={languageOptions}
            value={[...filters.languages]}
            searchable
            clearable
            maxValues={MAX_LANGUAGES}
            nothingFoundMessage={t('filter.languagesNothingFound')}
            onChange={(languages) => {
              onChange({ ...filters, languages });
            }}
          />
          <NativeSelect
            label={t('filter.within')}
            value={String(filters.within)}
            data={windows.map((h) => ({ value: String(h), label: t('filter.withinHours', { count: h }) }))}
            onChange={(e) => {
              onChange({ ...filters, within: Number(e.currentTarget.value) as Window });
            }}
          />
        </SimpleGrid>
        {count > 0 ? (
          <Group mt="md" gap="sm">
            <Badge variant="light" color="gray" size="lg" tt="none">
              {t('filter.active', { count })}
            </Badge>
            <Button
              variant="subtle"
              color="gray"
              size="compact-sm"
              leftSection={<IconX size={14} aria-hidden />}
              onClick={() => {
                onChange(noFilters);
              }}
            >
              {t('filter.clear')}
            </Button>
          </Group>
        ) : null}
      </div>
    </Paper>
  );
}
