import { Button, Group, SegmentedControl, Stack, Tabs, Text, TextInput, Title } from '@mantine/core';
import { useDebouncedValue } from '@mantine/hooks';
import { IconPlus, IconSearch } from '@tabler/icons-react';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import { ListingBoard } from './ListingBoard';
import { ListingList } from './ListingList';
import { listTabs, tabStatuses, type ListTab } from './status';

const views = ['list', 'board'] as const;
type View = (typeof views)[number];

function readTab(value: string | null): ListTab {
  return listTabs.find((tab) => tab === value) ?? 'active';
}

/** The listings: a list with status tabs or the board, both searchable. View, tab and search live in the address. */
export function ListingsOverview() {
  const { t } = useTranslation('jobs');
  const [params, setParams] = useSearchParams();
  const view: View = params.get('view') === 'board' ? 'board' : 'list';
  const tab = readTab(params.get('tab'));
  const [search, setSearch] = useState(params.get('q') ?? '');
  const [q] = useDebouncedValue(search.trim(), 300);
  const urlQ = params.get('q') ?? '';

  useEffect(() => {
    if (urlQ === q) return;
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (q) next.set('q', q);
        else next.delete('q');
        return next;
      },
      { replace: true },
    );
  }, [q, urlQ, setParams]);

  const setParam = (key: 'view' | 'tab', value: string, fallback: View | ListTab) => {
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        if (value === fallback) next.delete(key);
        else next.set(key, value);
        return next;
      },
      { replace: true },
    );
  };
  const viewData = views.map((v) => ({ value: v, label: t(`views.${v}`) }));

  return (
    <Stack gap="lg">
      <Group justify="space-between" align="flex-start" wrap="wrap" gap="sm">
        <div>
          <Title order={1}>{t('title')}</Title>
          <Text mt="xs">{t('intro')}</Text>
        </div>
        <Button component={Link} to="/jobs?new=1" leftSection={<IconPlus size={16} aria-hidden />}>
          {t('add')}
        </Button>
      </Group>
      <Group justify="space-between" align="flex-end" wrap="wrap" gap="sm">
        <SegmentedControl
          aria-label={t('views.label')}
          data={viewData}
          value={view}
          onChange={(value) => {
            setParam('view', value, 'list');
          }}
        />
        <TextInput
          label={t('search.label')}
          placeholder={t('search.placeholder')}
          leftSection={<IconSearch size={16} aria-hidden />}
          value={search}
          onChange={(event) => {
            setSearch(event.currentTarget.value);
          }}
          type="search"
          maxLength={200}
          style={{ flex: '1 1 16rem', maxWidth: '28rem' }}
        />
      </Group>
      {view === 'board' ? (
        <ListingBoard q={q} />
      ) : (
        <Tabs
          value={tab}
          onChange={(value) => {
            setParam('tab', readTab(value), 'active');
          }}
          keepMounted={false}
        >
          <Tabs.List aria-label={t('tabs.label')}>
            {listTabs.map((value) => (
              <Tabs.Tab key={value} value={value}>
                {value === 'active' || value === 'all' ? t(`tabs.${value}`) : t(`status.${value}`)}
              </Tabs.Tab>
            ))}
          </Tabs.List>
          {listTabs.map((value) => (
            <Tabs.Panel key={value} value={value} pt="md">
              <ListingList filter={{ statuses: tabStatuses(value), q }} />
            </Tabs.Panel>
          ))}
        </Tabs>
      )}
    </Stack>
  );
}
