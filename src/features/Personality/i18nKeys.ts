import type {
  PersonalityBigFiveAspect,
  PersonalityBigFiveDomain,
  PersonalityBigFiveDomainLevel,
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
  PersonalityStepIIFacet,
} from '@lobechat/types';

import type { MbtiDimensionKey, StepIIPole } from './model';

/**
 * Literal key maps for the values that arrive from the contract (function names,
 * facet ids, domains…). `t()` is typed against the locale file, so a concatenated
 * key would widen to `string` and fail; these maps keep every key literal while
 * still allowing a lookup by contract id.
 */
export const FUNCTION_LABEL_KEYS = {
  Fe: 'personality.function.Fe',
  Fi: 'personality.function.Fi',
  Ne: 'personality.function.Ne',
  Ni: 'personality.function.Ni',
  Se: 'personality.function.Se',
  Si: 'personality.function.Si',
  Te: 'personality.function.Te',
  Ti: 'personality.function.Ti',
} as const satisfies Record<PersonalityCognitiveFunction, string>;

export const STEP_II_LABEL_KEYS = {
  'abstract-concrete': 'personality.facet.stepII.abstract-concrete',
  'accommodating-assertive': 'personality.facet.stepII.accommodating-assertive',
  'act-imagine': 'personality.facet.stepII.act-imagine',
  'adhoc-systematic': 'personality.facet.stepII.adhoc-systematic',
  'administrator-entrepreneur': 'personality.facet.stepII.administrator-entrepreneur',
  'aggressive-peaceful': 'personality.facet.stepII.aggressive-peaceful',
  'change-excitement-seeking': 'personality.facet.stepII.change-excitement-seeking',
  'compassionate-logical': 'personality.facet.stepII.compassionate-logical',
  'compliant-dominant': 'personality.facet.stepII.compliant-dominant',
  'considerate-forceful': 'personality.facet.stepII.considerate-forceful',
  'controlling-informative': 'personality.facet.stepII.controlling-informative',
  'enjoy-abstract': 'personality.facet.stepII.enjoy-abstract',
  'enthusiastic-quiet': 'personality.facet.stepII.enthusiastic-quiet',
  'exhausting-relaxed': 'personality.facet.stepII.exhausting-relaxed',
  'inclusive-logical': 'personality.facet.stepII.inclusive-logical',
  'judicial-intellectual': 'personality.facet.stepII.judicial-intellectual',
  'leisurely-busy': 'personality.facet.stepII.leisurely-busy',
  'literary-technical': 'personality.facet.stepII.literary-technical',
  'orderly-unrestricted': 'personality.facet.stepII.orderly-unrestricted',
  'reflective-reactive': 'personality.facet.stepII.reflective-reactive',
} as const satisfies Record<PersonalityStepIIFacet, string>;

export const STEP_II_POLE_KEYS = {
  'abstract': 'personality.stepIIPole.abstract',
  'accommodating': 'personality.stepIIPole.accommodating',
  'act': 'personality.stepIIPole.act',
  'adhoc': 'personality.stepIIPole.adhoc',
  'administrator': 'personality.stepIIPole.administrator',
  'aggressive': 'personality.stepIIPole.aggressive',
  'assertive': 'personality.stepIIPole.assertive',
  'busy': 'personality.stepIIPole.busy',
  'change': 'personality.stepIIPole.change',
  'compassionate': 'personality.stepIIPole.compassionate',
  'compliant': 'personality.stepIIPole.compliant',
  'concrete': 'personality.stepIIPole.concrete',
  'considerate': 'personality.stepIIPole.considerate',
  'controlling': 'personality.stepIIPole.controlling',
  'dominant': 'personality.stepIIPole.dominant',
  'enjoy': 'personality.stepIIPole.enjoy',
  'entrepreneur': 'personality.stepIIPole.entrepreneur',
  'enthusiastic': 'personality.stepIIPole.enthusiastic',
  'exhausting': 'personality.stepIIPole.exhausting',
  'excitement-seeking': 'personality.stepIIPole.excitement-seeking',
  'forceful': 'personality.stepIIPole.forceful',
  'imagine': 'personality.stepIIPole.imagine',
  'inclusive': 'personality.stepIIPole.inclusive',
  'informative': 'personality.stepIIPole.informative',
  'intellectual': 'personality.stepIIPole.intellectual',
  'judicial': 'personality.stepIIPole.judicial',
  'leisurely': 'personality.stepIIPole.leisurely',
  'literary': 'personality.stepIIPole.literary',
  'logical': 'personality.stepIIPole.logical',
  'orderly': 'personality.stepIIPole.orderly',
  'peaceful': 'personality.stepIIPole.peaceful',
  'quiet': 'personality.stepIIPole.quiet',
  'reactive': 'personality.stepIIPole.reactive',
  'reflective': 'personality.stepIIPole.reflective',
  'relaxed': 'personality.stepIIPole.relaxed',
  'systematic': 'personality.stepIIPole.systematic',
  'technical': 'personality.stepIIPole.technical',
  'unrestricted': 'personality.stepIIPole.unrestricted',
} as const satisfies Record<StepIIPole, string>;

