import type {
  PersonalityBigFiveDomain,
  PersonalityBigFiveDomainLevel,
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
} from './personality';

/**
 * English descriptions for the personality surfaces.
 *
 * Pure data, no logic. Extraction, context injection and the profile page read the same strings,
 * so the wording has one source of truth.
 *
 * The copy is expository only: every entry states traits and their boundaries. It carries no
 * advice sentence, no second-person address and no normative modal, so a description can be shown
 * wherever the scores are shown, in any surface that has room for it.
 */

/**
 * The sixteen four-letter MBTI types.
 *
 * `PersonalityMbtiType` is a template literal over the eight letters, which also admits 4096
 * letter combinations that never occur. Keying this record by the narrower union keeps the
 * full-key guarantee on the types that actually exist.
 */
export type PersonalityMbtiTypeName =
  | 'ENFJ'
  | 'ENFP'
  | 'ENTJ'
  | 'ENTP'
  | 'ESFJ'
  | 'ESFP'
  | 'ESTJ'
  | 'ESTP'
  | 'INFJ'
  | 'INFP'
  | 'INTJ'
  | 'INTP'
  | 'ISFJ'
  | 'ISFP'
  | 'ISTJ'
  | 'ISTP';

export const COGNITIVE_FUNCTION_DESCRIPTIONS: Record<PersonalityCognitiveFunction, string> = {
  Fe: "Judges by group atmosphere and others' expectations. Manages relationships actively, tends to preserve surface harmony. Sensitive to conflict and disapproval; may suppress own needs to hold alignment.",
  Fi: 'Judges by personal value and felt authenticity. Holds a clear internal standard for what matters to the self. Says little unprompted, holds firm when a value is touched.',
  Ne: 'Judges by possibility and association. Diverges from a single point into multiple directions and combinations. Low tolerance for the convergence and execution phase.',
  Ni: 'Judges by long-term trajectory and underlying intent. Compresses information into a single sense of direction. Sensitive to scattered input and frequent interruption.',
  Se: 'Judges by concrete, present information. Reacts quickly to situational detail and change; prefers acting and adjusting over planning. Low tolerance for long-horizon abstract planning.',
  Si: 'Judges by prior experience and internal reference. Prefers methods already validated; requires detail and consistency. Needs time to adapt to sudden change.',
  Te: 'Judges by external standards: data, rules, measurable results. Breaks goals into executable steps, tracks progress and priority. Low tolerance for redundant process and unclear requirements.',
  Ti: 'Judges by internal logical consistency. Defines terms before drawing conclusions. Sensitive to imprecise definition and gaps in reasoning; revises its own framework repeatedly.',
};

export const MBTI_TYPE_DESCRIPTIONS: Record<PersonalityMbtiTypeName, string> = {
  ENFJ: "Fe dominant, Ni auxiliary. Attends to others' state and long-term development; guides and coordinates, expresses clearly, values consensus. Sensitive to criticism and relational distance. Limited attention to own needs; under stress, takes on too much.",
  ENFP: 'Ne dominant, Fi auxiliary. Divergent, moves from one topic into several possibilities; attends to the meaning behind people and events. Low tolerance for repetitive work and fixed procedure. Weak at execution and closure; under stress, starts several threads and closes none.',
  ENTJ: "Te dominant, Ni auxiliary. Sets long-range goals and paths, then organizes people and resources; low tolerance for inefficiency and inaction. Decisive, reviews little. Limited attention to others' feelings; under stress, emphasizes results and control.",
  ENTP: 'Ne dominant, Ti auxiliary. Decomposes a problem from several angles, enjoys argument and overturning established conclusions; questions rules and accepted practice. Weak at detail implementation and sustained follow-through; under stress, remains in discussion.',
  ESFJ: "Fe dominant, Si auxiliary. Attends to group atmosphere and others' feelings; coordinates relationships, maintains established patterns of interaction. Values acknowledgement in return. Sensitive to conflict and coolness; under stress, over-involves in others' affairs.",
  ESFP: 'Se dominant, Fi auxiliary. Attends to concrete experience and the reactions of people present; acts directly, tracks the mood of the interaction. Does not plan ahead; low tolerance for constraint and process. Under stress, expresses emotion openly.',
  ESTJ: 'Te dominant, Si auxiliary. Judges by verifiable fact and prior experience; sets goals and priorities before execution. Acceptance of a new approach depends on precedent. Low tolerance for ambiguous requirement and redundant process; under stress, emphasizes order and control.',
  ESTP: 'Se dominant, Ti auxiliary. Responds directly to present information, acts then adjusts; judges by what verifies now. Low tolerance for long-horizon planning and abstract discussion. Under stress, becomes impatient and pursues immediate results.',
  INFJ: 'Ni dominant, Fe auxiliary. Forms integrated judgments about people and situations from scattered input; tracks long-term direction and underlying motive. Reserved in expression, values shared understanding. Attends less to immediate detail; under stress, over-interprets or withdraws.',
  INFP: 'Fi dominant, Ne auxiliary. Judges by internal value and personal significance. Divergent in thought, compares among possibilities. Low tolerance for conflict and competition; under stress, withdraws from concrete work into internal reflection.',
  INTJ: "Ni dominant, Te auxiliary. Forms a long-range direction first, then reduces it to an executable path; low patience for inefficiency and repeated discussion. Independent in judgment. Attends less to present detail and others' affect; under stress, emphasizes control and efficiency.",
  INTP: 'Ti dominant, Ne auxiliary. Builds a conceptual frame before discussion; engaged by the reasoning more than the conclusion. Sensitive to imprecise definition, revises repeatedly. Weak at execution and closure; under stress, detaches from practical constraint.',
  ISFJ: 'Si dominant, Fe auxiliary. Retains specific people and events; attends to others through familiar patterns, values commitment and stability. Sensitive to conflict, rarely states dissatisfaction directly. Adapts slowly to change; under stress, over-commits.',
  ISFP: 'Fi dominant, Se auxiliary. Judges by personal feeling and value; attends to concrete experience in the present. Acts spontaneously, resists long-term constraint. Sensitive to criticism but rarely shows it; under stress, avoids or goes silent.',
  ISTJ: 'Si dominant, Te auxiliary. Relies on precedent and established norms; executes through validated procedure and holds detail consistency. Verifies facts before adopting an unproven approach. Needs time to absorb sudden change; under stress, falls back on routine.',
  ISTP: "Ti dominant, Se auxiliary. Establishes the mechanism before handling the concrete problem; reacts quickly to the immediate situation. Dislikes advance planning and being asked to explain process. Limited attention to others' emotional expression; under stress, withdraws to work alone.",
};

