#!/usr/bin/env node
/*
 * count_trpc.cjs — reproducible tRPC procedure inventory for baseline 5270b46b30a.
 *
 * Method:
 *  1. Start at the four root routers: routers/{lambda,async,mobile,tools}/index.ts.
 *  2. Recursively resolve local/alias imports restricted to modules under
 *     apps/server/src/routers/ and packages/business-server/src/.
 *     Alias mapping mirrors tsconfig.json: "@/..." -> apps/server/src/...,
 *     "@/business/server/*" -> packages/business-server/src/* (fallback apps/server/src/business/server/*).
 *  3. Parse reachable .ts files with the TypeScript compiler API and count
 *     PropertyAssignment nodes inside ObjectLiteralExpressions whose initializer
 *     ends in .query(...) / .mutation(...) / .subscription(...).
 *  4. Add 3 loose exported procedure variables reused as router properties.
 *     (These are variable initializers, not object-literal property assignments.)
 *  5. Unique procedures are partitioned into lambda (incl. business-server lambda routers),
 *     async, tools, and "mobile-new" (mobile reachable minus any of lambda/async/tools).
 *     Mobile reuses lambda routers; `mobileExposedIncludingReused` reports the total
 *     exposed through the mobile root separately.
 *
 * Requires the `typescript` package. Resolution order: require('typescript'),
 * $TS_MODULE, ../lobehub/node_modules/typescript (sibling main checkout).
 * Usage: node count_trpc.cjs [repoRoot]
 */
const fs = require('fs');
const path = require('path');

const ROOT = path.resolve(process.argv[2] || path.resolve(__dirname, '../../../..'));

function loadTypeScript() {
  const candidates = [
    'typescript',
    process.env.TS_MODULE,
    path.resolve(ROOT, '../lobehub/node_modules/typescript'),
    path.resolve(ROOT, 'node_modules/typescript'),
  ].filter(Boolean);
  for (const c of candidates) {
    try {
      return require(c);
    } catch {}
  }
  throw new Error('typescript module not found; set TS_MODULE to a typescript install');
}
const ts = loadTypeScript();

const ROUTER_DIRS = ['/routers/', '/business-server/src/'];
const ROOTS = {
  lambda: path.join(ROOT, 'apps/server/src/routers/lambda/index.ts'),
  async: path.join(ROOT, 'apps/server/src/routers/async/index.ts'),
  mobile: path.join(ROOT, 'apps/server/src/routers/mobile/index.ts'),
  tools: path.join(ROOT, 'apps/server/src/routers/tools/index.ts'),
};

function resolveImport(spec, fromFile) {
  let cands = [];
  if (spec.startsWith('@/business/server/')) {
    const rest = spec.slice('@/business/server/'.length);
    cands = [
      path.join(ROOT, 'packages/business-server/src', rest),
      path.join(ROOT, 'apps/server/src/business/server', rest),
    ];
  } else if (spec.startsWith('@/')) {
    cands = [
      path.join(ROOT, 'apps/server/src', spec.slice(2)),
      path.join(ROOT, 'packages/business-server/src', spec.slice(2)),
    ];
  } else if (spec.startsWith('@lobechat/')) {
    const parts = spec.split('/');
    const pkg = parts[1];
    const rest = parts.slice(2).join('/');
    cands = [path.join(ROOT, 'packages', pkg, 'src', rest)];
  } else if (spec.startsWith('.')) {
    cands = [path.resolve(path.dirname(fromFile), spec)];
  } else {
    return null;
  }
  for (const c of cands) {
    for (const candidate of [c, c + '.ts', c + '.tsx', path.join(c, 'index.ts')]) {
      if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) return candidate;
    }
  }
  return null;
}