export const BIG_FIVE_FACET_KEYS = {
  A1: 'personality.facet.bigFive.A1',
  A2: 'personality.facet.bigFive.A2',
  A3: 'personality.facet.bigFive.A3',
  A4: 'personality.facet.bigFive.A4',
  A5: 'personality.facet.bigFive.A5',
  A6: 'personality.facet.bigFive.A6',
  C1: 'personality.facet.bigFive.C1',
  C2: 'personality.facet.bigFive.C2',
  C3: 'personality.facet.bigFive.C3',
  C4: 'personality.facet.bigFive.C4',
  C5: 'personality.facet.bigFive.C5',
  C6: 'personality.facet.bigFive.C6',
  E1: 'personality.facet.bigFive.E1',
  E2: 'personality.facet.bigFive.E2',
  E3: 'personality.facet.bigFive.E3',
  E4: 'personality.facet.bigFive.E4',
  E5: 'personality.facet.bigFive.E5',
  E6: 'personality.facet.bigFive.E6',
  N1: 'personality.facet.bigFive.N1',
  N2: 'personality.facet.bigFive.N2',
  N3: 'personality.facet.bigFive.N3',
  N4: 'personality.facet.bigFive.N4',
  N5: 'personality.facet.bigFive.N5',
  N6: 'personality.facet.bigFive.N6',
  O1: 'personality.facet.bigFive.O1',
  O2: 'personality.facet.bigFive.O2',
  O3: 'personality.facet.bigFive.O3',
  O4: 'personality.facet.bigFive.O4',
  O5: 'personality.facet.bigFive.O5',
  O6: 'personality.facet.bigFive.O6',
} as const satisfies Record<PersonalityBigFiveFacet, string>;

export const DOMAIN_KEYS = {
  A: 'personality.domain.A',
  C: 'personality.domain.C',
  E: 'personality.domain.E',
  N: 'personality.domain.N',
  O: 'personality.domain.O',
} as const satisfies Record<PersonalityBigFiveDomain, string>;

export const DOMAIN_DESCRIPTION_KEYS = {
  A: {
    high: 'personality.domainDescription.A.high',
    low: 'personality.domainDescription.A.low',
    medium: 'personality.domainDescription.A.mid',
  },
  C: {
    high: 'personality.domainDescription.C.high',
    low: 'personality.domainDescription.C.low',
    medium: 'personality.domainDescription.C.mid',
  },
  E: {
    high: 'personality.domainDescription.E.high',
    low: 'personality.domainDescription.E.low',
    medium: 'personality.domainDescription.E.mid',
  },
  N: {
    high: 'personality.domainDescription.N.high',
    low: 'personality.domainDescription.N.low',
    medium: 'personality.domainDescription.N.mid',
  },
  O: {
    high: 'personality.domainDescription.O.high',
    low: 'personality.domainDescription.O.low',
    medium: 'personality.domainDescription.O.mid',
  },
} as const satisfies Record<
  PersonalityBigFiveDomain,
  Record<PersonalityBigFiveDomainLevel, string>
>;

export const ASPECT_KEYS = {
  'A-Compassion': 'personality.aspect.A-Compassion',
  'A-Politeness': 'personality.aspect.A-Politeness',
  'C-Orderliness': 'personality.aspect.C-Orderliness',
  'C-Productivity': 'personality.aspect.C-Productivity',
  'E-Assertiveness': 'personality.aspect.E-Assertiveness',
  'E-Enthusiasm': 'personality.aspect.E-Enthusiasm',
  'N-Emotionality': 'personality.aspect.N-Emotionality',
  'N-Withdrawal': 'personality.aspect.N-Withdrawal',
  'O-Intellect': 'personality.aspect.O-Intellect',
  'O-OpennessToExperience': 'personality.aspect.O-OpennessToExperience',
} as const satisfies Record<PersonalityBigFiveAspect, string>;

export const DIMENSION_KEYS = {
  EI: 'personality.dimension.EI',
  JP: 'personality.dimension.JP',
  SN: 'personality.dimension.SN',
  TF: 'personality.dimension.TF',
} as const satisfies Record<MbtiDimensionKey, string>;

export const POLE_KEYS = {
  E: 'personality.pole.E',
  F: 'personality.pole.F',
  I: 'personality.pole.I',
  J: 'personality.pole.J',
  N: 'personality.pole.N',
  P: 'personality.pole.P',
  S: 'personality.pole.S',
  T: 'personality.pole.T',
} as const;

/**
 * Keyed by the contract's domain level. The shipped locale keys still spell the
 * middle band `mid`; renaming them would drop every generated locale back to
 * English until the daily translation run, so the two names meet here.
 */
export const LEVEL_KEYS = {
  high: 'personality.level.high',
  low: 'personality.level.low',
  medium: 'personality.level.mid',
} as const satisfies Record<PersonalityBigFiveDomainLevel, string>;

export const STATE_KEYS = {
  persistent: 'personality.state.persistent',
} as const;

/** Only `persistent` exists today; unknown future states fall back to it. */
export const getStateLabelKey = (_state: string | null) => STATE_KEYS.persistent;
