'use client';

import {
  MBTI_TYPE_DESCRIPTIONS,
  type PersonalityMbtiType,
  type PersonalityMbtiTypeName,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import type { PersonalityMetadataState } from '../contract';
import { CLARITY_KEYS, DIMENSION_KEYS, DIMENSION_POLE_KEYS, POLE_KEYS } from '../i18nKeys';
import {
  getMbtiDimensions,
  getPendingDimensions,
  type MbtiDimensionKey,
  pickLocalizedText,
  type TraitSelection,
} from '../model';
import { styles } from '../style';

interface MbtiViewProps {
  document: UserPersonalityDocument;
  metadataState?: PersonalityMetadataState;
  onSelect: (selection: TraitSelection) => void;
}

const getMbtiTypeDescription = (type: PersonalityMbtiType, language: string): string | undefined =>
  Object.hasOwn(MBTI_TYPE_DESCRIPTIONS, type)
    ? pickLocalizedText(MBTI_TYPE_DESCRIPTIONS[type as PersonalityMbtiTypeName], language)
    : undefined;

const MbtiView = ({ document, metadataState, onSelect }: MbtiViewProps) => {
  const { i18n, t } = useTranslation('memory');

  const dimensions = useMemo(() => getMbtiDimensions(document), [document]);
  const pending = useMemo(() => getPendingDimensions(metadataState), [metadataState]);
  const typeDescription = getMbtiTypeDescription(document.mbti.type, i18n.language);

  return (
    <>
      <section className={stylex.props(styles.card).className}>
        <div className={stylex.props(styles.hero).className}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            <div className={stylex.props(styles.typeLetters).className}>{document.mbti.type}</div>
            {typeDescription && (
              <Text fontSize={13} style={{ lineHeight: 1.6 }} type={'secondary'}>
                {typeDescription}
              </Text>
            )}
          </div>
        </div>

        {pending.length > 0 && (
          <div className={stylex.props(styles.pendingNotice).className} role={'status'}>
            {t('personality.pending.notice', {
              dimensions: pending
                .map((key: MbtiDimensionKey) => t(DIMENSION_POLE_KEYS[key]))
                .join(' / '),
            })}
          </div>
        )}

        <div className={stylex.props(styles.dimensionGrid).className}>
          {(Object.keys(dimensions) as Array<keyof typeof dimensions>).map((key) => {
            const dimension = dimensions[key];
            const label = t(DIMENSION_KEYS[key]);
            return (
              <button
                aria-label={t('personality.openTrait', { name: label })}
                className={stylex.props(styles.dimensionTile).className}
                key={key}
                type={'button'}
                onClick={() => onSelect({ id: key, kind: 'dimension' })}
              >
                <div
                  style={{
                    alignItems: 'baseline',
                    display: 'flex',
                    gap: 6,
                    justifyContent: 'space-between',
                    width: '100%',
                  }}
                >
                  <Text strong style={{ fontSize: 18 }}>
                    {dimension.letter
                      ? t(POLE_KEYS[dimension.letter])
                      : t('personality.dimension.undetermined')}
                  </Text>
                </div>
                <Text fontSize={12} type={'secondary'}>
                  {label} · {dimension.letter ?? 'X'}
                </Text>
                <Text
                  fontSize={12}
                  style={{ opacity: dimension.strength === 'weak' ? 0.7 : 1 }}
                  type={'secondary'}
                >
                  {t(CLARITY_KEYS[dimension.clarity])}
                  {dimension.letter
                    ? ` · ${t(`personality.strength.${dimension.strength}`)}${
                        dimension.clearRounds > 1
                          ? ` (${t('personality.strength.rounds', { rounds: dimension.clearRounds })})`
                          : ''
                      }`
                    : ''}
                </Text>
              </button>
            );
          })}
        </div>
      </section>
    </>
  );
};

export default MbtiView;
