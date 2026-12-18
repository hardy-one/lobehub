#!/usr/bin/env node
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { createResolver } from './ast-resolver.mjs';
import {
  CONTEXTS,
  GROUP_ROUTER_CONTEXT_OVERRIDES,
  GROUP_SERVICE_OVERRIDES,
  ROUTE_HANDLER_RULES,
  ROUTER_CONTEXT,
  SERVICE_OVERRIDES,
  SHARED_RPC_ALLOWLIST,
  WORKFLOW_MOUNT_BASE,
  WORKFLOW_RULES,
} from './context-map.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const REPO_ROOT = path.resolve(__dirname, '../..');
const BASELINE_COMMIT = process.env.BASELINE_COMMIT ?? '5270b46b30a';
const require = createRequire(import.meta.url);

const ROUTER_GROUPS = [
  {
    exportName: 'lambdaRouter',
    file: 'apps/server/src/routers/lambda/index.ts',
    name: 'lambda',
  },
  {
    exportName: 'asyncRouter',
    file: 'apps/server/src/routers/async/index.ts',
    name: 'async',
  },
  {
    exportName: 'mobileRouter',
    file: 'apps/server/src/routers/mobile/index.ts',
    name: 'mobile',
  },
  {
    exportName: 'toolsRouter',
    file: 'apps/server/src/routers/tools/index.ts',
    name: 'tools',
  },
];

const TARGET_SHAPE_LABELS = {
  connectrpc: 'ConnectRPC RPC',
  preserve_http: '保留 HTTP',
  river_job: 'River Job',
};

function toPosix(file) {
  return file.split(path.sep).join('/');
}

function pascalCase(value) {
  return value
    .split(/[^A-Za-z0-9]+/)
    .filter(Boolean)
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join('');
}

function normalizeRouteSegment(segment) {
  const optionalCatchAll = segment.match(/^\[\[\.\.\.(.+)\]\]$/);
  if (optionalCatchAll) return '*';
  const catchAll = segment.match(/^\[\.\.\.(.+)\]$/);
  if (catchAll) return `:${catchAll[1]}*`;
  const parameter = segment.match(/^\[(.+)\]$/);
  if (parameter) return `:${parameter[1]}`;
  return segment;
}

function routePathFromKey(key) {
  const segments = key.split('/');
  return `/${segments.join('/')}`;
}

function normalizedUrlPattern(key) {
  const segments = key.split('/').map(normalizeRouteSegment);
  return `/${segments.join('/')}`;
}

function extractWorkflowEndpoints(directory, mountBase) {
  const endpoints = new Set();
  const files = [];
  const walk = (dir) => {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        if (entry.name === '__tests__') continue;
        walk(full);
      } else if (entry.name.endsWith('.ts') && !entry.name.endsWith('.test.ts')) {
        files.push(full);
      }
    }
  };
  walk(directory);

  for (const file of files) {
    const text = fs.readFileSync(file, 'utf8');
    for (const match of text.matchAll(/url:\s*['"]([^'"]+)['"]/g)) {
      const url = match[1];
      if (url.startsWith('/api/workflows/')) endpoints.add(url);
    }
  }

  const indexFile = path.join(directory, 'index.ts');
  if (fs.existsSync(indexFile)) {
    const indexText = fs.readFileSync(indexFile, 'utf8');
    for (const match of indexText.matchAll(
      /\.(?:get|post|put|patch|delete)\(\s*['"]([^'"]+)['"]/g,
    )) {
      const fragment = match[1];
      if (fragment.startsWith('/api/')) endpoints.add(fragment);
      else endpoints.add(`${mountBase}${fragment.startsWith('/') ? '' : '/'}${fragment}`);
    }
  }

  return [...endpoints].sort();
}

