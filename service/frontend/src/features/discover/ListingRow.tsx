import { Anchor, Badge, Button, Group, Paper, Text, Tooltip, VisuallyHidden } from '@mantine/core';
import {
  IconArrowBackUp,
  IconBookmark,
  IconEyeOff,
  IconLanguage,
  IconMapPin,
  IconSend,
  IconSparkles,
} from '@tabler/icons-react';
import { memo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useFormatters } from '@/shared/i18n/format';
import { salaryText, whereText } from './describe';
import classes from './DiscoverPage.module.css';
import type { ListingState } from './mutations';
import type { Listing } from './queries';
import { WorkModeBadge } from './WorkModeBadge';

const stateColor: Record<Exclude<ListingState, 'none'>, string> = {
  saved: 'accent',
  applied: 'blue',
  dismissed: 'gray',
};

export const ROW_TECH = 4;

interface ListingRowProps {
  listing: Listing;
  now: number;
  href: string;
  state: unknown;
  onMark: (listing: Listing, state: ListingState) => void;
  marking: boolean;
  onTrack: (id: string) => void;
  tracking: boolean;
}

function Field({ label, children, className }: { label: string; children: ReactNode; className?: string | undefined }) {
  return (
    <div className={className}>
      <VisuallyHidden>{label}</VisuallyHidden>
      {children}
    </div>
  );
}

function RowAction({
  icon,
  disabled,
  loading = false,
  variant = 'subtle',
  color = 'gray',
  onClick,
  'data-testid': testId,
  children,
}: {
  icon: ReactNode;
  disabled: boolean;
  loading?: boolean;
  variant?: 'subtle' | 'light';
  color?: string;
  onClick: () => void;
  'data-testid'?: string;
  children: ReactNode;
}) {
  return (
    <Button
      size="compact-sm"
      variant={variant}
      color={color}
      leftSection={icon}
      disabled={disabled}
      loading={loading}
      onClick={onClick}
      className={classes['action']}
      data-testid={testId}
    >
      {children}
    </Button>
  );
}

