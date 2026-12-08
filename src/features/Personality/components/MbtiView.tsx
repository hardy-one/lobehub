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

import { DIMENSION_KEYS, POLE_KEYS } from '../i18nKeys';
import { getMbtiDimensions, pickLocalizedText, type TraitSelection } from '../model';
import { styles } from '../style';

interface MbtiViewProps {
  document: UserPersonalityDocument;
  onSelect: (selection: TraitSelection) => void;
}

const getMbtiTypeDescription = (type: PersonalityMbtiType, language: string): string | undefined =>
  Object.hasOwn(MBTI_TYPE_DESCRIPTIONS, type)
    ? pickLocalizedText(MBTI_TYPE_DESCRIPTIONS[type as PersonalityMbtiTypeName], language)
    : undefined;

const MbtiView = ({ document, onSelect }: MbtiViewProps) => {
  const { i18n, t } = useTranslation('memory');

  const dimensions = useMemo(() => getMbtiDimensions(document), [document]);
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
                    {dimension.letter}
                  </Text>
                  <Text fontSize={12} type={'secondary'}>
                    {dimension.clarity}
                  </Text>
                </div>
                <Text fontSize={12} type={'secondary'}>
                  {label} · {dimension.letter ? t(POLE_KEYS[dimension.letter]) : 'X'}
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