function buildProcedureEntries(resolver) {
  const procedures = [];
  const countsByGroup = {};
  const topRouterKeysByGroup = {};

  for (const group of ROUTER_GROUPS) {
    const entryFile = path.join(REPO_ROOT, group.file);
    topRouterKeysByGroup[group.name] = resolver.listRouterTopLevelKeys(entryFile, group.exportName);
    const rawProcedures = resolver.enumerateRouter(entryFile, group.exportName);
    countsByGroup[group.name] = rawProcedures.length;

    for (const raw of rawProcedures) {
      const topRouter = raw.path[0];
      const rest = raw.path.slice(1);
      const pathString = raw.path.join('.');
      const context =
        GROUP_ROUTER_CONTEXT_OVERRIDES[`${group.name}.${topRouter}`] ??
        GROUP_ROUTER_CONTEXT_OVERRIDES[topRouter] ??
        ROUTER_CONTEXT[topRouter];

      if (!context || !CONTEXTS.includes(context)) {
        throw new Error(
          `Unmapped router "${topRouter}" for ${group.name} procedure "${pathString}". Add it to scripts/native-inventory/context-map.mjs.`,
        );
      }

      const override =
        GROUP_SERVICE_OVERRIDES[`${group.name}.${topRouter}`] ??
        SERVICE_OVERRIDES[topRouter] ??
        SERVICE_OVERRIDES[`${group.name}.${topRouter}`];
      const serviceName = override?.serviceName ?? `${pascalCase(topRouter)}Service`;
      const service = `lobehub.v1.${context}.${serviceName}`;
      const rpc =
        override?.rpcName ?? (rest.length ? rest.map(pascalCase).join('') : pascalCase(topRouter));

      procedures.push({
        context,
        definitionFile: raw.definitionFile,
        definitionLine: raw.definitionLine,
        group: group.name,
        inputType: raw.inputType,
        kind: raw.kind,
        mountFile: raw.mountFile,
        mountLine: raw.mountLine,
        outputType: raw.outputType,
        path: pathString,
        procedure: `${group.name}.${pathString}`,
        rpc,
        service,
        sourceFile: raw.sourceFile,
        sourceLine: raw.sourceLine,
        specialTypes: raw.specialTypes,
        streamMode: raw.streamMode,
        streaming: raw.streaming,
        streamingKind: raw.streamingKind,
      });
    }
  }

  procedures.sort((a, b) => {
    const groupDelta =
      ROUTER_GROUPS.findIndex((group) => group.name === a.group) -
      ROUTER_GROUPS.findIndex((group) => group.name === b.group);
    if (groupDelta !== 0) return groupDelta;
    return a.path.localeCompare(b.path);
  });

  return { countsByGroup, procedures, topRouterKeysByGroup };
}

function validateProcedures(procedures) {
  const requiredFields = [
    'context',
    'service',
    'rpc',
    'procedure',
    'kind',
    'sourceFile',
    'sourceLine',
    'streaming',
  ];
  const seen = new Set();
  for (const procedure of procedures) {
    for (const field of requiredFields) {
      if (procedure[field] === undefined || procedure[field] === null || procedure[field] === '') {
        throw new Error(`Procedure "${procedure.procedure}" is missing required field "${field}"`);
      }
    }
    if (seen.has(procedure.procedure)) {
      throw new Error(`Duplicate procedure key: ${procedure.procedure}`);
    }
    seen.add(procedure.procedure);
    if (!CONTEXTS.includes(procedure.context)) {
      throw new Error(`Invalid context "${procedure.context}" for ${procedure.procedure}`);
    }
  }

  const byTarget = new Map();
  for (const procedure of procedures) {
    const key = `${procedure.service}#${procedure.rpc}`;
    if (!byTarget.has(key)) byTarget.set(key, []);
    byTarget.get(key).push(procedure);
  }

  const collisions = [];
  for (const [key, items] of byTarget) {
    if (items.length <= 1 || SHARED_RPC_ALLOWLIST.has(key)) continue;
    const first = items[0];
    const allSameDefinition = items.every(
      (item) =>
        item.path === first.path &&
        item.sourceFile === first.sourceFile &&
        item.sourceLine === first.sourceLine,
    );
    if (allSameDefinition) continue;
    collisions.push({ items, key });
  }

  if (collisions.length > 0) {
    const lines = collisions.map(({ key, items }) => {
      const paths = items.map(
        (item) => `${item.procedure} (${item.sourceFile}:${item.sourceLine})`,
      );
      return `  ${key}: ${paths.join(', ')}`;
    });
    throw new Error(`Target RPC collisions detected:\n${lines.join('\n')}`);
  }
}

