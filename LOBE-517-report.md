# LOBE-517 P18 清理审查建议项与补测报告

基线：`origin/next` = `0dcbc3eb307`
Worktree：`/home/hardy/Workspace/LobeHub/lobehub-mbti-polish`
分支：`chore/mbti-cleanup`
审查报告：LOBE-513《P16-1 MBTI 改造实现审查报告（32d2fa050e7）》

## 一、LOBE-513「建议」逐条处理结果

以下按 LOBE-513 报告「建议（可改可不改）」章节 S1–S12 逐条给出处理决定和理由。
本次边界是「不改判定语义、不改 prompt、不改注入与 UI、不动 level 阈值」，因此凡会改变运行时行为或触及 UI / 注入的项均**不做**，并在下面说明为什么现在不该动。

### S1 \[Medium] 回滚不更新 profile metadata —— 不做

- **位置**：`packages/database/src/models/userMemory/personality.ts:241-248`、`apps/server/src/routers/lambda/personality.ts:63-98`、`src/features/Personality/components/MbtiView.tsx:57-65`
- **决定**：**不做**。
- **理由**：把 `target.metadata` 写回 profile 会改变 rollback 的持久状态，属于行为变更，超出本任务「不改任何行为」的边界。该问题需要独立决定「回滚后 pending 是清空还是恢复」的语义，并配套 rollback 测试与验收；在 P18 清理轮直接改会混入未验收的产品行为。
- **现状说明**：报告描述的问题仍然存在（页面 pending 提示来自回滚前版本）。本报告明确记录为**已知遗留**，待单独任务处理。

### S2 \[Medium] `traitRef` 不与承载条目交叉校验 —— 不做

- **位置**：`packages/memory-user-memory/src/schemas/personality.ts:150-166, 433-511`
- **决定**：**不做**。
- **理由**：在 `documentSchema.superRefine` 增加容器交叉校验会改变存储层接受的文档形状，属于判定 / 契约语义变更，超出本任务边界。且 `document.conclusion` 当前没有 evidence 容器，是否从合法路径中移除 `document.conclusion` 需要先确认旧数据兼容性，不能在这里顺手改。

### S3 \[Medium] 旧文档兼容约定没有类型约束，三处旧夹具仍用 `cognitiveFunctions` —— **部分做（旧夹具迁移）**

- **位置**：`apps/server/src/services/memory/userMemory/personality/__tests__/injection.test.ts`、`packages/database/src/models/userMemory/__tests__/personality.test.ts`、`packages/context-engine/src/providers/__tests__/UserMemoryInjector.personality.test.ts`
- **决定**：**做了**「旧夹具迁移」这一子项；**不做**「新增 `LegacyUserPersonalityDocument` 类型 / 把 `dimensions` 改成可选 / 把测试纳入 type-check」这些子项。
- **做了什么**：三处夹具改为写入 `mbti.dimensions`（EI/SN/TF/JP 四条 weak/clear judgement），`traitRef` 从 `mbti.cognitiveFunctions.Ni` 改为 `mbti.dimensions.EI`。这些测试分别验证注入门禁、DB history/rollback 与注入预算，并不以 legacy 文档为主题，迁移后仍然测同一行为，只是不再依赖一个类型上不存在的字段。
- **不做的理由**：引入 `LegacyUserPersonalityDocument` 或放宽 `dimensions?:` 会改变公共类型和 schema 契约，属于行为变更；把测试纳入 `tsconfig.type-check.json` 会影响全仓类型检查范围，也不属于清理。
- **已核实**：读取侧 fallback（`getDimensionJudgements` / `dimensionsFromLegacyType` / 提取器 `carriedDimensions`）均未改动，legacy 文档在生产路径上的兼容行为不变。

### S4 \[Medium] 整半 carry-over 时 reasoning 仍说 “Every scored item carries evidence from this round” —— 不做

- **位置**：`packages/memory-user-memory/src/extractors/personality.ts:644-669, 1049-1058`
- **决定**：**不做**。
- **理由**：`describeCarriedOver` 的文案会进入存储的 reasoning 和注入材料，属于用户可见文本变化；本任务明确不改 prompt、不改注入，因此不动。

### S5 \[Medium] 旧文档 function evidence 被复制到四个维度 —— 不做

- **位置**：`packages/memory-user-memory/src/extractors/personality.ts:367-398`（`carriedDimensions` legacy 分支）
- **决定**：**不做**。
- **理由**：改成按 function 含义分配或完全不挂 evidence 会改变上一版证据的沿用结果，属于判定语义变更，超出本任务边界。

