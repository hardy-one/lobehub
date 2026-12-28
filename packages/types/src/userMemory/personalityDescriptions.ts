import type {
  PersonalityBigFiveDomain,
  PersonalityBigFiveDomainLevel,
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
} from './personality';

/**
 * Copy for the personality surfaces, in every interface language it ships in.
 *
 * One record, one source of truth: the injection layer and the profile page read the same entry.
 * Injection always renders `en`, so the prompt is byte-stable whatever the interface language is;
 * the UI picks the entry for the interface language and falls back to `en` for a language that has
 * no translation. Splitting the copy into a second file or a separate set of locale keys would let
 * the two drift, which is the one thing this file exists to prevent.
 *
 * The copy is expository only: every entry states traits and their boundaries. It carries no
 * advice sentence, no second-person address and no normative modal, so a description can be shown
 * wherever the scores are shown, in any surface that has room for it. The `zh-CN` copy is a
 * sentence-for-sentence translation of the English: same sentence count, same order, nothing
 * merged or dropped.
 */
export type LocalizedText = { 'en': string; 'zh-CN': string };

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

export const COGNITIVE_FUNCTION_DESCRIPTIONS: Record<PersonalityCognitiveFunction, LocalizedText> =
  {
    Fe: {
      'en': "Judges by group atmosphere and others' expectations. Manages relationships actively, tends to preserve surface harmony. Sensitive to conflict and disapproval; may suppress own needs to hold alignment.",
      'zh-CN':
        '以群体氛围与他人期待为判断依据。主动经营关系，倾向于维持表面和谐。对冲突与不认同敏感；可能压抑自身需求以维持一致。',
    },
    Fi: {
      'en': 'Judges by personal value and felt authenticity. Holds a clear internal standard for what matters to the self. Says little unprompted, holds firm when a value is touched.',
      'zh-CN':
        '以个人价值与真实感受为判断依据。对自身在意之事持有清晰的内部标准。不主动表达，价值被触碰时立场坚定。',
    },
    Ne: {
      'en': 'Judges by possibility and association. Diverges from a single point into multiple directions and combinations. Low tolerance for the convergence and execution phase.',
      'zh-CN': '以可能性与联想为判断依据。由单一点发散出多个方向与组合。对收敛与执行阶段耐受度低。',
    },
    Ni: {
      'en': 'Judges by long-term trajectory and underlying intent. Compresses information into a single sense of direction. Sensitive to scattered input and frequent interruption.',
      'zh-CN': '以长期走向与潜在意图为判断依据。将信息压缩为单一方向感。对零散信息与频繁打断敏感。',
    },
    Se: {
      'en': 'Judges by concrete, present information. Reacts quickly to situational detail and change; prefers acting and adjusting over planning. Low tolerance for long-horizon abstract planning.',
      'zh-CN':
        '以具体、当下的信息为判断依据。对情境细节与变化反应迅速；倾向于边行动边调整，而非事先计划。对长周期的抽象规划耐受度低。',
    },
    Si: {
      'en': 'Judges by prior experience and internal reference. Prefers methods already validated; requires detail and consistency. Needs time to adapt to sudden change.',
      'zh-CN':
        '以既往经验与内部参照为判断依据。偏好已被验证的方法；要求细节与一致性。适应突发变化需要时间。',
    },
    Te: {
      'en': 'Judges by external standards: data, rules, measurable results. Breaks goals into executable steps, tracks progress and priority. Low tolerance for redundant process and unclear requirements.',
      'zh-CN':
        '以外在标准为判断依据：数据、规则、可衡量的结果。将目标拆为可执行步骤，跟踪进度与优先级。对冗余流程与含糊需求耐受度低。',
    },
    Ti: {
      'en': 'Judges by internal logical consistency. Defines terms before drawing conclusions. Sensitive to imprecise definition and gaps in reasoning; revises its own framework repeatedly.',
      'zh-CN':
        '以内部逻辑一致性为判断依据。先界定术语，再得出结论。对不精确的定义与推理缺口敏感；反复修订自身框架。',
    },
  };

