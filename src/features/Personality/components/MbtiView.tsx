'use client';

import {
  COGNITIVE_FUNCTION_DESCRIPTIONS,
  MBTI_TYPE_DESCRIPTIONS,
  type PersonalityMbtiType,
  type PersonalityMbtiTypeName,
  type UserPersonalityCognitiveFunctionAssessment,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { Tag, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import { DIMENSION_KEYS, FUNCTION_LABEL_KEYS, POLE_KEYS } from '../i18nKeys';
import {
  FUNCTION_POSITION_KEYS,
  getMbtiDimensions,
  pickLocalizedText,
  type TraitSelection,
} from '../model';
import { styles } from '../style';
import StrengthBar from './StrengthBar';

interface MbtiViewProps {
  document: UserPersonalityDocument;
  onSelect: (selection: TraitSelection) => void;
}

const getMbtiTypeDescription = (type: PersonalityMbtiType, language: string): string | undefined =>
  Object.hasOwn(MBTI_TYPE_DESCRIPTIONS, type)
    ? pickLocalizedText(MBTI_TYPE_DESCRIPTIONS[type as PersonalityMbtiTypeName], language)
    : undefined;

const FunctionRow = ({
  assessment,
  onSelect,
}: {
  assessment: UserPersonalityCognitiveFunctionAssessment;
  onSelect: (selection: TraitSelection) => void;
}) => {
  const { i18n, t } = useTranslation('memory');
  const positionLabel = t(FUNCTION_POSITION_KEYS[assessment.position - 1]);
  const name = t(FUNCTION_LABEL_KEYS[assessment.function]);
  const shadow = assessment.position > 4;

  return (
    <button
      aria-label={t('personality.openTrait', { name })}
      className={stylex.props(styles.rowButton).className}
      type={'button'}
      onClick={() => onSelect({ id: assessment.function, kind: 'function' })}
    >
      <Tag
        color={shadow ? undefined : 'blue'}
        size={'small'}
        style={{ flexShrink: 0, justifyContent: 'center' }}
      >
        {positionLabel}
      </Tag>
      <div className={stylex.props(styles.rowLabel).className}>
        <div style={{ alignItems: 'baseline', display: 'flex', flexWrap: 'wrap', gap: 8 }}>
          <Text strong>{assessment.function}</Text>
          <Text fontSize={12} type={'secondary'}>
            {name}
          </Text>
        </div>
        <Text fontSize={12} type={'secondary'}>
          {pickLocalizedText(COGNITIVE_FUNCTION_DESCRIPTIONS[assessment.function], i18n.language)}
        </Text>
        <StrengthBar
          label={`${assessment.function} ${assessment.strength.toFixed(1)}`}
          percent={(assessment.strength / 5) * 100}
        />
      </div>
      <Text fontSize={12} style={{ fontVariantNumeric: 'tabular-nums' }} type={'secondary'}>
        {assessment.strength.toFixed(1)}
      </Text>
    </button>
  );
};

const MbtiView = ({ document, onSelect }: MbtiViewProps) => {
  const { i18n, t } = useTranslation('memory');

  const functions = useMemo(
    () => [...document.mbti.cognitiveFunctions].sort((a, b) => a.position - b.position),
    [document.mbti.cognitiveFunctions],
  );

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
                    {dimension.percent}%
                  </Text>
                </div>
                <Text fontSize={12} type={'secondary'}>
                  {label} · {t(POLE_KEYS[dimension.letter])}
                </Text>
                <StrengthBar label={`${label} ${dimension.percent}%`} percent={dimension.percent} />
              </button>
            );
          })}
        </div>
      </section>

      <section className={stylex.props(styles.card).className}>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
          <h3 className={stylex.props(styles.title).className}>
            {t('personality.mbti.functions')}
          </h3>
          <Text fontSize={12} style={{ lineHeight: 1.5 }} type={'secondary'}>
            {t('personality.mbti.stackPositionNote')}
          </Text>
        </div>

        <div className={stylex.props(styles.facetList).className}>
          {functions
            .filter((item) => item.position <= 4)
            .map((assessment) => (
              <FunctionRow assessment={assessment} key={assessment.function} onSelect={onSelect} />
            ))}
        </div>

        <div>
          <div className={stylex.props(styles.poleHeader).className}>
            <Text fontSize={12} type={'secondary'}>
              {t('personality.mbti.shadowStack')}
            </Text>
          </div>
          <div className={stylex.props(styles.facetList).className}>
            {functions
              .filter((item) => item.position > 4)
              .map((assessment) => (
                <FunctionRow
                  assessment={assessment}
                  key={assessment.function}
                  onSelect={onSelect}
                />
              ))}
          </div>
        </div>
      </section>
    </>
  );
};

export default MbtiView;
