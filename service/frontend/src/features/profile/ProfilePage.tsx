import '@mantine/dates/styles.css';
import {
  ActionIcon,
  Alert,
  Anchor,
  Button,
  Group,
  NumberInput,
  Paper,
  SegmentedControl,
  Select,
  SimpleGrid,
  Stack,
  Switch,
  TagsInput,
  Text,
  Textarea,
  TextInput,
  Title,
} from '@mantine/core';
import { DateInput, DatesProvider } from '@mantine/dates';
import { IconPlus, IconTrash } from '@tabler/icons-react';
import 'dayjs/locale/hu';
import { useMemo, useState, type JSX, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { fallbackLocale } from '@/shared/i18n';
import { useFormatters } from '@/shared/i18n/format';
import { MoneyInput } from '@/shared/money/MoneyInput';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { profileProblems, profileToWire, type ApplicationProfile } from './model';
import { useSaveApplicationProfile } from './mutations';
import { useApplicationProfile } from './queries';

function Group_({ id, title, help, children }: { id: string; title: string; help?: string; children: ReactNode }) {
  return (
    <Paper withBorder p="md" component="section" aria-labelledby={id}>
      <Title order={2} size="h4" id={id}>
        {title}
      </Title>
      {help ? (
        <Text size="sm" c="dimmed" mb="sm">
          {help}
        </Text>
      ) : null}
      <Stack gap="sm">{children}</Stack>
    </Paper>
  );
}

const periods = ['year', 'month', 'hour'] as const;
const linkKeys = ['linkedin', 'github', 'portfolio'] as const;
const remotes = ['onsite', 'hybrid', 'remote', 'any'] as const;

function ProfileForm({
  initial,
  isDefault,
  updatedAt,
}: {
  initial: ApplicationProfile;
  isDefault: boolean;
  updatedAt: string | null;
}) {
  const { t, i18n } = useTranslation('profile');
  const { dateTime } = useFormatters();
  const [p, setP] = useState<ApplicationProfile>(initial);
  const [touched, setTouched] = useState(false);
  const save = useSaveApplicationProfile();
  const problems = useMemo(() => profileProblems(p), [p]);
  const problem = (path: string) => {
    const k = problems[path];
    return touched && k ? t(`problems.${k}`) : null;
  };
  const emailError = problem('contact.email');
  const countryError = problem('contact.address.country_code');
  const currencyError = problem('salary.amount.currency');
  const set = (patch: Partial<ApplicationProfile>) => {
    setP((prev) => ({ ...prev, ...patch }));
  };
  const contact = p.contact;
  const address = contact.address;
  const setContact = (patch: Partial<ApplicationProfile['contact']>) => {
    set({ contact: { ...contact, ...patch } });
  };
  const setAddress = (patch: Partial<ApplicationProfile['contact']['address']>) => {
    setContact({ address: { ...address, ...patch } });
  };

  return (
    <form
      noValidate
      onSubmit={(e) => {
        e.preventDefault();
        setTouched(true);
        if (Object.keys(problems).length > 0) return;
        save.mutate(profileToWire(p), {
          onSuccess: () => {
            notify({ message: t('saved') });
          },
        });
      }}
    >
      <DatesProvider settings={{ locale: i18n.resolvedLanguage ?? fallbackLocale }}>
        <Stack gap="md">
          {isDefault ? (
            <Alert color="blue" variant="light">
              {t('default')}
            </Alert>
          ) : updatedAt ? (
            <Text size="sm" c="dimmed">
              {t('updatedAt', { time: dateTime(updatedAt) })}
            </Text>
          ) : null}

          <Group_ id="profile-contact" title={t('groups.contact')} help={t('groups.contactHelp')}>
            <SimpleGrid cols={{ base: 1, sm: 2 }} spacing="sm" verticalSpacing="xs">
              <TextInput
                label={t('fields.givenName')}
                autoComplete="given-name"
                maxLength={100}
                value={contact.given_name}
                onChange={(e) => {
                  setContact({ given_name: e.currentTarget.value });
                }}
              />
              <TextInput
                label={t('fields.familyName')}
                autoComplete="family-name"
                maxLength={100}
                value={contact.family_name}
                onChange={(e) => {
                  setContact({ family_name: e.currentTarget.value });
                }}
              />
              <TextInput
                label={t('fields.email')}
                type="email"
                autoComplete="email"
                maxLength={254}
                value={contact.email}
                error={emailError}
                onChange={(e) => {
                  setContact({ email: e.currentTarget.value });
                }}
              />
              <TextInput
                label={t('fields.phone')}
                type="tel"
                autoComplete="tel"
                maxLength={40}
                value={contact.phone}
                onChange={(e) => {
                  setContact({ phone: e.currentTarget.value });
                }}
              />
              <TextInput
                label={t('fields.street')}
                autoComplete="street-address"
                maxLength={200}
                value={address.street ?? ''}
                onChange={(e) => {
                  setAddress({ street: e.currentTarget.value });
                }}
              />
              <TextInput
                label={t('fields.postalCode')}
                autoComplete="postal-code"
                maxLength={20}
                value={address.postal_code ?? ''}
                onChange={(e) => {
                  setAddress({ postal_code: e.currentTarget.value });
                }}
              />
              <TextInput
                label={t('fields.city')}
                autoComplete="address-level2"
                maxLength={100}
                value={address.city ?? ''}
                onChange={(e) => {
                  setAddress({ city: e.currentTarget.value });
                }}
              />
              <TextInput
                label={t('fields.region')}
                autoComplete="address-level1"
                maxLength={100}
                value={address.region ?? ''}
                onChange={(e) => {
                  setAddress({ region: e.currentTarget.value });
                }}
              />
              <TextInput
                label={t('fields.countryCode')}
                description={t('fields.countryCodeDescription')}
                autoComplete="country"
                maxLength={2}
                value={address.country_code ?? ''}
                error={countryError}
                onChange={(e) => {
                  setAddress({ country_code: e.currentTarget.value.toUpperCase() });
                }}
              />
            </SimpleGrid>
          </Group_>

          <Group_ id="profile-links" title={t('groups.links')} help={t('groups.linksHelp')}>
            <SimpleGrid cols={{ base: 1, sm: 3 }} spacing="sm">
              {linkKeys.map((key) => (
                <TextInput
                  key={key}
                  label={t(`fields.${key}`)}
                  type="url"
                  maxLength={300}
                  value={p.links[key] ?? ''}
                  error={problem(`links.${key}`)}
                  onChange={(e) => {
                    set({ links: { ...p.links, [key]: e.currentTarget.value } });
                  }}
                />
              ))}
            </SimpleGrid>
            <Text size="sm" fw={500}>
              {t('fields.otherLinks')}
            </Text>
            {p.links.other.map((link, index) => (
              <Group key={index} align="flex-end" gap="xs" wrap="wrap">
                <TextInput
                  style={{ flex: '1 1 8rem' }}
                  label={t('fields.linkLabel')}
                  maxLength={60}
                  value={link.label}
                  error={problem(`links.other.${String(index)}.label`)}
                  onChange={(e) => {
                    const label = e.currentTarget.value;
                    set({
                      links: { ...p.links, other: p.links.other.map((l, i) => (i === index ? { ...l, label } : l)) },
                    });
                  }}
                />
                <TextInput
                  style={{ flex: '2 1 14rem' }}
                  label={t('fields.linkUrl')}
                  type="url"
                  maxLength={300}
                  value={link.url}
                  error={problem(`links.other.${String(index)}.url`)}
                  onChange={(e) => {
                    const url = e.currentTarget.value;
                    set({
                      links: { ...p.links, other: p.links.other.map((l, i) => (i === index ? { ...l, url } : l)) },
                    });
                  }}
                />
                <ActionIcon
                  size="lg"
                  variant="subtle"
                  color="red"
                  aria-label={t('remove', { item: link.label || t('fields.linkLabel') })}
                  onClick={() => {
                    set({ links: { ...p.links, other: p.links.other.filter((_, i) => i !== index) } });
                  }}
                >
                  <IconTrash size={16} aria-hidden />
                </ActionIcon>
              </Group>
            ))}
            <Group>
              <Button
                size="xs"
                variant="light"
                leftSection={<IconPlus size={14} aria-hidden />}
                disabled={p.links.other.length >= 10}
                onClick={() => {
                  set({ links: { ...p.links, other: [...p.links.other, { label: '', url: '' }] } });
                }}
              >
                {t('fields.addLink')}
              </Button>
            </Group>
          </Group_>

          <Group_ id="profile-authorisation" title={t('groups.authorisation')} help={t('groups.authorisationHelp')}>
            <TagsInput
              label={t('fields.regions')}
              description={t('fields.regionsDescription')}
              maxTags={30}
              value={p.work_authorisation.authorised_regions}
              clearButtonProps={{ 'aria-label': t('fields.clear') }}
              onChange={(authorised_regions) => {
                set({ work_authorisation: { ...p.work_authorisation, authorised_regions } });
              }}
            />
            <Switch
              label={t('fields.needsSponsorship')}
              checked={p.work_authorisation.needs_sponsorship}
              onChange={(e) => {
                set({ work_authorisation: { ...p.work_authorisation, needs_sponsorship: e.currentTarget.checked } });
              }}
            />
            <Textarea
              label={t('fields.visaStatus')}
              autosize
              minRows={2}
              maxLength={500}
              value={p.work_authorisation.visa_status}
              onChange={(e) => {
                set({ work_authorisation: { ...p.work_authorisation, visa_status: e.currentTarget.value } });
              }}
            />
          </Group_>

          <Group_ id="profile-salary" title={t('groups.salary')} help={t('groups.salaryHelp')}>
            <MoneyInput
              value={p.salary?.amount ?? null}
              amountLabel={t('fields.amount')}
              currencyLabel={t('fields.currency')}
              defaultCurrency={i18n.resolvedLanguage === 'hu' ? 'HUF' : 'EUR'}
              error={currencyError}
              onChange={(amount) => {
                set({
                  salary: amount
                    ? { period: p.salary?.period ?? 'year', negotiable: p.salary?.negotiable ?? false, amount }
                    : undefined,
                });
              }}
            />
            <Group gap="lg" align="flex-end">
              <Select
                label={t('fields.period')}
                w={160}
                allowDeselect={false}
                disabled={!p.salary}
                value={p.salary?.period ?? 'year'}
                data={periods.map((v) => ({ value: v, label: t(`periods.${v}`) }))}
                onChange={(v) => {
                  const period = periods.find((x) => x === v);
                  if (p.salary && period) set({ salary: { ...p.salary, period } });
                }}
              />
              <Switch
                label={t('fields.negotiable')}
                disabled={!p.salary}
                checked={p.salary?.negotiable ?? false}
                onChange={(e) => {
                  if (p.salary) set({ salary: { ...p.salary, negotiable: e.currentTarget.checked } });
                }}
              />
            </Group>
          </Group_>

          <Group_ id="profile-availability" title={t('groups.availability')} help={t('groups.availabilityHelp')}>
            <SimpleGrid cols={{ base: 1, sm: 3 }} spacing="sm">
              <NumberInput
                label={t('fields.noticeDays')}
                min={0}
                max={365}
                allowDecimal={false}
                allowNegative={false}
                value={p.notice_period_days ?? ''}
                onChange={(v) => {
                  set({ notice_period_days: typeof v === 'number' ? v : undefined });
                }}
              />
              <TextInput
                label={t('fields.noticeText')}
                description={t('fields.noticeTextDescription')}
                maxLength={200}
                value={p.notice_period_text}
                onChange={(e) => {
                  set({ notice_period_text: e.currentTarget.value });
                }}
              />
              <DateInput
                label={t('fields.earliestStart')}
                placeholder={t('fields.datePlaceholder')}
                clearable
                clearButtonProps={{ 'aria-label': t('fields.clear') }}
                valueFormat="YYYY-MM-DD"
                value={p.earliest_start ?? null}
                onChange={(v) => {
                  set({ earliest_start: v ?? undefined });
                }}
              />
            </SimpleGrid>
          </Group_>

          <Group_ id="profile-relocation" title={t('groups.relocation')}>
            <Switch
              label={t('fields.relocationWilling')}
              checked={p.relocation.willing}
              onChange={(e) => {
                set({ relocation: { ...p.relocation, willing: e.currentTarget.checked } });
              }}
            />
            <TagsInput
              label={t('fields.relocationRegions')}
              maxTags={30}
              value={p.relocation.regions}
              clearButtonProps={{ 'aria-label': t('fields.clear') }}
              onChange={(regions) => {
                set({ relocation: { ...p.relocation, regions } });
              }}
            />
            <Stack gap={4}>
              <Text size="sm" fw={500} id="profile-remote">
                {t('fields.remotePreference')}
              </Text>
              <SegmentedControl
                aria-labelledby="profile-remote"
                value={p.remote_preference}
                data={remotes.map((v) => ({ value: v, label: t(`remote.${v}`) }))}
                onChange={(v) => {
                  const remote = remotes.find((x) => x === v);
                  if (remote) set({ remote_preference: remote });
                }}
              />
            </Stack>
          </Group_>

          <Group_ id="profile-licence" title={t('groups.licence')}>
            <Switch
              label={t('fields.hasLicence')}
              checked={p.driving_licence.has}
              onChange={(e) => {
                set({ driving_licence: { ...p.driving_licence, has: e.currentTarget.checked } });
              }}
            />
            <TagsInput
              label={t('fields.licenceCategories')}
              description={t('fields.licenceCategoriesDescription')}
              maxTags={20}
              disabled={!p.driving_licence.has}
              value={p.driving_licence.categories}
              clearButtonProps={{ 'aria-label': t('fields.clear') }}
              onChange={(categories) => {
                set({ driving_licence: { ...p.driving_licence, categories } });
              }}
            />
          </Group_>

          <Group_ id="profile-references" title={t('groups.references')} help={t('groups.referencesHelp')}>
            {p.references.map((r, index) => {
              const name = r.name || t('fields.reference', { number: index + 1 });
              const update = (patch: Partial<typeof r>) => {
                set({ references: p.references.map((x, i) => (i === index ? { ...x, ...patch } : x)) });
              };
              return (
                <Paper key={index} withBorder p="sm" component="article" aria-label={name}>
                  <Group align="flex-end" gap="xs" wrap="wrap">
                    <TextInput
                      style={{ flex: '1 1 10rem' }}
                      label={t('fields.referenceName')}
                      required
                      maxLength={100}
                      value={r.name}
                      error={problem(`references.${String(index)}.name`)}
                      onChange={(e) => {
                        update({ name: e.currentTarget.value });
                      }}
                    />
                    <TextInput
                      style={{ flex: '1 1 10rem' }}
                      label={t('fields.referenceRelation')}
                      maxLength={100}
                      value={r.relation}
                      onChange={(e) => {
                        update({ relation: e.currentTarget.value });
                      }}
                    />
                    <TextInput
                      style={{ flex: '1 1 12rem' }}
                      label={t('fields.referenceContact')}
                      maxLength={200}
                      value={r.contact}
                      onChange={(e) => {
                        update({ contact: e.currentTarget.value });
                      }}
                    />
                    <ActionIcon
                      size="lg"
                      variant="subtle"
                      color="red"
                      aria-label={t('remove', { item: name })}
                      onClick={() => {
                        set({ references: p.references.filter((_, i) => i !== index) });
                      }}
                    >
                      <IconTrash size={16} aria-hidden />
                    </ActionIcon>
                  </Group>
                </Paper>
              );
            })}
            <Group>
              <Button
                size="xs"
                variant="light"
                leftSection={<IconPlus size={14} aria-hidden />}
                disabled={p.references.length >= 10}
                onClick={() => {
                  set({ references: [...p.references, { name: '', relation: '', contact: '' }] });
                }}
              >
                {t('fields.addReference')}
              </Button>
            </Group>
          </Group_>

          <Group_ id="profile-languages" title={t('groups.languages')} help={t('groups.languagesHelp')}>
            <Anchor component={Link} to="/cv" size="sm">
              {t('goToCv')}
            </Anchor>
          </Group_>

          {save.isError ? <ErrorDisplay error={save.error} /> : null}
          <Group>
            <Button type="submit" loading={save.isPending}>
              {t('save')}
            </Button>
          </Group>
        </Stack>
      </DatesProvider>
    </form>
  );
}

export default function ProfilePage(): JSX.Element {
  const { t } = useTranslation('profile');
  const profile = useApplicationProfile();
  return (
    <Stack gap="md">
      <div>
        <Title order={1}>{t('title')}</Title>
        <Text mt="xs">{t('intro')}</Text>
      </div>
      {profile.isPending ? <LoadingState /> : null}
      {profile.isError ? <ErrorDisplay error={profile.error} onRetry={() => void profile.refetch()} /> : null}
      {profile.isSuccess ? (
        <ProfileForm
          key={profile.data.updated_at ?? 'default'}
          initial={profile.data.profile}
          isDefault={profile.data.is_default}
          updatedAt={profile.data.updated_at}
        />
      ) : null}
    </Stack>
  );
}