function importSpecs(file) {
  const s = fs.readFileSync(file, 'utf8');
  const out = [];
  const re = /(?:import|export)\s+[^;]*?from\s+['"]([^'"]+)['"]|import\s*\(\s*['"]([^'"]+)['"]/gs;
  let m;
  while ((m = re.exec(s))) out.push(m[1] || m[2]);
  return out;
}

function reachable(start) {
  const seen = new Set();
  const stack = [start];
  while (stack.length) {
    const f = stack.pop();
    if (seen.has(f) || !fs.existsSync(f)) continue;
    seen.add(f);
    for (const spec of importSpecs(f)) {
      const p = resolveImport(spec, f);
      if (!p || seen.has(p)) continue;
      if (ROUTER_DIRS.some((d) => p.includes(d))) stack.push(p);
    }
  }
  return seen;
}

function isProcProperty(node) {
  // node: PropertyAssignment whose initializer is CallExpression .query/.mutation/.subscription
  let n = node.initializer;
  while (n && (ts.isNonNullExpression(n) || ts.isParenthesizedExpression(n) || ts.isAsExpression(n))) n = n.expression;
  if (!n || !ts.isCallExpression(n)) return null;
  const c = n.expression;
  if (ts.isPropertyAccessExpression(c) && ['query', 'mutation', 'subscription'].includes(c.name.text)) {
    return c.name.text;
  }
  return null;
}

function collectProcedures(files) {
  const rows = [];
  for (const file of files) {
    const sf = ts.createSourceFile(file, fs.readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
    const visit = (node) => {
      if (ts.isPropertyAssignment(node) && node.parent && ts.isObjectLiteralExpression(node.parent)) {
        const kind = isProcProperty(node);
        if (kind) {
          const { line } = sf.getLineAndCharacterOfPosition(node.name.getStart(sf));
          rows.push({
            file: path.relative(ROOT, file),
            line: line + 1,
            key: ts.isIdentifier(node.name) || ts.isStringLiteral(node.name) ? node.name.text : node.name.getText(sf),
            kind,
          });
        }
      }
      ts.forEachChild(node, node => visit(node));
    };
    visit(sf);
  }
  return rows;
}

const TS_FILE = (p) => p.endsWith('.ts') && !p.endsWith('.test.ts') && !p.endsWith('.spec.ts') && !p.endsWith('.d.ts');

const reachSets = {};
for (const [g, start] of Object.entries(ROOTS)) {
  reachSets[g] = new Set([...reachable(start)].filter(TS_FILE));
}

const rowsByGroup = {};
for (const g of Object.keys(ROOTS)) rowsByGroup[g] = collectProcedures([...reachSets[g]].sort());

const LOOSE = [
  { file: 'apps/server/src/routers/lambda/agentEval/datasetPackages.ts', line: 82, key: 'importDatasetPackage', kind: 'mutation', exposedAt: 'apps/server/src/routers/lambda/agentEval/datasets.ts:56', note: 'loose exported procedure variable importDatasetPackageProcedure' },
  { file: 'apps/server/src/routers/lambda/sandboxStorage/legacyEnvironment.ts', line: 27, key: 'createEnvironment', kind: 'mutation', exposedAt: 'apps/server/src/routers/lambda/sandboxStorage/legacyEnvironment.ts:122', note: 'loose procedure variable legacyCreateEnvironment' },
  { file: 'apps/server/src/routers/lambda/sandboxStorage/legacyEnvironment.ts', line: 81, key: 'removeEnvironment', kind: 'mutation', exposedAt: 'apps/server/src/routers/lambda/sandboxStorage/legacyEnvironment.ts:123', note: 'loose procedure variable legacyRemoveEnvironment' },
];
for (const l of LOOSE) rowsByGroup.lambda.push(l);

const id = (r) => `${r.file}:${r.line}:${r.key}:${r.kind}`;
const sets = {};
for (const g of Object.keys(rowsByGroup)) sets[g] = new Set(rowsByGroup[g].map(id));
const lambdaSet = sets.lambda;
const otherSet = new Set([...sets.async, ...sets.tools]);
const mobileNew = rowsByGroup.mobile.filter((r) => !lambdaSet.has(id(r)) && !otherSet.has(id(r)));

// exact lambda may contain duplicate? verify unique
const uniq = (rows) => new Set(rows.map(id)).size;
const groupCounts = {
  lambda: lambdaSet.size,
  async: sets.async.size,
  mobileNew: new Set(mobileNew.map(id)).size,
  tools: sets.tools.size,
  uniqueTotal: new Set([...rowsByGroup.lambda, ...rowsByGroup.async, ...rowsByGroup.tools, ...mobileNew].map(id)).size,
  mobileExposedIncludingReused: sets.mobile.size,
  deadUnreachableExcluded: {
    'apps/server/src/routers/lambda/_template.ts': 5,
    'apps/server/src/routers/lambda/taskTemplate.ts': 3,
  },
};

function routerKeys(file) {
  const s = fs.readFileSync(file, 'utf8');
  const m = s.match(/=\s*router\(\{([\s\S]*?)\n\}\);/);
  if (!m) return [];
  return [...m[1].matchAll(/^  ([A-Za-z_][A-Za-z0-9_]*):/gm)].map((x) => x[1]);
}
const rootKeys = {};
for (const [g, start] of Object.entries(ROOTS)) rootKeys[g] = routerKeys(start);

const result = {
  repoRoot: ROOT,
  groupCounts,
  mobileNewProcedures: mobileNew,
  looseProcedures: LOOSE,
  rootRouterKeyCounts: Object.fromEntries(Object.entries(rootKeys).map(([k, v]) => [k, { count: v.length, keys: v }])),
  duplicatesInLambda: rowsByGroup.lambda.length - uniq(rowsByGroup.lambda),
  filesScanned: Object.fromEntries(Object.entries(reachSets).map(([g, s]) => [g, s.size])),
};
console.log(JSON.stringify(result, null, 1));