export const MBTI_TYPE_DESCRIPTIONS: Record<PersonalityMbtiTypeName, LocalizedText> = {
  ENFJ: {
    'en': "Fe dominant, Ni auxiliary. Attends to others' state and long-term development; guides and coordinates, expresses clearly, values consensus. Sensitive to criticism and relational distance. Limited attention to own needs; under stress, takes on too much.",
    'zh-CN':
      'Fe 主导，Ni 辅助。关注他人状态与长期发展；引导与协调，表达清晰，重视共识。对批评与关系疏远敏感。对自身需求关注有限；压力下承担过多。',
  },
  ENFP: {
    'en': 'Ne dominant, Fi auxiliary. Divergent, moves from one topic into several possibilities; attends to the meaning behind people and events. Low tolerance for repetitive work and fixed procedure. Weak at execution and closure; under stress, starts several threads and closes none.',
    'zh-CN':
      'Ne 主导，Fi 辅助。发散，由单一话题展开出多种可能；关注人与事件背后的意义。对重复性工作与固定流程耐受度低。执行与收尾能力弱；压力下同时开启多条线索，均未收尾。',
  },
  ENTJ: {
    'en': "Te dominant, Ni auxiliary. Sets long-range goals and paths, then organizes people and resources; low tolerance for inefficiency and inaction. Decisive, reviews little. Limited attention to others' feelings; under stress, emphasizes results and control.",
    'zh-CN':
      'Te 主导，Ni 辅助。先设定长期目标与路径，再组织人与资源；对低效与不作为耐受度低。决策果断，复盘较少。对他人感受关注有限；压力下强调结果与控制。',
  },
  ENTP: {
    'en': 'Ne dominant, Ti auxiliary. Decomposes a problem from several angles, enjoys argument and overturning established conclusions; questions rules and accepted practice. Weak at detail implementation and sustained follow-through; under stress, remains in discussion.',
    'zh-CN':
      'Ne 主导，Ti 辅助。从多个角度拆解问题，享受争论与推翻既有结论；质疑规则与通行做法。细节落地与持续跟进能力弱；压力下停留在讨论阶段。',
  },
  ESFJ: {
    'en': "Fe dominant, Si auxiliary. Attends to group atmosphere and others' feelings; coordinates relationships, maintains established patterns of interaction. Values acknowledgement in return. Sensitive to conflict and coolness; under stress, over-involves in others' affairs.",
    'zh-CN':
      'Fe 主导，Si 辅助。关注群体氛围与他人感受；协调关系，维持既有的互动模式。重视来自他人的回应与认可。对冲突与冷淡敏感；压力下过度介入他人事务。',
  },
  ESFP: {
    'en': 'Se dominant, Fi auxiliary. Attends to concrete experience and the reactions of people present; acts directly, tracks the mood of the interaction. Does not plan ahead; low tolerance for constraint and process. Under stress, expresses emotion openly.',
    'zh-CN':
      'Se 主导，Fi 辅助。关注具体体验与在场者的反应；直接行动，留意互动的情绪走向。不做事先计划；对约束与流程耐受度低。压力下直接表达情绪。',
  },
  ESTJ: {
    'en': 'Te dominant, Si auxiliary. Judges by verifiable fact and prior experience; sets goals and priorities before execution. Acceptance of a new approach depends on precedent. Low tolerance for ambiguous requirement and redundant process; under stress, emphasizes order and control.',
    'zh-CN':
      'Te 主导，Si 辅助。以可验证的事实与既往经验为判断依据；先定目标与优先级，再执行。对新方法的接受取决于先例。对含糊需求与冗余流程耐受度低；压力下强调秩序与控制。',
  },
  ESTP: {
    'en': 'Se dominant, Ti auxiliary. Responds directly to present information, acts then adjusts; judges by what verifies now. Low tolerance for long-horizon planning and abstract discussion. Under stress, becomes impatient and pursues immediate results.',
    'zh-CN':
      'Se 主导，Ti 辅助。直接回应当下信息，先行动再调整；以此刻可验证的事实为判断依据。对长周期规划与抽象讨论耐受度低。压力下失去耐心，追求即时结果。',
  },
  INFJ: {
    'en': 'Ni dominant, Fe auxiliary. Forms integrated judgments about people and situations from scattered input; tracks long-term direction and underlying motive. Reserved in expression, values shared understanding. Attends less to immediate detail; under stress, over-interprets or withdraws.',
    'zh-CN':
      'Ni 主导，Fe 辅助。由零散信息形成对人与情境的整体判断；追踪长期方向与潜在动机。表达克制，重视彼此理解。对即时细节关注较少；压力下过度解读或退缩。',
  },
  INFP: {
    'en': 'Fi dominant, Ne auxiliary. Judges by internal value and personal significance. Divergent in thought, compares among possibilities. Low tolerance for conflict and competition; under stress, withdraws from concrete work into internal reflection.',
    'zh-CN':
      'Fi 主导，Ne 辅助。以内部价值与个人意义为判断依据。思维发散，在多种可能性之间比较。对冲突与竞争耐受度低；压力下从具体工作退回到内部反思。',
  },
  INTJ: {
    'en': "Ni dominant, Te auxiliary. Forms a long-range direction first, then reduces it to an executable path; low patience for inefficiency and repeated discussion. Independent in judgment. Attends less to present detail and others' affect; under stress, emphasizes control and efficiency.",
    'zh-CN':
      'Ni 主导，Te 辅助。先形成长期方向，再将其落到可执行路径；对低效与反复讨论耐心有限。判断独立。对当下细节与他人情绪关注较少；压力下强调控制与效率。',
  },
  INTP: {
    'en': 'Ti dominant, Ne auxiliary. Builds a conceptual frame before discussion; engaged by the reasoning more than the conclusion. Sensitive to imprecise definition, revises repeatedly. Weak at execution and closure; under stress, detaches from practical constraint.',
    'zh-CN':
      'Ti 主导，Ne 辅助。先建立概念框架，再进入讨论；关注推理过程多于结论。对不精确的定义敏感，反复修订。执行与收尾能力弱；压力下脱离现实约束。',
  },
  ISFJ: {
    'en': 'Si dominant, Fe auxiliary. Retains specific people and events; attends to others through familiar patterns, values commitment and stability. Sensitive to conflict, rarely states dissatisfaction directly. Adapts slowly to change; under stress, over-commits.',
    'zh-CN':
      'Si 主导，Fe 辅助。记住具体的人与事；以熟悉的模式关照他人，重视承诺与稳定。对冲突敏感，很少直接表达不满。适应变化较慢；压力下承担过多。',
  },
  ISFP: {
    'en': 'Fi dominant, Se auxiliary. Judges by personal feeling and value; attends to concrete experience in the present. Acts spontaneously, resists long-term constraint. Sensitive to criticism but rarely shows it; under stress, avoids or goes silent.',
    'zh-CN':
      'Fi 主导，Se 辅助。以个人感受与价值为判断依据；关注当下的具体体验。行动随性，抗拒长期约束。对批评敏感但很少表露；压力下回避或沉默。',
  },
  ISTJ: {
    'en': 'Si dominant, Te auxiliary. Relies on precedent and established norms; executes through validated procedure and holds detail consistency. Verifies facts before adopting an unproven approach. Needs time to absorb sudden change; under stress, falls back on routine.',
    'zh-CN':
      'Si 主导，Te 辅助。依赖先例与既有规范；以已验证的流程执行，并保持细节一致。采用未经验证的方法前先核实事实。吸收突发变化需要时间；压力下回落到既有常规。',
  },
  ISTP: {
    'en': "Ti dominant, Se auxiliary. Establishes the mechanism before handling the concrete problem; reacts quickly to the immediate situation. Dislikes advance planning and being asked to explain process. Limited attention to others' emotional expression; under stress, withdraws to work alone.",
    'zh-CN':
      'Ti 主导，Se 辅助。先厘清机制，再处理具体问题；对当下情境反应迅速。不喜欢事先规划，也不喜欢被要求解释过程。对他人情绪表达关注有限；压力下退回到独自处理。',
  },
};