function buildRouteHandlers(resolver) {
  const routeRoot = path.join(REPO_ROOT, 'apps/server/src/routeHandlers');
  const rawHandlers = resolver.enumerateRouteHandlers(routeRoot);

  const routeHandlers = rawHandlers.map((raw) => {
    const key = toPosix(path.relative(routeRoot, raw.file)).replace(/\/route\.ts$/, '');
    const rule = ROUTE_HANDLER_RULES[key];
    if (!rule) {
      throw new Error(
        `Missing route-handler rule for "${key}". Add it to scripts/native-inventory/context-map.mjs.`,
      );
    }
    if (raw.methods.length === 0) {
      throw new Error(`Route handler has no exported HTTP method: ${key}`);
    }
    if (!CONTEXTS.includes(rule.context)) {
      throw new Error(`Invalid route-handler context "${rule.context}" for ${key}`);
    }
    const streaming = rule.streaming ?? raw.sseLike;
    const streamingKind = streaming ? (rule.streamingKind ?? 'server_stream') : null;
    return {
      context: rule.context,
      ...(rule.crossContext ? { crossContext: true } : {}),
      ...(rule.relatedContexts ? { relatedContexts: rule.relatedContexts } : {}),
      methods: raw.methods,
      note: rule.note,
      ...(rule.responseKind ? { responseKind: rule.responseKind } : {}),
      route: routePathFromKey(key),
      routeFile: `apps/server/src/routeHandlers/${key}/route.ts`,
      ...(rule.targetRpc ? { targetRpc: rule.targetRpc } : {}),
      ...(rule.targetService ? { targetService: rule.targetService } : {}),
      streamMode: streaming ? 'server_stream' : 'unary',
      streaming,
      streamingKind,
      targetShape: rule.targetShape,
      targetShapeLabel: TARGET_SHAPE_LABELS[rule.targetShape],
      urlPattern: normalizedUrlPattern(key),
    };
  });

  const visitedKeys = new Set(routeHandlers.map((handler) => handler.routeFile));
  const unusedRules = Object.keys(ROUTE_HANDLER_RULES).filter(
    (key) => !visitedKeys.has(`apps/server/src/routeHandlers/${key}/route.ts`),
  );
  if (unusedRules.length > 0) {
    throw new Error(`Unused route-handler rules: ${unusedRules.join(', ')}`);
  }

  routeHandlers.sort((a, b) => a.route.localeCompare(b.route));
  return routeHandlers;
}