### S6 \[Medium] 旧概念死代码与死文案仍在 —— **部分做（memory-user-memory 死代码）**

- **位置**：`packages/memory-user-memory/src/schemas/personalityStack.ts`、三处 locale key、`src/features/Personality/components/EvidenceDrawer.tsx:30-37`、`src/features/Personality/i18nKeys.ts:18-27`、`src/features/Personality/style.ts:196`
- **决定**：**做了** memory-user-memory 中已确认无生产调用者的死代码删除；**不做** UI /locale 侧清理。
- **已核实为死代码并删除**：`PERSONALITY_TYPE_STACKS`、`PersonalityFunctionStrengths`、`PersonalityStackError`、`deriveStackFromType`、`validateFunctionStack`、`describeFunctionStackDerivation`、`resolveDeterminedStack`（连同仅供其使用的 `typeCandidates`、`isExtravertedFunction`、`isJudgingFunction`、`DeterminedPersonalityStack` 和相关私有辅助函数），以及只为它们存在的测试用例（`personalityStack.test.ts` 中的 validate/derive 用例、`personalityDimensions.test.ts` 中的 `resolveDeterminedStack` describe）。
  - 核实方式：在删除前用 `git grep` 搜索每个符号，确认命中只有 `personalityStack.ts` 自身和对应测试文件，无生产调用者。删除后再次全仓搜索确认零命中。
  - 保留 `PERSONALITY_MBTI_TYPES` / `PersonalityMbtiTypeName` / `isPersonalityMbtiTypeName`：它们不是 S6 点名的死代码，且作为公共类型 helper 保留风险更低。
  - 保留 `dimensionsFromLegacyType` 的 re-export：生产注入、提取器与 UI 都仍在使用，不是死代码。
- **UI /locale 不做的理由**：本任务边界明确「不改注入与 UI」。删除 `personality.mbti.functions` / `shadowStack` / `stackPositionNote`、`FUNCTION_LABEL_KEYS` 分支和 `poleHeader` 属于 UI 文案与组件改动，需要单独验收。
- **关于 provider 的 `TYPE_STACKS` 副本**：`packages/context-engine/src/providers/PersonalityInjector.ts:36-54` 仍有一份八功能表且被 `determinedFunctionStack` 使用，是**活代码**，未删除；S6 建议的「收敛到共享实现」属于行为 / 架构变更，不做。

### S7 \[Low] `typeSwitch` 只能表达第一个变化的维度 —— 不做

- **位置**：`packages/memory-user-memory/src/schemas/personalityStack.ts:300-311, 493-516`
- **决定**：**不做**。
- **理由**：把单字段改成 `changes: Array<...>` 会改变 metadata 契约和 router 输出，属于行为变更。

### S8 \[Low] `insufficient_dimensions` 在 call C 之后才跳过 —— 不做

- **位置**：`apps/server/src/services/memory/userMemory/personality/service.ts:245-248`、`packages/memory-user-memory/src/extractors/personality.ts:1043`
- **决定**：**不做**。
- **理由**：把 skip 提前会改变提取器返回路径与服务调用次数，属于判定语义变更；成本优化应单独评估。

### S9 \[Low] 存储 schema 允许 `undetermined + evidence` 等反例 —— 不做

- **位置**：`packages/memory-user-memory/src/schemas/personality.ts:273-316, 387-415, 427-432`
- **决定**：**不做**。
- **理由**：收紧 schema 会拒绝当前能写入的文档形状，属于判定语义变更，超出本任务边界。

### S10 \[Low] rule 1 文案与实现不一致 —— 不做

- **位置**：`packages/memory-user-memory/src/schemas/personalityStack.ts:373-384, 422-432`
- **决定**：**不做**。
- **理由**：改注释本身无害，但真正需要决定的是「pending 是否保留」的语义；只改文案不改实现会掩盖问题，改实现则属于行为变更。留待语义决策任务。

### S11 \[Low] 历史详情抽屉与 UI 的 X 描述路径没有组件测试 —— 不做

- **位置**：`src/features/Personality/components/HistoryDetailDrawer.tsx:159-177`、`src/features/Personality/components/MbtiView.tsx:41`
- **决定**：**不做**。
- **理由**：本任务验收命令只覆盖 `packages/memory-user-memory`；新增 React 组件测试超出边界，且仓库 testing skill 明确「No new component tests」。

