#!/usr/bin/env python3
"""
verify_baseline.py — reproducible metrics for baseline commit 5270b46b30a.

Usage:
  python3 docs/development/native-migration-assets/scripts/verify_baseline.py \
      [--root <repo>] [--spec <native-backend-migration-spec.md>]

Prints a JSON summary. Large inventories live next to this script's parent
directory (*.json). No source files are modified.
"""
import argparse, collections, json, os, re, sys

p = argparse.ArgumentParser()
p.add_argument('--root', default=os.path.normpath(os.path.join(os.path.dirname(__file__), '../../../..')))
p.add_argument('--spec', default=None)
a = p.parse_args()
ROOT = os.path.abspath(a.root)

def read(rel):
    return open(os.path.join(ROOT, rel), encoding='utf-8').read()

def lines_of(files):
    n = 0
    for f in files:
        n += open(f, 'rb').read().count(b'\n')
    return n

def walk(root, skip_dirs=()):
    root = os.path.join(ROOT, root)
    out = []
    for dp, dn, fn in os.walk(root):
        dn[:] = [d for d in dn if d not in skip_dirs]
        for f in fn:
            out.append(os.path.join(dp, f))
    return out

out = {}

# 1. apps/server/src
files = walk('apps/server/src')
sel = [f for f in files if f.endswith(('.ts', '.tsx', '.mts')) and '.test.' not in f and '.spec.' not in f]
out['apps_server_src'] = {
    'totalFiles': len(files),
    'tsFamilyNonTestFiles': len(sel),
    'tsFamilyNonTestLines': lines_of(sel),
    'allTsLinesInclTests': lines_of([f for f in files if f.endswith('.ts')]),
    'rule': "*.ts/*.tsx/*.mts, exclude path containing '.test.' or '.spec.'; newline count",
}

# 2. packages
sel = [f for f in walk('packages', ('node_modules',)) if f.endswith(('.ts', '.tsx', '.mts')) and '.test.' not in f and '.spec.' not in f]
top = [d for d in os.listdir(os.path.join(ROOT, 'packages')) if os.path.isdir(os.path.join(ROOT, 'packages', d))]
biz = [d for d in os.listdir(os.path.join(ROOT, 'packages/business')) if os.path.isdir(os.path.join(ROOT, 'packages/business', d))]
pkgjson = []
for dp, dn, fn in os.walk(os.path.join(ROOT, 'packages')):
    dn[:] = [d for d in dn if d != 'node_modules']
    if 'package.json' in fn:
        pkgjson.append(os.path.join(dp, 'package.json'))
out['packages'] = {
    'topLevelDirs': len(top),
    'businessSubDirs': len(biz),
    'topPlusBusinessDirs': len(top) + len(biz),
    'packageJsonTotal': len(pkgjson),
    'packageJsonExclTestFixtures': len([x for x in pkgjson if '/test/fixtures/' not in x]),
    'tsFamilyNonTestFiles': len(sel),
    'tsFamilyNonTestLines': lines_of(sel),
    'rule': "packages/**; *.ts/*.tsx/*.mts excluding '.test.'/'.spec.'; node_modules excluded",
}

# 3. database schemas / tables / soft delete
dbroot = 'packages/database/src/schemas'
idx = read(dbroot + '/index.ts')
exports = re.findall(r"export \* from '\./([^']+)';", idx)
tpat = re.compile(r"(pgTable|hardySchema\.table)\s*\(\s*[`'\"]([A-Za-z0-9_]+)[`'\"]")
tables = []
for f in sorted(walk(dbroot, ('__tests__',))):
    if not f.endswith('.ts'):
        continue
    s = open(f).read()
    ms = list(tpat.finditer(s))
    for i, m in enumerate(ms):
        body = s[m.end():(ms[i+1].start() if i + 1 < len(ms) else len(s))]
        rel = os.path.relpath(f, os.path.join(ROOT, dbroot))
        tables.append({
            'name': m.group(2),
            'schema': 'hardy' if m.group(1) == 'hardySchema.table' else 'public',
            'module': rel.split('/')[0] if '/' in rel else rel[:-3],
            'file': 'packages/database/src/schemas/' + rel,
            'line': s.count('\n', 0, m.start()) + 1,
            'softDeleteColumns': 'softDeleteColumns()' in body,
            'deletedAt': bool(re.search(r'deletedAt\s*:', body)),
            'trashAware': False,
        })