function buildWorkflows() {
  const workflowsRoot = path.join(REPO_ROOT, 'apps/server/src/router-hono/workflows');
  const directories = fs
    .readdirSync(workflowsRoot, { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .map((entry) => entry.name)
    .sort();
  const workflowDirectories = directories.filter((name) => name !== 'middlewares');

  const workflows = workflowDirectories.map((family) => {
    const rule = WORKFLOW_RULES[family];
    if (!rule) {
      throw new Error(
        `Missing workflow rule for "${family}". Add it to scripts/native-inventory/context-map.mjs.`,
      );
    }
    if (!CONTEXTS.includes(rule.context)) {
      throw new Error(`Invalid workflow context "${rule.context}" for ${family}`);
    }
    const mountBase = WORKFLOW_MOUNT_BASE[family];
    const directory = path.join(workflowsRoot, family);
    const endpoints = extractWorkflowEndpoints(directory, mountBase);
    if (endpoints.length === 0) {
      throw new Error(`Workflow "${family}" exposes no endpoints`);
    }
    return {
      context: rule.context,
      endpoints,
      family,
      indexFile: `apps/server/src/router-hono/workflows/${family}/index.ts`,
      mountBase,
      note: rule.note,
      targetShape: 'river_job',
      targetShapeLabel: TARGET_SHAPE_LABELS.river_job,
    };
  });

  const unusedRules = Object.keys(WORKFLOW_RULES).filter(
    (family) => !workflowDirectories.includes(family),
  );
  if (unusedRules.length > 0) {
    throw new Error(`Unused workflow rules: ${unusedRules.join(', ')}`);
  }

  const countReconciliation = {
    nonWorkflowDirectories: directories.filter((name) => name === 'middlewares'),
    specStatedWorkflowCount: 15,
    workflowDirectoriesIncludingMiddleware: directories.length,
    workflowFamilies: workflows.length,
    note:
      directories.length === 15
        ? 'The baseline has 15 child directories under router-hono/workflows; middlewares/ is the shared QStash auth middleware, leaving 14 workflow families (the spec count of 15 appears to include middlewares/).'
        : 'Workflow directory count differs from the spec; inspect the baseline.',
  };

  return { countReconciliation, workflows };
}

function summarize({
  countReconciliation,
  countsByGroup,
  procedures,
  routeHandlers,
  topRouterKeysByGroup,
  workflows,
}) {
  const contextCounts = Object.fromEntries(CONTEXTS.map((context) => [context, 0]));
  const servicesByContext = Object.fromEntries(CONTEXTS.map((context) => [context, new Set()]));
  const rpcsByContext = Object.fromEntries(CONTEXTS.map((context) => [context, new Set()]));
  const streamingProcedures = [];
  const specialTypeCounts = {};
  const outputTypeCounts = { explicit: 0, inferred: 0 };
  let voidInputCount = 0;

  for (const procedure of procedures) {
    contextCounts[procedure.context] += 1;
    servicesByContext[procedure.context].add(procedure.service);
    rpcsByContext[procedure.context].add(`${procedure.service}#${procedure.rpc}`);
    if (procedure.streaming) streamingProcedures.push(procedure.procedure);
    if (procedure.outputType === 'inferred') outputTypeCounts.inferred += 1;
    else outputTypeCounts.explicit += 1;
    if (procedure.inputType === 'void') voidInputCount += 1;
    for (const specialType of procedure.specialTypes) {
      specialTypeCounts[specialType] = (specialTypeCounts[specialType] ?? 0) + 1;
    }
  }

  const total = procedures.length;
  const services = Object.fromEntries(
    CONTEXTS.map((context) => [context, [...servicesByContext[context]].sort()]),
  );
  const targetRpcCount = Object.values(rpcsByContext).reduce((sum, set) => sum + set.size, 0);
  const uniqueRpcCountsByContext = Object.fromEntries(
    CONTEXTS.map((context) => [context, rpcsByContext[context].size]),
  );
  const workflowContexts = Object.fromEntries(CONTEXTS.map((context) => [context, 0]));
  for (const workflow of workflows) workflowContexts[workflow.context] += 1;
  const routeTargetShapeCounts = {};
  for (const handler of routeHandlers) {
    routeTargetShapeCounts[handler.targetShape] =
      (routeTargetShapeCounts[handler.targetShape] ?? 0) + 1;
  }

  return {
    baselineCommit: BASELINE_COMMIT,
    countsByGroup: { ...countsByGroup, total },
    contextCounts,
    outputTypeCounts,
    routeHandlerContexts: Object.fromEntries(
      CONTEXTS.map((context) => [
        context,
        routeHandlers.filter((handler) => handler.context === context).length,
      ]),
    ),
    routeHandlers: routeHandlers.length,
    routeHandlerStreaming: routeHandlers
      .filter((handler) => handler.streaming)
      .map((handler) => handler.route),
    routeHandlerStreamingCount: routeHandlers.filter((handler) => handler.streaming).length,
    routeTargetShapeCounts,
    services,
    servicesByContextCount: Object.fromEntries(
      CONTEXTS.map((context) => [context, servicesByContext[context].size]),
    ),
    specialTypeCounts,
    streamingProcedures,
    streamingProcedureCount: streamingProcedures.length,
    targetRpcCount,
    topRouterCountsByGroup: Object.fromEntries(
      Object.entries(topRouterKeysByGroup).map(([group, keys]) => [group, keys.length]),
    ),
    totalProcedures: total,
    uniqueDefinitionCount: new Set(
      procedures.map((procedure) => `${procedure.sourceFile}:${procedure.sourceLine}`),
    ).size,
    uniqueRpcCountsByContext,
    unmapped: [],
    voidInputCount,
    workflowFamilies: workflows.length,
    workflowCountReconciliation: countReconciliation,
    workflowContexts,
    workflowEndpointCount: workflows.reduce((sum, workflow) => sum + workflow.endpoints.length, 0),
  };
}

function formatNumber(value) {
  return String(value).replaceAll(/\B(?=(\d{3})+(?!\d))/g, ',');
}

function sha256(value) {
  return createHash('sha256').update(value).digest('hex');
}

function renderSummaryTables(summary) {
  const groupRows = ROUTER_GROUPS.map(
    (group) =>
      `| \`${group.name}\` | ${summary.topRouterCountsByGroup[group.name]} | ${formatNumber(summary.countsByGroup[group.name])} |`,
  );
  const servicesTotal = Object.values(summary.servicesByContextCount).reduce(
    (sum, value) => sum + value,
    0,
  );
  const contextRows = CONTEXTS.map(
    (context) =>
      `| \`${context}\` | ${formatNumber(summary.contextCounts[context])} | ${formatNumber(summary.uniqueRpcCountsByContext[context])} | ${summary.servicesByContextCount[context]} | ${summary.routeHandlerContexts[context]} | ${summary.workflowContexts[context]} |`,
  );
  return [
    '| tRPC 组 | 顶层 router | procedures |',
    '| --- | ---: | ---: |',
    ...groupRows,
    `| **合计** | — | **${formatNumber(summary.totalProcedures)}** |`,
    '',
    '| 上下文 | procedures | 唯一 RPC | services | route.ts | workflow families |',
    '| --- | ---: | ---: | ---: | ---: | ---: |',
    ...contextRows,
    `| **合计** | **${formatNumber(summary.totalProcedures)}** | **${formatNumber(summary.targetRpcCount)}** | **${servicesTotal}** | **${summary.routeHandlers}** | **${summary.workflowFamilies}** |`,
  ].join('\n');
}

function renderKeyNumbers(summary, procedures) {
  const servicesTotal = Object.values(summary.servicesByContextCount).reduce(
    (sum, value) => sum + value,
    0,
  );
  const groupText = ROUTER_GROUPS.map(
    (group) => `${group.name} ${formatNumber(summary.countsByGroup[group.name])}`,
  ).join(' / ');
  const streamingRpcCount = new Set(
    procedures
      .filter((procedure) => procedure.streaming)
      .map((procedure) => `${procedure.service}#${procedure.rpc}`),
  ).size;
  return [
    `- **tRPC**：4 组共 **${formatNumber(summary.totalProcedures)}** 条 procedure（${groupText}）；按 \`sourceFile:sourceLine\` 去重 **${formatNumber(summary.uniqueDefinitionCount)}** 个定义；按 \`(service, rpc)\` 去重 **${formatNumber(summary.targetRpcCount)}** 个目标 RPC；7 域共 **${servicesTotal}** 个 service。`,
    `- **未归属**：**${summary.unmapped.length}**。`,
    `- **文件路由**：**${summary.routeHandlers}** 个；保留 HTTP **${summary.routeTargetShapeCounts.preserve_http ?? 0}**，ConnectRPC RPC **${summary.routeTargetShapeCounts.connectrpc ?? 0}**（其中 **${summary.routeHandlerStreamingCount}** 个 server streaming）。`,
    `- **Workflows**：**${summary.workflowFamilies}** 个 family（**${summary.workflowCountReconciliation.workflowDirectoriesIncludingMiddleware}** 个目录，含 \`middlewares/\`），**${summary.workflowEndpointCount}** 个端点；全部 River Job。`,
    `- **流式**：tRPC **${summary.streamingProcedureCount}** 条 procedure / **${streamingRpcCount}** 个唯一 RPC；文件路由 **${summary.routeHandlerStreamingCount}** 条。`,
  ].join('\n');
}

function renderServiceRpcList(procedures) {
  const lines = [];
  CONTEXTS.forEach((context, index) => {
    const list = procedures.filter((procedure) => procedure.context === context);
    const services = [...new Set(list.map((procedure) => procedure.service))].sort();
    const uniqueRpcCount = new Set(list.map((procedure) => `${procedure.service}#${procedure.rpc}`))
      .size;
    lines.push(
      `### 3.${index + 1} \`${context}\`（${formatNumber(list.length)} procedures / ${services.length} services / ${formatNumber(uniqueRpcCount)} unique RPCs）`,
    );
    lines.push('');
    for (const service of services) {
      const items = list.filter((procedure) => procedure.service === service);
      const rpcs = new Map();
      for (const item of items) {
        const current = rpcs.get(item.rpc);
        if (!current || (item.streaming && !current.streaming)) {
          rpcs.set(item.rpc, { kind: item.kind, streaming: item.streaming });
        }
      }
      const rpcText = [...rpcs.entries()]
        .sort((a, b) => a[0].localeCompare(b[0]))
        .map(([rpc, value]) => (value.streaming ? `\`${rpc}\` ⚡` : `\`${rpc}\``))
        .join(', ');
      lines.push(
        `- \`${service}\` — ${rpcs.size} RPC${rpcs.size === 1 ? '' : 's'} / ${items.length} procedure${items.length === 1 ? '' : 's'}: ${rpcText}`,
      );
    }
    lines.push('');
  });
  return lines.join('\n').trimEnd();
}

function renderSpecialTypesTable(summary) {
  const rows = [
    ['Date', '`google.protobuf.Timestamp`', '统一 UTC；替代 SuperJSON Date。'],
    ['Tuple', '具名 message 或 `repeated`', '固定长度元组（如 `range`）优先具名 message。'],
    [
      'Record',
      '`google.protobuf.Struct` 或 `map<string, ...>`',
      '按 value schema 定；常见于 metadata/config。',
    ],
    ['ArbitraryJSON', '`google.protobuf.Value` / `Struct`', '`z.any` / `z.unknown` / `z.json`。'],
    [
      'LargeJSON',
      '`bytes`（JSON 编码）或 `Struct` + 大小上限',
      '大 payload 建议对象存储引用，避免超过 ConnectRPC 消息上限。',
    ],
    ['Base64', '`bytes`', '当前仅 `asr.transcribe` 的 `audioBase64`。'],
    ['Map', '`map<K, V>`', '当前 wire schema 中为 0；handler 内部 Map 不计。'],
    ['Set', '`repeated<T>`', '当前 wire schema 中为 0；handler 内部 Set 不计。'],
    ['File/Blob', '`bytes` 或 S3 预签名 / 保留 HTTP 文件代理', '当前 wire schema 中为 0。'],
    ['Bytes', '`bytes`', '当前 wire schema 中为 0。'],
    ['BigInt', '`string`', '当前 wire schema 中为 0。'],
  ];
  return [
    '| 标记 | procedure 条数 | 目标 proto 表示 | 说明 |',
    '| --- | ---: | --- | --- |',
    ...rows.map(
      ([tag, representation, note]) =>
        `| \`${tag}\` | ${formatNumber(summary.specialTypeCounts[tag] ?? 0)} | ${representation} | ${note} |`,
    ),
  ].join('\n');
}

function renderStreamingProceduresTable(procedures) {
  const streaming = procedures.filter((procedure) => procedure.streaming);
  if (streaming.length === 0) return '无。';
  return [
    '| procedure | 目标 RPC | kind | streamingKind | 源位置 |',
    '| --- | --- | --- | --- | --- |',
    ...streaming.map(
      (procedure) =>
        `| \`${procedure.procedure}\` | \`${procedure.service}/${procedure.rpc}\` | ${procedure.kind} | ${procedure.streamingKind ?? 'server_stream'} | \`${procedure.sourceFile}:${procedure.sourceLine}\` |`,
    ),
  ].join('\n');
}

function renderStreamingRoutesTable(routeHandlers) {
  const streaming = routeHandlers.filter((handler) => handler.streaming);
  if (streaming.length === 0) return '无。';
  return [
    '| Route | Methods | Context | 目标 RPC | streamingKind |',
    '| --- | --- | --- | --- | --- |',
    ...streaming.map(
      (handler) =>
        `| \`${handler.route}\` | ${handler.methods.join(', ')} | ${handler.context} | \`${handler.targetService}/${handler.targetRpc}\` | ${handler.streamingKind ?? 'server_stream'} |`,
    ),
  ].join('\n');
}

function renderRouteHandlerTable(routeHandlers) {
  return [
    '| Route | Methods | Context | 目标形态 | 目标 service / RPC | Streaming |',
    '| --- | --- | --- | --- | --- | --- |',
    ...routeHandlers.map((handler) => {
      const context = handler.crossContext
        ? `${handler.context}（cross-context）`
        : handler.context;
      const target = handler.targetService
        ? `\`${handler.targetService}/${handler.targetRpc}\``
        : '—';
      const streaming = handler.streaming ? `yes（${handler.streamingKind}）` : 'no';
      return `| \`${handler.route}\` | ${handler.methods.join(', ')} | ${context} | ${handler.targetShapeLabel} | ${target} | ${streaming} |`;
    }),
  ].join('\n');
}

function renderWorkflowTable(workflows) {
  return [
    '| Family | Context | 目标形态 | Mount base | Endpoints |',
    '| --- | --- | --- | --- | --- |',
    ...workflows.map(
      (workflow) =>
        `| \`${workflow.family}\` | ${workflow.context} | ${workflow.targetShapeLabel} | \`${workflow.mountBase}\` | ${workflow.endpoints.map((endpoint) => `\`${endpoint}\``).join('<br>')} |`,
    ),
  ].join('\n');
}

function renderEmptyRouters(topRouterKeysByGroup, procedures) {
  return ROUTER_GROUPS.map((group) => {
    const present = new Set(
      procedures
        .filter((procedure) => procedure.group === group.name)
        .map((procedure) => procedure.path.split('.')[0]),
    );
    const empty = topRouterKeysByGroup[group.name].filter((key) => !present.has(key));
    if (empty.length === 0) return `- \`${group.name}\`（0）：无`;
    return `- \`${group.name}\`（${empty.length}）：${empty.map((key) => `\`${key}\``).join(', ')}`;
  }).join('\n');
}

function renderOutputHashes(proceduresJson, routeHandlersJson) {
  return [
    '| 文件 | SHA-256 |',
    '| --- | --- |',
    `| \`docs/development/native-migration-assets/contract-procedures.json\` | \`${sha256(proceduresJson)}\` |`,
    `| \`docs/development/native-migration-assets/route-handlers.json\` | \`${sha256(routeHandlersJson)}\` |`,
  ].join('\n');
}