export const BIG_FIVE_DOMAIN_DESCRIPTIONS: Record<
  PersonalityBigFiveDomain,
  Record<PersonalityBigFiveDomainLevel, string>
> = {
  A: {
    high: "Accommodates and concedes, avoids open conflict; sensitive to others' emotional state, adjusts position readily.",
    low: 'States disagreement directly; low tolerance for compromise and social pleasantry; weighs relational impact less.',
    medium: 'Cooperates or holds ground depending on the importance of the matter.',
  },
  C: {
    high: 'Plans ahead, relies on lists and schedules; holds a clear definition of done, tends to deliver early; schedule change requires re-planning.',
    low: 'Plans little, adjusts while working; low tolerance for fixed process and advance scheduling; closure tends to slip.',
    medium: 'Keeps a basic plan, absorbs temporary adjustment; requires progress without rigidity.',
  },
  E: {
    high: 'Initiates interaction, expresses directly, draws energy from external response; sustained solitude lowers activity level.',
    low: 'Waits to be approached, restrained in expression; sustained social contact drains and requires solitude to recover.',
    medium: 'Initiates or waits by context; needs some solitude after social contact.',
  },
  N: {
    high: 'Response intensity above average; higher sensitivity to pressure and uncertainty; longer recovery.',
    low: 'Relatively stable; limited fluctuation under pressure; lower vigilance toward negative signal.',
    medium: 'Fluctuation within common range; reacts to evident pressure, recovers quickly.',
  },
  O: {
    high: 'Prefers new information, abstract concept and cross-domain association; low tolerance for routine and repetition; weighs multiple possibilities.',
    low: 'Prefers concrete, familiar, verifiable information; cautious toward new concept and practice; falls back on validated method.',
    medium: 'Accepts new method while retaining proven ones; trades off case by case.',
  },
};
/**
 * English display names of the thirty IPIP-NEO facets, keyed by the facet id the document stores.
 *
 * The wording mirrors the `personality.facet.bigFive.*` locale entries the profile page renders, so a
 * score reads the same in the prompt and on the page. Prompt rendering has no locale, hence the
 * plain map instead of the i18n lookup.
 */
export const BIG_FIVE_FACET_LABELS: Record<PersonalityBigFiveFacet, string> = {
  A1: 'Trust',
  A2: 'Morality',
  A3: 'Altruism',
  A4: 'Cooperation',
  A5: 'Modesty',
  A6: 'Sympathy',
  C1: 'Self-efficacy',
  C2: 'Orderliness',
  C3: 'Dutifulness',
  C4: 'Achievement striving',
  C5: 'Self-discipline',
  C6: 'Cautiousness',
  E1: 'Friendliness',
  E2: 'Gregariousness',
  E3: 'Assertiveness',
  E4: 'Activity level',
  E5: 'Excitement-seeking',
  E6: 'Cheerfulness',
  N1: 'Anxiety',
  N2: 'Anger',
  N3: 'Depression',
  N4: 'Self-consciousness',
  N5: 'Immoderation',
  N6: 'Vulnerability',
  O1: 'Imagination',
  O2: 'Artistic interests',
  O3: 'Emotionality',
  O4: 'Adventurousness',
  O5: 'Intellect',
  O6: 'Liberalism',
};
