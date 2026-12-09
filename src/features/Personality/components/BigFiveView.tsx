'use client';

import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  type PersonalityBigFiveDomain,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { ActionIcon, Icon, Tag, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { ChevronDownIcon } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ASPECT_KEYS, BIG_FIVE_FACET_KEYS, DOMAIN_KEYS, LEVEL_KEYS } from '../i18nKeys';
import {
  BIG_FIVE_DOMAIN_ORDER,
  getDomainFacets,
  getDomainLevel,
  pickLocalizedText,
  type TraitSelection,
} from '../model';
import { styles } from '../style';
import StrengthBar from './StrengthBar';

interface BigFiveViewProps {
  document: UserPersonalityDocument;
  onSelect: (selection: TraitSelection) => void;
}

const DomainCard = ({
  document,
  domain,
  onSelect,
}: {
  document: UserPersonalityDocument;
  domain: PersonalityBigFiveDomain;
  onSelect: (selection: TraitSelection) => void;
}) => {
  const { i18n, t } = useTranslation('memory');
  const [open, setOpen] = useState(true);
  const score = document.bigFive.domains.find((item) => item.domain === domain)?.score ?? 0;
  const level = getDomainLevel(document, domain);
  const facets = getDomainFacets(document, domain);
  const aspects = (document.bigFive.aspects ?? []).filter((item) => item.aspect.startsWith(domain));
  const name = t(DOMAIN_KEYS[domain]);
  const listId = `personality-domain-${domain}-facets`;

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
            <div style={{ alignItems: 'baseline', display: 'flex', gap: 8 }}>
              <Text strong>{name}</Text>
              {level && (
                <Tag
                  color={level === 'high' ? 'green' : level === 'low' ? 'orange' : undefined}
                  size={'small'}
                >
                  {t(LEVEL_KEYS[level])}
                </Tag>
              )}
            </div>
            {level && (
              <Text fontSize={12} type={'secondary'}>
                {pickLocalizedText(BIG_FIVE_DOMAIN_DESCRIPTIONS[domain][level], i18n.language)}
              </Text>
            )}
            <StrengthBar label={`${name} ${score}`} percent={score} />
          </div>
          <Text strong style={{ fontVariantNumeric: 'tabular-nums' }}>
            {Math.round(score)}
          </Text>
        </button>
        <ActionIcon
          aria-controls={listId}
          aria-expanded={open}
          icon={<Icon icon={ChevronDownIcon} />}
          size={'small'}
          style={{ flex: 'none', transform: open ? 'rotate(180deg)' : undefined }}
          aria-label={t(
            open ? 'personality.bigFive.hideFacets' : 'personality.bigFive.showFacets',
            {
              domain: name,
            },
          )}
          title={t(open ? 'personality.bigFive.hideFacets' : 'personality.bigFive.showFacets', {
            domain: name,
          })}
          onClick={() => setOpen((value) => !value)}
        />
      </div>

      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
        {aspects.map((aspect) => (
          <button
            className={stylex.props(styles.aspectChip).className}
            key={aspect.aspect}
            type={'button'}
            aria-label={t('personality.openTrait', {
              name: t(ASPECT_KEYS[aspect.aspect]),
            })}
            onClick={() => onSelect({ id: aspect.aspect, kind: 'aspect' })}
          >
            <span>{t(ASPECT_KEYS[aspect.aspect])}</span>
            <Text fontSize={12} type={'secondary'}>
              {Math.round(aspect.score)}
            </Text>
          </button>
        ))}
      </div>

      {open && (
        <div className={stylex.props(styles.facetList).className} id={listId}>
          {facets.map((facet) => {
            const assessment = document.bigFive.facets.find((item) => item.facet === facet);
            const facetScore = assessment?.score ?? 0;
            const facetName = t(BIG_FIVE_FACET_KEYS[facet]);
            return (
              <button
                aria-label={t('personality.openTrait', { name: facetName })}
                className={stylex.props(styles.rowButton).className}
                key={facet}
                type={'button'}
                onClick={() => onSelect({ id: facet, kind: 'facet' })}
              >
                <Tag size={'small'} style={{ minWidth: 30, justifyContent: 'center' }}>
                  {facet}
                </Tag>
                <div className={stylex.props(styles.rowLabel).className}>
                  <Text fontSize={13}>{facetName}</Text>
                  <StrengthBar label={`${facetName} ${facetScore}`} percent={facetScore} />
                </div>
                <Text
                  fontSize={12}
                  style={{ fontVariantNumeric: 'tabular-nums' }}
                  type={'secondary'}
                >
                  {Math.round(facetScore)}
                </Text>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
};

const BigFiveView = ({ document, onSelect }: BigFiveViewProps) => {
  const { t } = useTranslation('memory');

  return (
    <section className={stylex.props(styles.card).className}>
      <h3 className={stylex.props(styles.title).className}>{t('personality.bigFive.domains')}</h3>

      <div
        style={{
          display: 'grid',
          gap: 12,
          gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))',
        }}
      >
        {BIG_FIVE_DOMAIN_ORDER.map((domain) => (
          <DomainCard document={document} domain={domain} key={domain} onSelect={onSelect} />
        ))}
      </div>
    </section>
  );
};

export default BigFiveView;