function renderOutputTypeStats(summary) {
  return `- 输出类型：显式 \`.output()\` / handler 返回类型标注 **${formatNumber(summary.outputTypeCounts.explicit)}** 条，\`inferred\` **${formatNumber(summary.outputTypeCounts.inferred)}** 条；输入为 \`void\` 的 **${formatNumber(summary.voidInputCount)}** 条（均按 procedure 条数计，含 mobile 镜像）。`;
}

function formatRunOutput(summary, countsByGroup, procedures) {
  const lines = ['tRPC procedures by group:'];
  for (const group of ROUTER_GROUPS) {
    lines.push(`  ${group.name.padEnd(8)} ${String(countsByGroup[group.name]).padStart(5)}`);
  }
  lines.push(`  ${'total'.padEnd(8)} ${String(procedures.length).padStart(5)}`);
  lines.push('');
  lines.push('Procedures by context:');
  for (const context of CONTEXTS) {
    lines.push(
      `  ${context.padEnd(12)} ${String(summary.contextCounts[context]).padStart(5)} procedures  ${String(summary.servicesByContextCount[context]).padStart(3)} services`,
    );
  }
  lines.push('');
  lines.push(`Streaming tRPC procedures: ${summary.streamingProcedureCount}`);
  lines.push(`Target RPCs after mobile/health deduplication: ${summary.targetRpcCount}`);
  lines.push(`Route handlers: ${summary.routeHandlers}`);
  lines.push(
    `Workflow families: ${summary.workflowFamilies} (directories incl. middlewares: ${summary.workflowCountReconciliation.workflowDirectoriesIncludingMiddleware})`,
  );
  lines.push(`Unmapped procedures: ${summary.unmapped.length}`);
  lines.push(`Special type counts: ${JSON.stringify(summary.specialTypeCounts)}`);
  return lines.join('\n');
}