### S12 \[Low] 其他小问题 —— 不做

- **位置**：多处（英文单复数、metadata 重复表达、`MbtiDimension.poles`、provider alternatives、`outcome.dimensions ?? []` 死兜底、pending 解析重复）
- **决定**：**不做**。
- **理由**：英文文案属于 UI 文案变更；metadata 去重、`poles` 删除、provider 渲染与解析函数收敛都涉及行为或 UI，超出本任务边界。逐项说明见上表各条。

## 二、补测内容

### 1. 首版 weak 采信的独立回归

- **文件**：`packages/memory-user-memory/src/schemas/personalityDimensions.test.ts`
- **用例**：`accepts a weak F on the first revision because there is no stored X to protect`
- **断言**：没有上一版时，TF 维给 `weak` 的 `F`，结果类型为 `ISFJ`，且 TF judgement 为 `{ clarity: 'weak', lean: 'F' }`，`typeSwitch` 记录 `X → F`。
- **与相邻用例的区别**：前一个用例 `keeps a stored X when this round only has a weak signal` 用 `previous: { type: 'ISXJ' }`，断言同样的 weak F **不会**填入 stored X，结果为 `ISXJ`。两条测试各自独立，分别覆盖「首版无 stored X → 采信 weak」与「有上一版且为字母 X → weak 沿用 X」。
- **说明**：原 `still takes a weak letter on the first revision (no stored X)` 用例与本用例语义重复，已替换为这个更明确的版本，不新增重复测试。

### 2. 旧 metadata 形状回放

- **文件**：`packages/memory-user-memory/src/extractors/personality.golden.test.ts`
- **用例**：`reads old metadata without carriedOver or pending and treats them as empty`
- **断言**：喂一份只含 `model` / `promptVersion` / `sources` 的旧 metadata（没有 `carriedOver`、也没有 `pending`），提取器正常返回，不报错；`result.pending` 为 `{}`，`result.carriedOver` 为空结构 `{ 'no-evidence': [], 'unattributed-evidence': [] }`，类型仍为 `INTJ`。
- **说明**：该用例在提取器级回放旧 metadata 形状；服务层 `readPendingDimensions` 对缺字段返回 `{}` 的防御逻辑未改动。

## 三、验证结果

| 检查                                                                                       | 结果                                               |
| ------------------------------------------------------------------------------------------ | -------------------------------------------------- |
| `cd packages/memory-user-memory && NODE_ENV=test bunx vitest run`                          | ✅ 22 files / 163 tests passed                     |
| `bun run type-check`                                                                       | ✅ 退出码 0                                        |
| `bun run check`（7 个改动文件）                                                            | ✅ lint clean（2 处格式自动修复），tests 86 passed |
| `cd packages/context-engine && bunx vitest run .../UserMemoryInjector.personality.test.ts` | ✅ 10 tests passed                                 |
| 新增两条测试                                                                               | ✅ 均通过（见上方测试文件）                        |

**环境说明**：`apps/server` 的两个测试文件在本 worktree 中无法通过 Vitest 启动：`injection.test.ts` 被 `agent-templates` 的 `.md` import-analysis 阻断，`service.test.ts` 报 `Cannot find package '@/database/core/getTestDB'`。这两者是新 worktree 的依赖 / 别名环境问题，与本次改动无关；相关文件的 lint 与类型检查已通过 `bun run check` / `bun run type-check` 验证。

## 四、改动文件清单

- `packages/memory-user-memory/src/schemas/personalityStack.ts`：删除 S6 已确认无生产调用者的八功能栈 / 强度死代码
- `packages/memory-user-memory/src/schemas/personalityStack.test.ts`：删除对应死代码测试，保留仍在使用的 `dimensionsFromLegacyType` 测试
- `packages/memory-user-memory/src/schemas/personalityDimensions.test.ts`：首版 weak 独立断言；删除 `resolveDeterminedStack` 死代码测试
- `packages/memory-user-memory/src/extractors/personality.golden.test.ts`：旧 metadata 形状回放测试
- `apps/server/src/services/memory/userMemory/personality/__tests__/injection.test.ts`：旧夹具迁移到 `dimensions`
- `packages/database/src/models/userMemory/__tests__/personality.test.ts`：旧夹具迁移到 `dimensions`
- `packages/context-engine/src/providers/__tests__/UserMemoryInjector.personality.test.ts`：旧夹具迁移到 `dimensions`