wsrc = read('packages/database/src/utils/workspace.ts')
tm = re.search(r'TRASH_AWARE_TABLES: ReadonlySet<string> = new Set\(\[(.*?)\]\)', wsrc, re.S)
trash = re.findall(r"'([^']+)'", tm.group(1))
for t in tables:
    t['trashAware'] = t['name'] in trash
out['database'] = {
    'indexExportModules': len(exports),
    'indexExportNames': exports,
    'tableBearingFiles': len(set(t['file'] for t in tables)),
    'publicPgTable': sum(1 for t in tables if t['schema'] == 'public'),
    'hardySchemaTables': sum(1 for t in tables if t['schema'] == 'hardy'),
    'totalTables': len(tables),
    'uniqueTableNames': len(set(t['name'] for t in tables)),
    'trashAwareTableCount': len(trash),
    'trashAwareTables': trash,
    'softDeleteColumnsTables': sum(1 for t in tables if t['softDeleteColumns']),
    'deletedAtTables': sorted(t['name'] for t in tables if t['deletedAt']),
}

# 5 & 6. route handlers + workflows
routes = sorted(os.path.relpath(f, ROOT) for f in walk('apps/server/src/routeHandlers') if f.endswith('/route.ts'))
wfroot = 'apps/server/src/router-hono/workflows'
wfdirs = sorted(d for d in os.listdir(os.path.join(ROOT, wfroot)) if os.path.isdir(os.path.join(ROOT, wfroot, d)))
wfidx = read(wfroot + '/index.ts')
mounted = re.findall(r"app\.route\('([^']+)',\s*(\w+)", wfidx)
out['routeHandlers'] = {'routeTsCount': len(routes), 'files': routes}
out['workflows'] = {
    'dirsIncludingMiddlewares': len(wfdirs),
    'dirs': wfdirs,
    'workflowDirs': [d for d in wfdirs if d != 'middlewares'],
    'workflowDirCount': len([d for d in wfdirs if d != 'middlewares']),
    'mountedRouteCount': len(mounted),
    'mountedRoutes': [{'mount': x, 'handler': y} for x, y in mounted],
}

# 7. model providers
prov = 'packages/model-runtime/src/providers'
pdirs = sorted(d for d in os.listdir(os.path.join(ROOT, prov)) if os.path.isdir(os.path.join(ROOT, prov, d)))
rm = read('packages/model-runtime/src/runtimeMap.ts')
mm = re.search(r'export const providerRuntimeMap = \{(.*?)\n\};', rm, re.S)
runtime_keys = re.findall(r'^\s{2}(\w+):', mm.group(1), re.M)
prov_files_all = [f for f in walk(prov) if f.endswith('.ts')]
prov_files_nt = [f for f in prov_files_all if '.test.' not in f and '.spec.' not in f]
out['modelRuntime'] = {
    'providerDirs': len(pdirs),
    'containsUtilsDir': 'utils' in pdirs,
    'providerDirsExcludingUtils': len([d for d in pdirs if d != 'utils']),
    'providerRuntimeMapKeys': len(runtime_keys),
    'providersDirTsLinesAll': lines_of(prov_files_all),
    'providersDirTsLinesNonTest': lines_of(prov_files_nt),
    'packageSrcTsLinesNonTest': lines_of([f for f in walk('packages/model-runtime/src') if f.endswith(('.ts', '.tsx')) and '.test.' not in f and '.spec.' not in f]),
}

# 8 & 9. builtin-tool packages, chat adapters, bot platforms
bt = sorted(d[len('builtin-tool-'):] for d in os.listdir(os.path.join(ROOT, 'packages')) if d.startswith('builtin-tool-'))
chat = sorted(d for d in os.listdir(os.path.join(ROOT, 'packages')) if d.startswith('chat-adapter-'))
pkg = json.load(open(os.path.join(ROOT, 'package.json')))
chat_deps = sorted(k for k in pkg.get('dependencies', {}) if k.startswith('@chat-adapter/'))
botp = 'apps/server/src/services/bot/platforms'
bot_dirs = sorted(d for d in os.listdir(os.path.join(ROOT, botp)) if os.path.isdir(os.path.join(ROOT, botp, d)) and d != '__tests__')
out['packagesCounts'] = {
    'builtinToolPackages': len(bt), 'builtinToolList': bt,
    'chatAdapterLocalPackages': len(chat), 'chatAdapterList': chat,
    'chatAdapterExternalDeps': chat_deps,
    'botPlatformDirs': len(bot_dirs), 'botPlatformList': bot_dirs,
    'namedImPlatformsExcludingWebhook': len([d for d in bot_dirs if d != 'webhook']),
}