function renderDocument({
  countsByGroup,
  procedures,
  proceduresJson,
  routeHandlers,
  routeHandlersJson,
  summary,
  topRouterKeysByGroup,
  template,
  workflows,
}) {
  const runOutput = formatRunOutput(summary, countsByGroup, procedures);
  const replacements = {
    '<!-- EMPTY_ROUTERS -->': renderEmptyRouters(topRouterKeysByGroup, procedures),
    '<!-- KEY_NUMBERS -->': renderKeyNumbers(summary, procedures),
    '<!-- OUTPUT_HASHES -->': renderOutputHashes(proceduresJson, routeHandlersJson),
    '<!-- OUTPUT_TYPE_STATS -->': renderOutputTypeStats(summary),
    '<!-- REPRO_OUTPUT -->': `\`\`\`text\n${runOutput}\n\`\`\``,
    '<!-- ROUTE_HANDLER_TABLE -->': renderRouteHandlerTable(routeHandlers),
    '<!-- SERVICE_RPC_LIST -->': renderServiceRpcList(procedures),
    '<!-- SPECIAL_TYPES_TABLE -->': renderSpecialTypesTable(summary),
    '<!-- STREAMING_PROCEDURES_TABLE -->': renderStreamingProceduresTable(procedures),
    '<!-- STREAMING_ROUTES_TABLE -->': renderStreamingRoutesTable(routeHandlers),
    '<!-- SUMMARY_TABLES -->': renderSummaryTables(summary),
    '<!-- WORKFLOW_TABLE -->': renderWorkflowTable(workflows),
  };
  let document = template;
  for (const [placeholder, value] of Object.entries(replacements)) {
    document = document.replaceAll(placeholder, value);
  }
  const leftover = document.match(/<!--\s+[A-Z0-9_]+\s+-->/g);
  if (leftover) throw new Error(`Unresolved document placeholders: ${leftover.join(', ')}`);
  return { document, runOutput };
}

