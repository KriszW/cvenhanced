import {
  ActionIcon,
  Alert,
  Anchor,
  Badge,
  Button,
  Checkbox,
  Group,
  MultiSelect,
  NumberInput,
  Radio,
  Select,
  Stack,
  TagsInput,
  Text,
  TextInput,
  Title,
} from '@mantine/core';
import { IconPlus, IconTrash } from '@tabler/icons-react';
import { type SyntheticEvent, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { timeZones, useFormatters } from '@/shared/i18n/format';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { SectionCard } from '@/shared/ui/SectionCard';
import classes from './AlertsPage.module.css';
import { useSaveFilter } from './mutations';
import {
  type AlertArea,
  type AlertFilter,
  type AlertFilterUpdate,
  type DeliveryMode,
  useAlertFilter,
} from './queries';

const seniorities = ['intern', 'junior', 'mid', 'senior', 'lead'] as const;
const workModes = ['remote', 'hybrid', 'onsite'] as const;
const deliveryModes: readonly DeliveryMode[] = ['instant', 'digest', 'both'];

function isDeliveryMode(value: string): value is DeliveryMode {
  return (deliveryModes as readonly string[]).includes(value);
}

export const SEARCH_TERMS_PATH = '/search-profile';

export function FilterSection() {
  const { t } = useTranslation('alerts');
  const filter = useAlertFilter();
  const save = useSaveFilter();

  return (
    <SectionCard id="filter-title" title={t('filter.title')} description={t('filter.appliesLater')}>
      <Stack gap="sm">
        {filter.isPending ? <LoadingState /> : null}
        {filter.isError ? <ErrorDisplay error={filter.error} onRetry={() => void filter.refetch()} /> : null}
        {filter.isSuccess ? (
          <FilterForm
            key={filter.data.updated_at}
            filter={filter.data}
            saving={save.isPending}
            onSave={(body) => {
              save.mutate(body);
            }}
          />
        ) : null}
        {save.isSuccess ? (
          <Alert role="status" color="brand" variant="light" data-testid="filter-saved">
            {t('filter.saved')}
          </Alert>
        ) : null}
        {save.isError ? <ErrorDisplay error={save.error} /> : null}
      </Stack>
    </SectionCard>
  );
}

interface AreaRow extends AlertArea {
  rowId: number;
}

function FilterForm({
  filter,
  saving,
  onSave,
}: {
  filter: AlertFilter;
  saving: boolean;
  onSave: (body: AlertFilterUpdate) => void;
}) {
  const { t } = useTranslation('alerts');
  const f = useFormatters();
  const nextRow = useRef(filter.areas.length);
  const [skills, setSkills] = useState<string[]>(filter.skills);
  const [overlap, setOverlap] = useState<number>(filter.min_skill_overlap);
  const [exclusions, setExclusions] = useState<string[]>(filter.exclusions);
  const [allowedLanguages, setAllowedLanguages] = useState<string[]>(filter.allowed_languages);
  const [chosenSeniorities, setSeniorities] = useState<string[]>(filter.seniorities);
  const [chosenModes, setModes] = useState<string[]>(filter.work_modes);
  const [areas, setAreas] = useState<AreaRow[]>(() => filter.areas.map((a, i) => ({ ...a, rowId: i })));
  const [remote, setRemote] = useState<string[]>(filter.remote_countries);
  const [mode, setMode] = useState<DeliveryMode>(filter.discord.mode);
  const [digestTime, setDigestTime] = useState(filter.discord.digest_time);
  const [timeZone, setTimeZone] = useState(filter.discord.time_zone);
  const [zones] = useState(() => timeZones(filter.discord.time_zone));
  const digest = mode !== 'instant';

  const skillOptions = useMemo(() => [...new Set([...filter.available_skills, ...skills])], [filter.available_skills, skills]);
  const languageOptions = useMemo(() => {
    const codes = [...new Set([...filter.available_languages, ...allowedLanguages])];
    return codes.map((code) => ({ value: code, label: f.language(code) }));
  }, [filter.available_languages, allowedLanguages, f]);

  const changeArea = (rowId: number, change: Partial<AlertArea>) => {
    setAreas((rows) => rows.map((r) => (r.rowId === rowId ? { ...r, ...change } : r)));
  };

  const submit = (event: SyntheticEvent<HTMLFormElement>) => {
    event.preventDefault();
    onSave({
      skills,
      min_skill_overlap: overlap,
      exclusions,
      allowed_languages: allowedLanguages,
      seniorities: seniorities.filter((s) => chosenSeniorities.includes(s)),
      work_modes: workModes.filter((m) => chosenModes.includes(m)),
      areas: areas.map(({ label, city, country, radius_km }) => ({
        label: label.trim() === '' ? city : label,
        city,
        country,
        radius_km,
      })),
      remote_countries: remote,
      discord: { mode, digest_time: digestTime, time_zone: timeZone },
    });
  };

  return (
    <form onSubmit={submit} aria-labelledby="filter-title">
      <Stack gap="lg">
        <section className={classes['group']} aria-labelledby="filter-group-match">
          <Title order={3} size="h5" tt="uppercase" c="dimmed" id="filter-group-match" className={classes['groupTitle']}>
            {t('filter.group.match')}
          </Title>
          <Stack gap={4}>
            <Text fw={500} size="sm" id="keywords-label">
              {t('filter.keywords')}
            </Text>
            <Text size="xs" c="dimmed">
              {t('filter.keywordsHelp')}
            </Text>
            {filter.search_terms.length === 0 ? (
              <Text size="sm">{t('filter.noTerms')}</Text>
            ) : (
              <Group gap={6} component="ul" className={classes['list']} aria-labelledby="keywords-label" data-testid="keywords">
                {filter.search_terms.map((term) => (
                  <Badge component="li" key={term.term} variant="light" tt="none">
                    {t('filter.termWithKind', { term: term.term, kind: t(`filter.kind.${term.kind}`) })}
                  </Badge>
                ))}
              </Group>
            )}
            <Anchor component={Link} to={SEARCH_TERMS_PATH} size="sm">
              {t('filter.editKeywords')}
            </Anchor>
          </Stack>

          <MultiSelect
            label={t('filter.skills')}
            description={t('filter.skillsHelp')}
            placeholder={skills.length === 0 ? t('filter.skillsPlaceholder') : undefined}
            data={skillOptions}
            value={skills}
            onChange={setSkills}
            searchable
            clearable
            limit={40}
            maxValues={50}
            nothingFoundMessage={t('filter.skillsNothingFound')}
          />

          <div className={classes['formGrid']}>
            <NumberInput
              label={t('filter.minSkillOverlap')}
              description={t('filter.minSkillOverlapHelp')}
              min={1}
              max={20}
              allowDecimal={false}
              clampBehavior="strict"
              value={overlap}
              onChange={(value) => {
                setOverlap(typeof value === 'number' ? value : Number.parseInt(value, 10) || 1);
              }}
            />

            <TagsInput
              label={t('filter.exclusions')}
              description={t('filter.exclusionsHelp')}
              placeholder={t('filter.exclusionsPlaceholder')}
              value={exclusions}
              onChange={setExclusions}
              maxTags={50}
              clearable
            />
          </div>
        </section>

        <section className={classes['group']} aria-labelledby="filter-group-who">
          <Title order={3} size="h5" tt="uppercase" c="dimmed" id="filter-group-who" className={classes['groupTitle']}>
            {t('filter.group.who')}
          </Title>
          <MultiSelect
            label={t('filter.allowedLanguages')}
            description={t('filter.allowedLanguagesHelp')}
            placeholder={allowedLanguages.length === 0 ? t('filter.allowedLanguagesPlaceholder') : undefined}
            data={languageOptions}
            value={allowedLanguages}
            onChange={setAllowedLanguages}
            searchable
            clearable
            maxValues={30}
            nothingFoundMessage={t('filter.allowedLanguagesNothingFound')}
          />
          <div className={classes['formGrid']}>
            <Checkbox.Group
              label={t('filter.seniorities')}
              description={t('filter.senioritiesHelp')}
              value={chosenSeniorities}
              onChange={setSeniorities}
            >
              <Group gap="md" mt={6}>
                {seniorities.map((s) => (
                  <Checkbox key={s} value={s} label={t(`filter.seniority.${s}`)} />
                ))}
              </Group>
            </Checkbox.Group>

            <Checkbox.Group label={t('filter.workModes')} value={chosenModes} onChange={setModes} required>
              <Group gap="md" mt={6}>
                {workModes.map((m) => (
                  <Checkbox key={m} value={m} label={t(`filter.workMode.${m}`)} />
                ))}
              </Group>
            </Checkbox.Group>
          </div>
        </section>

        <section className={classes['group']} aria-labelledby="filter-group-where">
          <Title order={3} size="h5" tt="uppercase" c="dimmed" id="filter-group-where" className={classes['groupTitle']}>
            {t('filter.group.where')}
          </Title>
          <Stack gap="xs">
            <Text fw={500} size="sm">
              {t('filter.areas')}
            </Text>
            <Text size="xs" c="dimmed">
              {t('filter.areasHelp')}
            </Text>
            {areas.length === 0 ? <Text size="sm">{t('filter.noAreas')}</Text> : null}
            {areas.map((area, index) => (
              <fieldset key={area.rowId} className={classes['area']} data-testid="area-row">
                <legend className={classes['visuallyHidden']}>{t('filter.area.row', { number: index + 1 })}</legend>
                <Group gap="xs" align="flex-end" wrap="wrap">
                  <TextInput
                    label={t('filter.area.label')}
                    value={area.label}
                    maxLength={60}
                    onChange={(e) => {
                      changeArea(area.rowId, { label: e.currentTarget.value });
                    }}
                    className={classes['grow']}
                  />
                  <TextInput
                    label={t('filter.area.city')}
                    value={area.city}
                    maxLength={100}
                    required
                    onChange={(e) => {
                      changeArea(area.rowId, { city: e.currentTarget.value });
                    }}
                    className={classes['grow']}
                  />
                  <TextInput
                    label={t('filter.area.country')}
                    value={area.country}
                    maxLength={2}
                    minLength={2}
                    required
                    w={110}
                    onChange={(e) => {
                      changeArea(area.rowId, { country: e.currentTarget.value.toUpperCase() });
                    }}
                  />
                  <NumberInput
                    label={t('filter.area.radius')}
                    value={area.radius_km}
                    min={1}
                    max={500}
                    allowDecimal={false}
                    clampBehavior="strict"
                    required
                    w={130}
                    onChange={(value) => {
                      changeArea(area.rowId, {
                        radius_km: typeof value === 'number' ? value : Number.parseInt(value, 10) || 1,
                      });
                    }}
                  />
                  <ActionIcon
                    variant="subtle"
                    color="red"
                    size="lg"
                    aria-label={t('filter.area.remove', { label: area.label || area.city })}
                    onClick={() => {
                      setAreas((rows) => rows.filter((r) => r.rowId !== area.rowId));
                    }}
                  >
                    <IconTrash size={18} aria-hidden />
                  </ActionIcon>
                </Group>
              </fieldset>
            ))}
            <Group>
              <Button
                variant="light"
                size="compact-sm"
                leftSection={<IconPlus size={16} aria-hidden />}
                disabled={areas.length >= 20}
                onClick={() => {
                  const rowId = nextRow.current++;
                  setAreas((rows) => [...rows, { rowId, label: '', city: '', country: '', radius_km: 40 }]);
                }}
              >
                {t('filter.area.add')}
              </Button>
            </Group>
          </Stack>

          <TagsInput
            label={t('filter.remoteCountries')}
            description={t('filter.remoteCountriesHelp')}
            value={remote}
            onChange={(values) => {
              setRemote([...new Set(values.map((v) => v.trim().toUpperCase()).filter((v) => v !== ''))]);
            }}
            maxTags={50}
          />
        </section>

        <section className={classes['group']} aria-labelledby="filter-group-discord">
          <Title order={3} size="h5" tt="uppercase" c="dimmed" id="filter-group-discord" className={classes['groupTitle']}>
            {t('filter.group.discord')}
          </Title>
          <Radio.Group
            label={t('filter.discord.mode')}
            description={t('filter.discord.modeHelp')}
            value={mode}
            onChange={(value) => {
              if (isDeliveryMode(value)) setMode(value);
            }}
          >
            <Stack gap="xs" mt={6}>
              {deliveryModes.map((m) => (
                <Radio key={m} value={m} label={t(`filter.discord.modes.${m}`)} description={t(`filter.discord.modesHelp.${m}`)} />
              ))}
            </Stack>
          </Radio.Group>
          {digest ? (
            <div className={classes['formGrid']} data-testid="digest-schedule">
              <TextInput
                type="time"
                label={t('filter.discord.time')}
                description={t('filter.discord.timeHelp')}
                value={digestTime}
                required
                onChange={(e) => {
                  setDigestTime(e.currentTarget.value.slice(0, 5));
                }}
              />
              <Select
                label={t('filter.discord.timeZone')}
                description={t('filter.discord.timeZoneHelp')}
                data={zones}
                value={timeZone}
                searchable
                limit={30}
                allowDeselect={false}
                required
                nothingFoundMessage={t('filter.discord.noTimeZone')}
                onChange={(value) => {
                  if (value !== null) setTimeZone(value);
                }}
              />
            </div>
          ) : null}
        </section>

        <Group className={classes['submit']}>
          <Button type="submit" loading={saving}>
            {t('filter.save')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}