export const ListingRow = memo(function ListingRow({
  listing,
  now,
  href,
  state,
  onMark,
  marking,
  onTrack,
  tracking,
}: ListingRowProps) {
  const { t } = useTranslation('discover');
  const f = useFormatters();
  const shownTech = listing.tech.slice(0, ROW_TECH);
  const moreTech = listing.tech.slice(ROW_TECH);
  const salary = listing.salary === undefined ? '' : salaryText(listing.salary, t, f);

  return (
    <Paper
      component="li"
      withBorder
      className={classes['row']}
      data-new={!listing.seen || undefined}
      data-state={listing.state}
      aria-label={t('row.label', { title: listing.title, company: listing.company })}
    >
      <div className={classes['head']}>
        <div className={classes['titleBlock']}>
          {!listing.seen || listing.state !== 'none' ? (
            <Group gap={6} wrap="wrap" className={classes['flags']}>
              {!listing.seen ? (
                <Badge size="sm" variant="filled" data-testid="new-marker">
                  {t('row.new')}
                </Badge>
              ) : null}
              {listing.state !== 'none' ? (
                <Badge size="sm" variant="light" color={stateColor[listing.state]} data-testid="state-badge">
                  {t(`state.${listing.state}`)}
                </Badge>
              ) : null}
            </Group>
          ) : null}
          <Anchor component={Link} to={href} state={state} className={classes['title']}>
            {listing.title}
          </Anchor>
          <Field label={t('row.company')}>
            <Text size="sm" c="dimmed" fw={500}>
              {listing.company}
            </Text>
          </Field>
        </div>
        <div className={classes['side']}>
          <Field label={t('row.posted')} className={classes['when']}>
            <Text size="sm" c="dimmed" component="span">
              <time dateTime={listing.posted_at} title={f.dateTime(listing.posted_at)}>
                {f.relative(listing.posted_at, now)}
              </time>
              {listing.posted_at_estimated ? (
                <Tooltip label={t('row.estimatedHint')} multiline w={260}>
                  <Badge size="xs" variant="outline" color="gray" ml={6} className={classes['estimated']}>
                    {t('row.estimated')}
                  </Badge>
                </Tooltip>
              ) : null}
            </Text>
          </Field>
          {salary !== '' ? (
            <Field label={t('row.salary')}>
              <Text size="sm" fw={600} className={classes['salary']} data-testid="salary">
                {salary}
              </Text>
            </Field>
          ) : null}
        </div>
      </div>

      <Group gap="sm" wrap="wrap" align="center">
        <WorkModeBadge mode={listing.work_mode} />
        <Field label={t('row.where')} className={classes['where']}>
          <IconMapPin size={14} aria-hidden className={classes['whereIcon']} />
          <Text size="sm" component="span">
            {whereText(listing, t, f)}
          </Text>
        </Field>
        {listing.required_languages.length > 0 ? (
          <Field label={t('row.languages')} className={classes['where']}>
            <IconLanguage size={14} aria-hidden className={classes['whereIcon']} />
            <Text size="sm" component="span" data-testid="languages">
              {f.list(listing.required_languages.map((code) => f.language(code)))}
            </Text>
          </Field>
        ) : null}
      </Group>

      {listing.tech.length > 0 ? (
        <Field label={t('row.tech')}>
          <Group gap={6} wrap="wrap">
            {shownTech.map((name) => (
              <Badge key={name} variant="default" size="md" tt="none" fw={500}>
                {name}
              </Badge>
            ))}
            {moreTech.length > 0 ? (
              <Badge variant="default" size="md" tt="none" fw={500} title={f.list(moreTech)}>
                <span aria-hidden>{t('row.moreTech', { count: moreTech.length })}</span>
                <VisuallyHidden>{t('row.moreTechLabel', { count: moreTech.length, names: f.list(moreTech) })}</VisuallyHidden>
              </Badge>
            ) : null}
          </Group>
        </Field>
      ) : null}

      <div className={classes['foot']}>
        <Field label={t('row.sources')} className={classes['sources']}>
          <Group gap={4} wrap="wrap">
            {listing.sources.map((s) => (
              <Badge key={s.key} variant="outline" color="gray" size="sm" tt="none" fw={500}>
                {s.name}
              </Badge>
            ))}
          </Group>
        </Field>
        <Group gap={4} wrap="wrap" role="group" aria-label={t('row.actions', { title: listing.title })}>
          <RowAction
            icon={<IconSparkles size={15} aria-hidden />}
            variant="light"
            color="brand"
            disabled={tracking}
            loading={tracking}
            onClick={() => {
              onTrack(listing.id);
            }}
            data-testid="track-listing-row"
          >
            {t('action.trackTailor')}
          </RowAction>
          {listing.state === 'none' ? (
            <>
              <RowAction
                icon={<IconBookmark size={16} aria-hidden />}
                disabled={marking}
                onClick={() => {
                  onMark(listing, 'saved');
                }}
              >
                {t('action.save')}
              </RowAction>
              <RowAction
                icon={<IconSend size={16} aria-hidden />}
                disabled={marking}
                onClick={() => {
                  onMark(listing, 'applied');
                }}
              >
                {t('action.applied')}
              </RowAction>
              <RowAction
                icon={<IconEyeOff size={16} aria-hidden />}
                disabled={marking}
                onClick={() => {
                  onMark(listing, 'dismissed');
                }}
              >
                {t('action.dismiss')}
              </RowAction>
            </>
          ) : (
            <RowAction
              icon={<IconArrowBackUp size={16} aria-hidden />}
              disabled={marking}
              onClick={() => {
                onMark(listing, 'none');
              }}
            >
              {t('action.undo')}
            </RowAction>
          )}
        </Group>
      </div>
    </Paper>
  );
});