async function formatContent(file, content, parser) {
  let prettier;
  try {
    prettier = require('prettier');
  } catch {
    throw new Error(
      'The inventory script requires the repository dependencies (prettier). Run `pnpm install` first.',
    );
  }
  const options = (await prettier.resolveConfig(file)) ?? {};
  return prettier.format(content, { ...options, parser });
}

function formatMarkdownWithRemark(content) {
  const remarkBin = path.join(REPO_ROOT, 'node_modules/.bin/remark');
  if (!fs.existsSync(remarkBin)) {
    throw new Error(
      'The inventory script requires the repository dependencies (remark-cli). Run `pnpm install` first.',
    );
  }
  const tempDir = fs.mkdtempSync(path.join(REPO_ROOT, '.native-inventory-'));
  const tempFile = path.join(tempDir, 'native-migration-contract-map.md');
  try {
    fs.writeFileSync(tempFile, content);
    execFileSync(remarkBin, ['--silent', '--silently-ignore', '--output', '--', tempFile], {
      cwd: REPO_ROOT,
      stdio: 'pipe',
    });
    return fs.readFileSync(tempFile, 'utf8');
  } catch (error) {
    const stderr = error.stderr?.toString?.().trim();
    throw new Error(`Remark formatting failed${stderr ? `: ${stderr}` : `: ${error.message}`}`, {
      cause: error,
    });
  } finally {
    fs.rmSync(tempDir, { force: true, recursive: true });
  }
}