# 10. redis
rsrc = read('apps/server/src/services/redis/index.ts')
rm = re.search(r'export const redisService = \{(.*?)\};', rsrc, re.S)
rkeys = re.findall(r'^\s{2}([A-Za-z0-9_]+),', rm.group(1), re.M)
imports = re.findall(r"import \{ ([^}]+) \} from '\./([^']+)';", rsrc)
rfiles = sorted(f for f in os.listdir(os.path.join(ROOT, 'apps/server/src/services/redis')) if f.endswith('.ts') and '.test.' not in f and f != 'index.ts')
out['redis'] = {
    'serviceKeyCount': len(rkeys), 'serviceKeys': rkeys,
    'importStatementCount': len(imports),
    'moduleFilesExcludingIndexAndTests': len(rfiles),
}

# 11. frontend src/services
sroot = os.path.join(ROOT, 'src/services')
sfiles = []
for dp, dn, fn in os.walk(sroot):
    for f in fn:
        sfiles.append(os.path.join(dp, f))
def is_test(p):
    return '.test.' in p or '.spec.' in p or '__tests__' in p or '__mocks__' in p
tsf = [f for f in sfiles if f.endswith(('.ts', '.tsx'))]
ntf = [f for f in tsf if not is_test(f)]
callpat = re.compile(r'\b(lambdaClient|asyncClient|toolsClient|mobileClient|trpcClient)\.[A-Za-z0-9_]+')
calls_nt = sum(len(callpat.findall(open(f, errors='ignore').read())) for f in ntf)
calls_all = sum(len(callpat.findall(open(f, errors='ignore').read())) for f in tsf)
out['frontendServices'] = {
    'allFiles': len(sfiles), 'tsFiles': sum(1 for f in sfiles if f.endswith('.ts')),
    'tsxFiles': sum(1 for f in sfiles if f.endswith('.tsx')),
    'allTsTsxFiles': len(tsf), 'nonTestTsTsxFiles': len(ntf),
    'filesWithClientCallNonTest': sum(1 for f in ntf if callpat.search(open(f, errors='ignore').read())),
    'clientCallSitesNonTest': calls_nt, 'clientCallSitesIncludingTests': calls_all,
    'rule': "call sites = regex \\b(lambdaClient|asyncClient|toolsClient|mobileClient|trpcClient)\\.[A-Za-z0-9_]+",
}

# 12 + ID prefixes static checks
idg = read('packages/database/src/utils/idGenerator.ts')
pref_block = re.search(r'const prefixes = \{(.*?)\} as const;', idg, re.S).group(1)
pref_entries = re.findall(r"^\s+(\w+): '(\w+)',", pref_block, re.M)
spec_pref = ['agt', 'tpc', 'msg', 'ssn', 'sg', 'thd', 'file', 'docs', 'kb', 'ws', 'prj', 'task', 'goal', 'wk', 'skl', 'mem', 'gen', 'gb', 'gt', 'chn', 'cht', 'cg', 'user', 'art', 'cron']
pref_lines = {}
for i, line in enumerate(idg.splitlines(), 1):
    m = re.match(r"\s+(\w+): '(\w+)',", line)
    if m and m.group(2) in spec_pref:
        pref_lines[m.group(2)] = {'namespace': m.group(1), 'line': i}
out['idPrefixes'] = {
    'prefixEntryCount': len(pref_entries),
    'specPrefixCount': len(spec_pref),
    'specPrefixesPresent': all(x in pref_lines for x in spec_pref),
    'specPrefixLines': pref_lines,
    'alphabetLength': len(re.search(r"customAlphabet\('([^']+)'", idg).group(1)),
}

# 14. relative links in spec
if a.spec and os.path.isfile(a.spec):
    s = open(a.spec).read()
    links = re.findall(r'\[([^\]]+)\]\(([^)]+)\)', s)
    res = []
    for text, target in links:
        if target.startswith(('http', '#')):
            continue
        full = os.path.normpath(os.path.join(ROOT, 'docs/development', target))
        res.append({'target': target, 'resolvedAgainstBaselineDocs': os.path.relpath(full, ROOT), 'existsInBaseline': os.path.exists(full)})
    out['specRelativeLinks'] = res

print(json.dumps(out, ensure_ascii=False, indent=1))
