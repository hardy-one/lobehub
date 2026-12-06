'use client';

import type {
  PersonalityMbtiType,
  UserPersonalityCognitiveFunctionAssessment,
  UserPersonalityDocument,
} from '@lobechat/types';
import { Tag, Text } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import {
  COGNITIVE_FUNCTION_DESCRIPTIONS,
  MBTI_TYPE_DESCRIPTIONS,
  type PersonalityMbtiTypeName,
} from '@/types/userMemory/personalityDescriptions';

import { DIMENSION_KEYS, FUNCTION_LABEL_KEYS, POLE_KEYS } from '../i18nKeys';
import { FUNCTION_POSITION_KEYS, getMbtiDimensions, type TraitSelection } from '../model';
import { styles } from '../style';
import StrengthBar from './StrengthBar';

interface MbtiViewProps {
  document: UserPersonalityDocument;
  onSelect: (selection: TraitSelection) => void;
}

const getMbtiTypeDescription = (type: PersonalityMbtiType): string | undefined =>
  Object.hasOwn(MBTI_TYPE_DESCRIPTIONS, type)
    ? MBTI_TYPE_DESCRIPTIONS[type as PersonalityMbtiTypeName]
    : undefined;

const FunctionRow = ({
  assessment,
  onSelect,
}: {
  assessment: UserPersonalityCognitiveFunctionAssessment;
  onSelect: (selection: TraitSelection) => void;
}) => {
  const { t } = useTranslation('memory');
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
          {COGNITIVE_FUNCTION_DESCRIPTIONS[assessment.function]}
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
  const { t } = useTranslation('memory');

  const functions = useMemo(
    () => [...document.mbti.cognitiveFunctions].sort((a, b) => a.position - b.position),
    [document.mbti.cognitiveFunctions],
  );

  const dimensions = useMemo(() => getMbtiDimensions(document), [document]);
  const typeDescription = getMbtiTypeDescription(document.mbti.type);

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