function writeOrCheck(file, content, check) {
  const existing = fs.existsSync(file) ? fs.readFileSync(file, 'utf8') : null;
  if (check) {
    if (existing !== content) {
      throw new Error(
        `Generated output is out of date: ${toPosix(path.relative(REPO_ROOT, file))}`,
      );
    }
    return;
  }
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
}

async function main() {
  const check = process.argv.includes('--check');
  const resolver = createResolver(REPO_ROOT);
  const { countsByGroup, procedures, topRouterKeysByGroup } = buildProcedureEntries(resolver);
  validateProcedures(procedures);
  const routeHandlers = buildRouteHandlers(resolver);
  const { countReconciliation, workflows } = buildWorkflows();
  const summary = summarize({
    countReconciliation,
    countsByGroup,
    procedures,
    routeHandlers,
    topRouterKeysByGroup,
    workflows,
  });

  const assetsDir = path.join(REPO_ROOT, 'docs/development/native-migration-assets');
  const proceduresFile = path.join(assetsDir, 'contract-procedures.json');
  const routeHandlersFile = path.join(assetsDir, 'route-handlers.json');
  const docFile = path.join(REPO_ROOT, 'docs/development/native-migration-contract-map.md');
  const templateFile = path.join(__dirname, 'native-migration-contract-map.template.md');

  const proceduresJson = await formatContent(proceduresFile, JSON.stringify(procedures), 'json');
  const routeHandlersJson = await formatContent(
    routeHandlersFile,
    JSON.stringify({
      baselineCommit: BASELINE_COMMIT,
      countReconciliation,
      routeHandlers,
      summary,
      workflows,
    }),
    'json',
  );
  const { document, runOutput } = renderDocument({
    countsByGroup,
    procedures,
    proceduresJson,
    routeHandlers,
    routeHandlersJson,
    summary,
    template: fs.readFileSync(templateFile, 'utf8'),
    topRouterKeysByGroup,
    workflows,
  });
  const remarkDocument = formatMarkdownWithRemark(document);
  const formattedDocument = await formatContent(docFile, remarkDocument, 'markdown');

  writeOrCheck(proceduresFile, proceduresJson, check);
  writeOrCheck(routeHandlersFile, routeHandlersJson, check);
  writeOrCheck(docFile, formattedDocument, check);

  console.log(runOutput);
  if (check) console.log('\nGenerated assets match the committed outputs.');
}

main().catch((error) => {
  console.error(`Inventory failed: ${error.message}`);
  process.exit(1);
});
