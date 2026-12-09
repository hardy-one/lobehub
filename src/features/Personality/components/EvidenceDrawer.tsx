'use client';

import type {
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
  UserPersonalityDocument,
} from '@lobechat/types';
import { Drawer, Empty, Icon, Tag, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { MessageSquareQuoteIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { BIG_FIVE_FACET_KEYS, FUNCTION_LABEL_KEYS } from '../i18nKeys';
import { getTraitEvidence, type TraitSelection } from '../model';
import { styles } from '../style';
import { formatDateTime, useTraitDescriptor } from '../useTraitDescriptor';

interface EvidenceDrawerProps {
  document: UserPersonalityDocument | null;
  onClose: () => void;
  selection: TraitSelection | null;
}

const EvidenceDrawer = ({ document, onClose, selection }: EvidenceDrawerProps) => {
  const { t } = useTranslation('memory');
  const describe = useTraitDescriptor(document);
  const descriptor = selection ? describe(selection) : null;
  const evidence = selection && document ? getTraitEvidence(document, selection) : null;

  /** Summary traits list the facet / function ids they aggregate, never raw ids in the UI. */
  const traitLabel = (id: string) => {
    if (id in FUNCTION_LABEL_KEYS) {
      return t(FUNCTION_LABEL_KEYS[id as PersonalityCognitiveFunction]);
    }
    if (id in BIG_FIVE_FACET_KEYS) return t(BIG_FIVE_FACET_KEYS[id as PersonalityBigFiveFacet]);
    return id;
  };

  return (
    <Drawer
      open={Boolean(selection)}
      placement={'right'}
      title={descriptor ? descriptor.title : t('personality.evidence.title')}
      width={520}
      onClose={onClose}
    >
      {descriptor && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ alignItems: 'center', display: 'flex', flexWrap: 'wrap', gap: 8 }}>
            <Text fontSize={12} type={'secondary'}>
              {descriptor.detail}
            </Text>
            {evidence && evidence.items.length > 0 && (
              <Tag size={'small'}>
                {t('personality.evidence.count', { count: evidence.items.length })}
              </Tag>
            )}
          </div>

          {evidence && evidence.aggregatedFrom.length > 0 && (
            <Text fontSize={12} type={'secondary'}>
              {t('personality.evidence.aggregated', {
                traits: evidence.aggregatedFrom.map(traitLabel).join('、'),
              })}
            </Text>
          )}

          {evidence && evidence.items.length === 0 && (
            <Empty
              icon={<Icon icon={MessageSquareQuoteIcon} />}
              title={t('personality.evidence.empty')}
            />
          )}

          {evidence?.items.map((item) => (
            <div
              className={stylex.props(styles.panelBox).className}
              key={`${item.traitRef}-${item.quote}`}
            >
              <blockquote className={stylex.props(styles.quote).className}>{item.quote}</blockquote>
              <Text fontSize={13} style={{ lineHeight: 1.6 }}>
                {item.rationale}
              </Text>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 10 }}>
                <Text fontSize={12} type={'secondary'}>
                  {t('personality.evidence.capturedAt', {
                    time: formatDateTime(item.capturedAt),
                  })}
                </Text>
                <Text fontSize={12} type={'secondary'}>
                  {t('personality.evidence.weight', { weight: item.weight.toFixed(2) })}
                </Text>
                <Text fontSize={12} type={'secondary'}>
                  {t('personality.evidence.sources', { count: item.sourceIds.length })}
                </Text>
              </div>
            </div>
          ))}
        </div>
      )}
    </Drawer>
  );
};

export default EvidenceDrawer;