export const BIG_FIVE_DOMAIN_DESCRIPTIONS: Record<
  PersonalityBigFiveDomain,
  Record<PersonalityBigFiveDomainLevel, LocalizedText>
> = {
  A: {
    high: {
      'en': "Accommodates and concedes, avoids open conflict; sensitive to others' emotional state, adjusts position readily.",
      'zh-CN': '迁就与让步，回避正面冲突；对他人情绪状态敏感，立场容易调整。',
    },
    low: {
      'en': 'States disagreement directly; low tolerance for compromise and social pleasantry; weighs relational impact less.',
      'zh-CN': '直接表达分歧；对妥协与社交客套耐受度低；较少权衡关系影响。',
    },
    medium: {
      'en': 'Cooperates or holds ground depending on the importance of the matter.',
      'zh-CN': '视事情的重要程度选择合作或坚持立场。',
    },
  },
  C: {
    high: {
      'en': 'Plans ahead, relies on lists and schedules; holds a clear definition of done, tends to deliver early; schedule change requires re-planning.',
      'zh-CN':
        '事先计划，依赖清单与日程；对完成标准有明确定义，倾向于提前交付；日程变动需要重新安排。',
    },
    low: {
      'en': 'Plans little, adjusts while working; low tolerance for fixed process and advance scheduling; closure tends to slip.',
      'zh-CN': '计划较少，边做边调整；对固定流程与提前排期耐受度低；收尾容易拖延。',
    },
    medium: {
      'en': 'Keeps a basic plan, absorbs temporary adjustment; requires progress without rigidity.',
      'zh-CN': '保留基本计划，可接受临时调整；要求推进，但不拘泥于固定安排。',
    },
  },
  E: {
    high: {
      'en': 'Initiates interaction, expresses directly, draws energy from external response; sustained solitude lowers activity level.',
      'zh-CN': '主动发起交流，表达直接，从外部回应中获取能量；长时间独处会降低活跃度。',
    },
    low: {
      'en': 'Waits to be approached, restrained in expression; sustained social contact drains and requires solitude to recover.',
      'zh-CN': '等待他人主动接近，表达克制；持续社交消耗精力，需要独处恢复。',
    },
    medium: {
      'en': 'Initiates or waits by context; needs some solitude after social contact.',
      'zh-CN': '视情境主动或等待；社交之后需要一定独处。',
    },
  },
  N: {
    high: {
      'en': 'Response intensity above average; higher sensitivity to pressure and uncertainty; longer recovery.',
      'zh-CN': '反应强度高于平均水平；对压力与不确定性的敏感度更高；恢复时间更长。',
    },
    low: {
      'en': 'Relatively stable; limited fluctuation under pressure; lower vigilance toward negative signal.',
      'zh-CN': '相对稳定；压力下波动有限；对负面信号的警觉度较低。',
    },
    medium: {
      'en': 'Fluctuation within common range; reacts to evident pressure, recovers quickly.',
      'zh-CN': '波动处于常见范围；对明显压力有反应，恢复较快。',
    },
  },
  O: {
    high: {
      'en': 'Prefers new information, abstract concept and cross-domain association; low tolerance for routine and repetition; weighs multiple possibilities.',
      'zh-CN': '偏好新信息、抽象概念与跨领域关联；对常规与重复耐受度低；权衡多种可能性。',
    },
    low: {
      'en': 'Prefers concrete, familiar, verifiable information; cautious toward new concept and practice; falls back on validated method.',
      'zh-CN': '偏好具体、熟悉、可验证的信息；对新概念与新做法持谨慎态度；回落到已验证的方法。',
    },
    medium: {
      'en': 'Accepts new method while retaining proven ones; trades off case by case.',
      'zh-CN': '接受新方法，同时保留已验证的方法；按具体情况权衡。',
    },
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
