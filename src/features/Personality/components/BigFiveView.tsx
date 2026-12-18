'use client';

import type {
  PersonalityBigFiveDomain,
  PersonalityBigFiveFacet,
  PersonalityFacetObservation,
  PersonalityFacetTier,
} from '@lobechat/types';
import { ActionIcon, Empty, Icon, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { ChevronDownIcon, TelescopeIcon } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { BIG_FIVE_FACET_KEYS, COVERAGE_KEYS, DOMAIN_KEYS, TIER_KEYS } from '../i18nKeys';
import {
  BIG_FIVE_DOMAIN_ORDER,
  canConcludeDomain,
  getFacetObservation,
  getFacetsOfDomain,
  hasObservedFacet,
  type TraitSelection,
} from '../model';
import { styles } from '../style';

interface BigFiveViewProps {
  observations?: PersonalityFacetObservation[];
  onSelect: (selection: TraitSelection) => void;
}

/** The level word for a facet the row carries no observation for. */
const NO_OBSERVATION_TIER: PersonalityFacetTier = 'none';

const FacetRow = ({
  facet,
  observation,
  onSelect,
}: {
  facet: PersonalityBigFiveFacet;
  observation?: PersonalityFacetObservation;
  onSelect: (selection: TraitSelection) => void;
}) => {
  const { t } = useTranslation('memory');
  const facetName = t(BIG_FIVE_FACET_KEYS[facet]);
  const tier = observation?.tier ?? NO_OBSERVATION_TIER;

  return (
    <button
      aria-label={t('personality.openTrait', { name: facetName })}
      className={stylex.props(styles.rowButton).className}
      type={'button'}
      onClick={() => onSelect({ id: facet, kind: 'facet' })}
    >
      <span className={stylex.props(styles.facetId).className}>{facet}</span>
      <div className={stylex.props(styles.rowLabel).className}>
        <Text fontSize={13}>{facetName}</Text>
        <Text fontSize={12} type={'secondary'}>
          {observation ? t(COVERAGE_KEYS[observation.coverage]) : t(COVERAGE_KEYS.none)}
        </Text>
        {tier === 'none' && (
          <Text fontSize={12} type={'secondary'}>
            {t('personality.bigFive.level.noneHint')}
          </Text>
        )}
      </div>
      <Text strong style={{ flex: 'none' }}>
        {t(TIER_KEYS[tier])}
      </Text>
    </button>
  );
};

const DomainCard = ({
  domain,
  observations,
  onSelect,
}: {
  domain: PersonalityBigFiveDomain;
  observations?: PersonalityFacetObservation[];
  onSelect: (selection: TraitSelection) => void;
}) => {
  const { t } = useTranslation('memory');
  const [open, setOpen] = useState(true);
  const name = t(DOMAIN_KEYS[domain]);
  const listId = `personality-domain-${domain}-facets`;
  const canConclude = canConcludeDomain(observations, domain);

  return (
    <div className={stylex.props(styles.domainCard).className}>
      <div className={stylex.props(styles.domainHeader).className}>
        <button
          aria-label={t('personality.openTrait', { name })}
          className={stylex.props(styles.rowButton).className}
          style={{ alignItems: 'flex-start' }}
          type={'button'}
          onClick={() => onSelect({ id: domain, kind: 'domain' })}
        >
          <div className={stylex.props(styles.rowLabel).className}>
            <Text strong>{name}</Text>
            <Text fontSize={12} type={'secondary'}>
              {t(
                canConclude
                  ? 'personality.bigFive.domain.observed'
                  : 'personality.bigFive.domain.insufficient',
              )}
            </Text>
          </div>
        </button>
        <ActionIcon
          aria-controls={listId}
          aria-expanded={open}
          icon={<Icon icon={ChevronDownIcon} />}
          size={'small'}
          style={{ flex: 'none', transform: open ? 'rotate(180deg)' : undefined }}
          aria-label={t(
            open ? 'personality.bigFive.hideFacets' : 'personality.bigFive.showFacets',
            { domain: name },
          )}
          title={t(open ? 'personality.bigFive.hideFacets' : 'personality.bigFive.showFacets', {
            domain: name,
          })}
          onClick={() => setOpen((value) => !value)}
        />
      </div>

      {open && (
        <div className={stylex.props(styles.facetList).className} id={listId}>
          {getFacetsOfDomain(domain).map((facet) => (
            <FacetRow
              facet={facet}
              key={facet}
              observation={getFacetObservation(observations, facet)}
              onSelect={onSelect}
            />
          ))}
        </div>
      )}
    </div>
  );
};

/**
 * Big Five half of the personality page. It renders the four level words and the textual coverage
 * band derived from the evidence ledger — never a score, a bar or a stored level tag. A row written
 * before the ledger existed has no observations, so the whole section falls back to the "no data
 * yet" state instead of showing the retired 0–100 readings.
 */
const BigFiveView = ({ observations, onSelect }: BigFiveViewProps) => {
  const { t } = useTranslation('memory');
  const observed = hasObservedFacet(observations);

  return (
    <section className={stylex.props(styles.card).className}>
      <div className={stylex.props(styles.pendingNotice).className}>
        {t('personality.bigFive.mbtiNote')}
      </div>

      <h3 className={stylex.props(styles.title).className}>{t('personality.bigFive.domains')}</h3>

      {observed ? (
        <div
          style={{
            display: 'grid',
            gap: 12,
            gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))',
          }}
        >
          {BIG_FIVE_DOMAIN_ORDER.map((domain) => (
            <DomainCard
              domain={domain}
              key={domain}
              observations={observations}
              onSelect={onSelect}
            />
          ))}
        </div>
      ) : (
        <Empty
          description={t('personality.bigFive.noData.description')}
          icon={<Icon icon={TelescopeIcon} />}
          title={t('personality.bigFive.noData.title')}
        />
      )}
    </section>
  );
};

export default BigFiveView;
