import { Badge, NavLink, Text } from '@mantine/core';
import { Fragment, type JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { NavLink as RouterNavLink, useMatch } from 'react-router';
import { featureCategories, type AnyFeatureManifest, type FeatureCategory } from '@/shared/registry';
import { useFeatureTitle } from './useFeatureTitle';

function DrawerNavItem({ feature, onNavigate }: { feature: AnyFeatureManifest; onNavigate: () => void }) {
  const { t } = useTranslation();
  const title = useFeatureTitle(feature);
  const active = useMatch({ path: feature.path, end: feature.path === '/' }) !== null;
  const Icon = feature.icon;
  return (
    <NavLink
      component={RouterNavLink}
      to={feature.path}
      end={feature.path === '/'}
      label={title}
      active={active}
      className="cve-nav-item"
      leftSection={<Icon size={18} stroke={1.75} aria-hidden />}
      rightSection={
        feature.status === 'ready' ? undefined : (
          <Badge size="xs" variant="outline" color="gray">
            {t(`status.${feature.status}`)}
          </Badge>
        )
      }
      onClick={onNavigate}
    />
  );
}

function TopBarNavItem({ feature, onNavigate }: { feature: AnyFeatureManifest; onNavigate: () => void }) {
  const { t } = useTranslation();
  const title = useFeatureTitle(feature);
  const active = useMatch({ path: feature.path, end: feature.path === '/' }) !== null;
  return (
    <RouterNavLink
      to={feature.path}
      end={feature.path === '/'}
      className="cve-topbar-link"
      data-active={active ? 'true' : undefined}
      onClick={onNavigate}
    >
      <span className="cve-topbar-link-label">{title}</span>
      {feature.status === 'ready' ? null : (
        <Badge size="xs" variant="outline" color="gray">
          {t(`status.${feature.status}`)}
        </Badge>
      )}
    </RouterNavLink>
  );
}

interface NavGroupData {
  category: FeatureCategory;
  items: AnyFeatureManifest[];
}

/** The main menu, generated from the registry and grouped by workflow category. */
export function Navigation({
  features,
  onNavigate,
  variant = 'drawer',
}: {
  features: readonly AnyFeatureManifest[];
  onNavigate: () => void;
  variant?: 'topbar' | 'drawer';
}): JSX.Element {
  const { t } = useTranslation();
  const groups: NavGroupData[] = featureCategories
    .map((category) => ({
      category,
      items: features.filter((f) => f.nav && f.category === category),
    }))
    .filter((group) => group.items.length > 0);

  if (variant === 'topbar') {
    const primaryGroups = groups.filter((g) => g.category !== 'account');
    const accountGroup = groups.find((g) => g.category === 'account');
    return (
      <div className="cve-topbar-track">
        <div className="cve-topbar-primary">
          {primaryGroups.map((group, index) => (
            <Fragment key={group.category}>
              {index > 0 ? <span className="cve-topbar-divider" aria-hidden /> : null}
              <div role="group" aria-label={t(`categories.${group.category}`)} className="cve-topbar-group">
                {group.items.map((feature) => (
                  <TopBarNavItem key={feature.id} feature={feature} onNavigate={onNavigate} />
                ))}
              </div>
            </Fragment>
          ))}
        </div>
        {accountGroup ? (
          <div
            role="group"
            aria-label={t(`categories.${accountGroup.category}`)}
            className="cve-topbar-group cve-topbar-group--end"
          >
            {accountGroup.items.map((feature) => (
              <TopBarNavItem key={feature.id} feature={feature} onNavigate={onNavigate} />
            ))}
          </div>
        ) : null}
      </div>
    );
  }

  return (
    <div>
      {groups.map(({ category, items }) => {
        const headingId = `nav-category-${category}`;
        const showLabel = category !== 'overview';
        return (
          <div
            key={category}
            role="group"
            aria-labelledby={showLabel ? headingId : undefined}
            aria-label={showLabel ? undefined : t(`categories.${category}`)}
            className="cve-nav-group"
          >
            {showLabel ? (
              <Text id={headingId} className="cve-nav-label">
                {t(`categories.${category}`)}
              </Text>
            ) : null}
            {items.map((feature) => (
              <DrawerNavItem key={feature.id} feature={feature} onNavigate={onNavigate} />
            ))}
          </div>
        );
      })}
    </div>
  );
}
