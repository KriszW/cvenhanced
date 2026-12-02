import { Button, Text, Title } from '@mantine/core';
import { IconArrowRight } from '@tabler/icons-react';
import type { JSX } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useMe } from '@/shared/auth/queries';
import { useFormatters } from '@/shared/i18n/format';
import { homeCards, type HomeCard } from './cards';
import { useMainCvUpdatedAt } from './queries';

/** The main CV card's line: when it was last saved, or that it is still the sample. */
function MainCvUpdated() {
  const { t } = useTranslation('home');
  const { dateTime } = useFormatters();
  const updated = useMainCvUpdatedAt();
  if (!updated.isSuccess) return null;
  return (
    <Text className="cve-home-card-meta">
      {updated.data ? t('mainCvUpdated', { time: dateTime(updated.data) }) : t('mainCvSample')}
    </Text>
  );
}

/** Bespoke geometric CV document sheet diagram for the lead studio card (CSS-token driven). */
function CvSheetDiagram() {
  return (
    <svg viewBox="0 0 130 168" fill="none" aria-hidden className="cve-home-sheet-preview">
      <rect x={8} y={10} width={54} height={7} rx={2} fill="var(--cve-brand-ink)" opacity={0.88} />
      <rect x={8} y={23} width={82} height={3.5} rx={1.75} fill="currentColor" opacity={0.45} />
      <line x1={8} y1={36} x2={122} y2={36} stroke="currentColor" strokeOpacity={0.22} strokeWidth={1} />
      <rect x={8} y={45} width={32} height={4} rx={1.5} fill="var(--cve-brand-ink)" opacity={0.72} />
      <rect x={8} y={55} width={108} height={3.5} rx={1.75} fill="currentColor" opacity={0.52} />
      <rect x={8} y={63} width={96} height={3.5} rx={1.75} fill="currentColor" opacity={0.38} />
      <rect x={8} y={71} width={102} height={3.5} rx={1.75} fill="currentColor" opacity={0.38} />
      <line x1={8} y1={86} x2={122} y2={86} stroke="currentColor" strokeOpacity={0.18} strokeWidth={1} />
      <rect x={8} y={95} width={38} height={4} rx={1.5} fill="var(--cve-brand-ink)" opacity={0.72} />
      <rect x={8} y={105} width={112} height={3.5} rx={1.75} fill="currentColor" opacity={0.52} />
      <rect x={8} y={113} width={88} height={3.5} rx={1.75} fill="currentColor" opacity={0.38} />
      <rect x={8} y={121} width={94} height={3.5} rx={1.75} fill="currentColor" opacity={0.32} />
      <rect x={8} y={138} width={28} height={14} rx={3} fill="var(--cve-brand-tint-strong)" />
      <rect x={42} y={138} width={34} height={14} rx={3} fill="var(--cve-brand-tint)" />
      <rect x={82} y={138} width={26} height={14} rx={3} fill="var(--cve-brand-tint)" />
    </svg>
  );
}

function cardVariantClass(key: HomeCard['key']): string {
  switch (key) {
    case 'mainCv':
      return 'cve-home-card cve-home-card--lead';
    case 'jobs':
      return 'cve-home-card cve-home-card--secondary';
    case 'extension':
      return 'cve-home-card cve-home-card--companion';
    default:
      return 'cve-home-card cve-home-card--craft';
  }
}

function HomeCardView({ card }: { card: HomeCard }) {
  const { t } = useTranslation('home');
  const Icon = card.icon;
  const title = t(`cards.${card.key}.title`);
  const actionLabel = card.action ? t(card.action) : t('open', { name: title });
  const isLead = card.key === 'mainCv';

  if (isLead) {
    return (
      <article className={cardVariantClass(card.key)}>
        <div className="cve-home-lead-layout">
          <div className="cve-home-lead-content">
            <div>
              <div className="cve-home-card-head">
                <span className="cve-home-icon-mark" aria-hidden>
                  <Icon size={20} stroke={1.75} aria-hidden />
                </span>
                <Title order={2}>{title}</Title>
              </div>
              <Text className="cve-home-card-desc">{t(`cards.${card.key}.description`)}</Text>
              <MainCvUpdated />
            </div>
            <div className="cve-home-card-footer">
              <Button
                component={Link}
                to={card.path}
                rightSection={<IconArrowRight size={16} aria-hidden className="cve-action-arrow" />}
              >
                {actionLabel}
              </Button>
            </div>
          </div>
          <CvSheetDiagram />
        </div>
      </article>
    );
  }

  return (
    <article className={cardVariantClass(card.key)}>
      <div>
        <div className="cve-home-card-head">
          <span className="cve-home-icon-mark" aria-hidden>
            <Icon size={19} stroke={1.75} aria-hidden />
          </span>
          <Title order={2}>{title}</Title>
        </div>
        <Text className="cve-home-card-desc">{t(`cards.${card.key}.description`)}</Text>
      </div>
      <div className="cve-home-card-footer">
        <Link to={card.path} className="cve-home-quiet-action">
          <span>{actionLabel}</span>
          <IconArrowRight size={15} stroke={2} aria-hidden className="cve-action-arrow" />
        </Link>
      </div>
    </article>
  );
}

// Editorial workspace order: lead Main CV + Jobs row, two balanced 3-column studio strips, full-width extension companion.
const layoutOrder: readonly HomeCard['key'][] = [
  'mainCv',
  'jobs',
  'importCv',
  'improveCv',
  'tailored',
  'discover',
  'searchProfile',
  'alerts',
  'extension',
];

export default function HomePage(): JSX.Element {
  const { t } = useTranslation('home');
  const me = useMe();
  const name = me.data?.display_name;
  const orderedCards = layoutOrder
    .map((key) => homeCards.find((c) => c.key === key))
    .filter((c): c is HomeCard => c !== undefined);

  return (
    <div className="cve-home">
      <header className="cve-home-header">
        <Title order={1}>{name ? t('greetingNamed', { name }) : t('greeting')}</Title>
        <Text className="cve-home-intro">{t('intro')}</Text>
      </header>
      <section className="cve-home-grid" aria-label={t('cardsLabel')}>
        {orderedCards.map((card) => (
          <HomeCardView key={card.key} card={card} />
        ))}
      </section>
    </div>
  );
}
