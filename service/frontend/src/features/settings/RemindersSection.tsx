import { Button, Checkbox, Group, NumberInput, Paper, Select, Stack, Switch, Text, Title } from '@mantine/core';
import { memo, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { Schemas } from '@/shared/api/client';
import { ErrorDisplay } from '@/shared/ui/ErrorDisplay';
import { LoadingState } from '@/shared/ui/LoadingState';
import { notify } from '@/shared/ui/notify';
import { useSaveReminderSettings } from './mutations';
import { useReminderSettings } from './queries';
import { browserTimeZone, dayChoices, followUpDaysOf, followUpRange, maxDeadlineReminders, timeZones } from './reminders';

type ReminderSettings = Schemas['ReminderSettings'];

interface TimeZoneFieldProps {
  value: string;
  zones: string[];
  browserZone: string | null;
  onChange: (zone: string) => void;
}

/**
 * The time zone picker: every zone the browser knows (Intl), searchable. The long list is given to
 * the picker only while it is open, and the field is memoised: the rest of the form changes far
 * more often than the zone.
 */
const TimeZoneField = memo(function TimeZoneField({ value, zones, browserZone, onChange }: TimeZoneFieldProps) {
  const { t } = useTranslation('settings');
  const [open, setOpen] = useState(false);
  return (
    <Stack gap="xs">
      <Select
        label={t('reminders.timeZone')}
        description={t('reminders.timeZoneDescription')}
        data={open ? zones : [value]}
        value={value}
        onChange={(zone) => {
          if (zone) onChange(zone);
        }}
        onDropdownOpen={() => {
          setOpen(true);
        }}
        onDropdownClose={() => {
          setOpen(false);
        }}
        searchable
        allowDeselect={false}
        nothingFoundMessage={t('reminders.noTimeZone')}
        maw={360}
      />
      {browserZone && browserZone !== value && zones.includes(browserZone) ? (
        <Group>
          <Button
            variant="subtle"
            size="xs"
            onClick={() => {
              onChange(browserZone);
            }}
          >
            {t('reminders.useBrowserZone', { zone: browserZone })}
          </Button>
        </Group>
      ) : null}
    </Stack>
  );
});

function RemindersForm({ settings }: { settings: ReminderSettings }) {
  const { t } = useTranslation('settings');
  const [enabled, setEnabled] = useState(settings.enabled);
  const [days, setDays] = useState<number[]>(settings.deadline_days_before);
  const [followUp, setFollowUp] = useState(settings.follow_up_after_days !== null);
  const [followUpDays, setFollowUpDays] = useState<number | string>(settings.follow_up_after_days ?? 7);
  const [followUpError, setFollowUpError] = useState<string | null>(null);
  const [timeZone, setTimeZone] = useState(settings.time_zone);
  const save = useSaveReminderSettings();
  const zones = useMemo(() => timeZones(settings.time_zone), [settings.time_zone]);
  const browserZone = browserTimeZone();
  const dayOptions = useMemo(() => dayChoices(settings.deadline_days_before), [settings.deadline_days_before]);

  const submit = () => {
    const after = followUpDaysOf(followUpDays);
    if (followUp && after === null) {
      setFollowUpError(t('reminders.followUpRange', { min: followUpRange.min, max: followUpRange.max }));
      return;
    }
    setFollowUpError(null);
    save.mutate(
      {
        enabled,
        deadline_days_before: [...days].sort((a, b) => b - a),
        follow_up_after_days: followUp ? after : null,
        time_zone: timeZone,
      },
      {
        onSuccess: () => {
          notify({ message: t('reminders.saved') });
        },
      },
    );
  };

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
      noValidate
    >
      <Stack gap="md">
        <Switch
          label={t('reminders.enabled')}
          description={t('reminders.enabledDescription')}
          checked={enabled}
          onChange={(event) => {
            setEnabled(event.currentTarget.checked);
          }}
        />
        <Checkbox.Group
          label={t('reminders.deadline')}
          description={t('reminders.deadlineDescription', { max: maxDeadlineReminders })}
          value={days.map(String)}
          onChange={(values) => {
            setDays(values.map(Number).slice(0, maxDeadlineReminders));
          }}
        >
          <Group mt="xs" gap="md">
            {dayOptions.map((d) => (
              <Checkbox
                key={d}
                value={String(d)}
                label={d === 0 ? t('reminders.onTheDay') : t('reminders.daysBefore', { count: d })}
                disabled={!enabled || (!days.includes(d) && days.length >= maxDeadlineReminders)}
              />
            ))}
          </Group>
        </Checkbox.Group>
        <Stack gap="xs">
          <Checkbox
            label={t('reminders.followUp')}
            description={t('reminders.followUpDescription')}
            checked={followUp}
            disabled={!enabled}
            onChange={(event) => {
              setFollowUp(event.currentTarget.checked);
            }}
          />
          <NumberInput
            label={t('reminders.followUpDays')}
            value={followUpDays}
            onChange={setFollowUpDays}
            min={followUpRange.min}
            max={followUpRange.max}
            allowDecimal={false}
            allowNegative={false}
            disabled={!enabled || !followUp}
            error={followUpError}
            maw={240}
          />
        </Stack>
        <TimeZoneField value={timeZone} zones={zones} browserZone={browserZone} onChange={setTimeZone} />
        {save.isError ? <ErrorDisplay error={save.error} /> : null}
        <Group>
          <Button type="submit" loading={save.isPending}>
            {t('reminders.save')}
          </Button>
        </Group>
      </Stack>
    </form>
  );
}

/** The "Reminders" card: when the deadline and follow-up reminders of job listings come. */
export function RemindersSection() {
  const { t } = useTranslation('settings');
  const settings = useReminderSettings();
  return (
    <Paper withBorder p="md" component="section" aria-labelledby="settings-reminders">
      <Title order={2} size="h3" id="settings-reminders">
        {t('reminders.title')}
      </Title>
      <Text size="sm" mb="md">
        {t('reminders.description')}
      </Text>
      {settings.isPending ? <LoadingState /> : null}
      {settings.isError ? <ErrorDisplay error={settings.error} onRetry={() => void settings.refetch()} /> : null}
      {settings.isSuccess ? <RemindersForm settings={settings.data} /> : null}
    </Paper>
  );
}
