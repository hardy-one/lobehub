import fs from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';

const require = createRequire(import.meta.url);
let ts;
try {
  ts = require('typescript');
} catch {
  throw new Error(
    'The inventory script requires the repository dependencies (typescript). Run `pnpm install` first.',
  );
}

const HTTP_METHODS = new Set(['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS', 'HEAD']);
const PROCEDURE_KINDS = new Set(['query', 'mutation', 'subscription']);
const ROUTER_FACTORIES = new Set(['router', 'asyncRouter']);
const MERGE_FACTORIES = new Set(['mergeRouters']);

function unwrap(node) {
  let current = node;
  while (
    current &&
    (ts.isParenthesizedExpression(current) ||
      ts.isAsExpression(current) ||
      ts.isSatisfiesExpression(current) ||
      ts.isNonNullExpression(current) ||
      ts.isTypeAssertionExpression(current))
  ) {
    current = current.expression;
  }
  return current;
}

function pickName(name) {
  if (ts.isIdentifier(name) || ts.isStringLiteral(name) || ts.isNumericLiteral(name)) {
    return name.text;
  }
  return null;
}

function hasModifier(node, kind) {
  return Boolean(node.modifiers?.some((modifier) => modifier.kind === kind));
}

function isTypeOnlySpecifier(node) {
  return Boolean(node.isTypeOnly);
}

function compactText(text, max = 160) {
  const normalized = text.replaceAll(/\s+/g, ' ').trim();
  if (normalized.length <= max) return normalized;
  return `${normalized.slice(0, Math.max(0, max - 1))}…`;
}

function isOptionalSchemaNode(node) {
  const expression = unwrap(node);
  if (!ts.isCallExpression(expression)) return false;
  if (!ts.isPropertyAccessExpression(expression.expression)) return false;
  const method = expression.expression.name.text;
  return ['default', 'nullish', 'optional'].includes(method);
}

function arrayLiteralStrings(node) {
  if (!node || !ts.isArrayLiteralExpression(node)) return null;
  const values = [];
  for (const element of node.elements) {
    if (ts.isStringLiteral(element) || ts.isNoSubstitutionTemplateLiteral(element)) {
      values.push(element.text);
    } else {
      return null;
    }
  }
  return values;
}

export function createResolver(repoRoot) {
  if (!fs.existsSync(path.join(repoRoot, 'node_modules'))) {
    throw new Error(
      'Dependencies are not installed for this checkout (node_modules missing). Run `pnpm install` or link an installed node_modules before running the inventory.',
    );
  }
  const configPath = path.join(repoRoot, 'tsconfig.json');
  const configFile = ts.readConfigFile(configPath, ts.sys.readFile);
  if (configFile.error) {
    throw new Error(
      `Unable to read tsconfig.json: ${ts.flattenDiagnosticMessageText(configFile.error.messageText, '\n')}`,
    );
  }
  const parsedConfig = ts.parseJsonConfigFileContent(configFile.config, ts.sys, repoRoot);
  const compilerOptions = parsedConfig.options;

  const sourceFileCache = new Map();
  const moduleInfoCache = new Map();
  const moduleResolutionCache = new Map();

  function posix(file) {
    return file.split(path.sep).join('/');
  }

  function relativeFile(file) {
    return posix(path.relative(repoRoot, file));
  }

  function lineOf(file, node) {
    return sourceFile(file).getLineAndCharacterOfPosition(node.getStart(sourceFile(file))).line + 1;
  }

  function nodeKey(file, node) {
    return `${file}#${node.pos}:${node.end}`;
  }

  function sourceFile(file) {
    let sf = sourceFileCache.get(file);
    if (!sf) {
      const text = ts.sys.readFile(file);
      if (text == null) throw new Error(`Unable to read source file: ${relativeFile(file)}`);
      sf = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
      sourceFileCache.set(file, sf);
    }
    return sf;
  }

  function resolveModule(fromFile, specifier) {
    const cacheKey = `${fromFile}::${specifier}`;
    if (moduleResolutionCache.has(cacheKey)) return moduleResolutionCache.get(cacheKey);
    const resolution = ts.resolveModuleName(specifier, fromFile, compilerOptions, ts.sys);
    const resolved = resolution.resolvedModule?.resolvedFileName;
    const result = resolved && ts.sys.fileExists(resolved) ? path.normalize(resolved) : null;
    moduleResolutionCache.set(cacheKey, result);
    return result;
  }

  function getModuleInfo(file) {
    const cached = moduleInfoCache.get(file);
    if (cached) return cached;

    const sf = sourceFile(file);
    const info = {
      file,
      sf,
      exports: new Map(),
      imports: new Map(),
      locals: new Map(),
      wildcardExports: [],
    };

    const setLocal = (name, entry) => {
      if (name && !info.locals.has(name)) info.locals.set(name, entry);
    };

    for (const statement of sf.statements) {
      if (ts.isImportDeclaration(statement) && ts.isStringLiteral(statement.moduleSpecifier)) {
        const source = statement.moduleSpecifier.text;
        const clause = statement.importClause;
        if (!clause) continue;
        if (clause.name) {
          info.imports.set(clause.name.text, { kind: 'named', source, importedName: 'default' });
        }
        const bindings = clause.namedBindings;
        if (bindings && ts.isNamespaceImport(bindings)) {
          info.imports.set(bindings.name.text, { kind: 'namespace', source });
        } else if (bindings && ts.isNamedImports(bindings)) {
          for (const element of bindings.elements) {
            if (clause.isTypeOnly || element.isTypeOnly) continue;
            const localName = element.name.text;
            const importedName = element.propertyName
              ? element.propertyName.text
              : element.name.text;
            info.imports.set(localName, { kind: 'named', source, importedName });
          }
        }
        continue;
      }

      if (ts.isExportDeclaration(statement) && !statement.isTypeOnly) {
        const source =
          statement.moduleSpecifier && ts.isStringLiteral(statement.moduleSpecifier)
            ? statement.moduleSpecifier.text
            : null;
        if (statement.exportClause) {
          if (ts.isNamedExports(statement.exportClause)) {
            for (const element of statement.exportClause.elements) {
              if (isTypeOnlySpecifier(element)) continue;
              const exportedName = element.name.text;
              const importedName = element.propertyName
                ? element.propertyName.text
                : element.name.text;
              if (source) {
                info.exports.set(exportedName, {
                  kind: 'reexport',
                  importedName,
                  source,
                });
              } else {
                info.exports.set(exportedName, { kind: 'local', localName: importedName });
              }
            }
          } else if (ts.isNamespaceExport(statement.exportClause) && source) {
            info.exports.set(statement.exportClause.name.text, {
              kind: 'namespace-reexport',
              source,
            });
          }
        } else if (source) {
          info.wildcardExports.push({ source });
        }
        continue;
      }

      if (ts.isExportAssignment(statement)) {
        if (!statement.isExportEquals) {
          info.exports.set('default', {
            kind: 'expression',
            expr: statement.expression,
          });
        }
        continue;
      }

      if (ts.isVariableStatement(statement)) {
        const exported = hasModifier(statement, ts.SyntaxKind.ExportKeyword);
        for (const declaration of statement.declarationList.declarations) {
          if (!ts.isIdentifier(declaration.name)) continue;
          const name = declaration.name.text;
          setLocal(name, { file, kind: 'variable', node: declaration });
          if (exported) info.exports.set(name, { kind: 'local', localName: name });
        }
        continue;
      }

      if (ts.isFunctionDeclaration(statement)) {
        const name = statement.name?.text;
        if (!name) continue;
        setLocal(name, { file, kind: 'function', node: statement });
        if (hasModifier(statement, ts.SyntaxKind.ExportKeyword)) {
          info.exports.set(name, { kind: 'local', localName: name });
        }
        if (hasModifier(statement, ts.SyntaxKind.DefaultKeyword)) {
          info.exports.set('default', { file, kind: 'function', node: statement });
        }
      }
    }

    const visitNested = (node) => {
      if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name)) {
        setLocal(node.name.text, { file, kind: 'variable', node });
      } else if (ts.isFunctionDeclaration(node) && node.name) {
        setLocal(node.name.text, { file, kind: 'function', node });
      }
      ts.forEachChild(node, visitNested);
    };
    ts.forEachChild(sf, visitNested);

    moduleInfoCache.set(file, info);
    return info;
  }

  function resolveExport(file, exportName, seen = new Set()) {
    const key = `${file}#${exportName}`;
    if (seen.has(key)) return null;
    seen.add(key);

    const info = getModuleInfo(file);
    const exported = info.exports.get(exportName);
    if (exported) {
      if (exported.kind === 'local') return resolveLocal(file, exported.localName, seen);
      if (exported.kind === 'reexport') {
        const target = resolveModule(file, exported.source);
        return target ? resolveExport(target, exported.importedName, seen) : null;
      }
      if (exported.kind === 'namespace-reexport') {
        const target = resolveModule(file, exported.source);
        return target ? { file: target, kind: 'namespace' } : null;
      }
      if (exported.kind === 'expression') {
        return { file, kind: 'expression', node: exported.expr };
      }
      if (exported.kind === 'function') {
        return { file, kind: 'function', node: exported.node };
      }
    }

    for (const wildcard of info.wildcardExports) {
      const target = resolveModule(file, wildcard.source);
      if (!target) continue;
      const resolved = resolveExport(target, exportName, seen);
      if (resolved) return resolved;
    }

    return null;
  }

  function resolveLocal(file, name, seen = new Set()) {
    const info = getModuleInfo(file);
    const local = info.locals.get(name);
    if (local) {
      if (local.kind === 'function') {
        return { file: local.file, kind: 'function', node: local.node };
      }
      const declaration = local.node;
      if (declaration.initializer) {
        return { file: local.file, kind: 'expression', node: declaration.initializer };
      }
      return null;
    }

    const imported = info.imports.get(name);
    if (!imported) return null;
    const target = resolveModule(file, imported.source);
    if (!target) return null;
    if (imported.kind === 'namespace') return { file: target, kind: 'namespace' };
    return resolveExport(target, imported.importedName, seen);
  }

  function findObjectProperty(file, objectExpression, propertyName, seen = new Set()) {
    const expression = unwrap(objectExpression);
    if (ts.isIdentifier(expression) || ts.isPropertyAccessExpression(expression)) {
      const resolved = resolveIdentifierOrProperty(file, expression, seen);
      if (!resolved || resolved.kind !== 'expression') return null;
      return findObjectProperty(resolved.file, resolved.node, propertyName, seen);
    }
    if (!ts.isObjectLiteralExpression(expression)) return null;

    let found = null;
    for (const property of expression.properties) {
      if (ts.isSpreadAssignment(property)) {
        const spreadResolved = resolveObjectExpressions(file, property.expression, seen);
        for (const spread of spreadResolved) {
          const value = findObjectProperty(spread.file, spread.node, propertyName, seen);
          if (value) found = value;
        }
      } else if (ts.isPropertyAssignment(property) || ts.isShorthandPropertyAssignment(property)) {
        const key = pickName(property.name);
        if (key === propertyName) {
          found = ts.isPropertyAssignment(property)
            ? { file, kind: 'expression', node: property.initializer }
            : { file, kind: 'expression', node: property.name };
        }
      }
    }
    return found;
  }

  function resolveIdentifierOrProperty(file, node, seen = new Set()) {
    const expression = unwrap(node);
    if (ts.isIdentifier(expression)) {
      return resolveLocal(file, expression.text, seen);
    }
    if (ts.isPropertyAccessExpression(expression)) {
      const left = resolveIdentifierOrProperty(file, expression.expression, seen);
      if (!left) return null;
      if (left.kind === 'namespace') {
        return resolveExport(left.file, expression.name.text, seen);
      }
      if (left.kind === 'expression') {
        return findObjectProperty(left.file, left.node, expression.name.text, seen);
      }
      return null;
    }
    return null;
  }

  function getCalleeInfo(callExpression) {
    const callee = callExpression.expression;
    if (ts.isIdentifier(callee)) {
      return { isPropertyAccess: false, name: callee.text, objectName: null };
    }
    if (ts.isPropertyAccessExpression(callee)) {
      const objectName = ts.isIdentifier(callee.expression) ? callee.expression.text : null;
      return { isPropertyAccess: true, name: callee.name.text, objectName };
    }
    return null;
  }

  function isRouterFactoryCall(callExpression) {
    const callee = getCalleeInfo(callExpression);
    if (!callee) return false;
    if (!callee.isPropertyAccess) return ROUTER_FACTORIES.has(callee.name);
    return callee.name === 'router' && ['trpc', 'asyncTrpc'].includes(callee.objectName);
  }

  function isMergeRoutersCall(callExpression) {
    const callee = getCalleeInfo(callExpression);
    if (!callee) return false;
    if (!callee.isPropertyAccess) return MERGE_FACTORIES.has(callee.name);
    return callee.name === 'mergeRouters' && ['trpc', 'asyncTrpc'].includes(callee.objectName);
  }

  function isTerminalProcedureCall(callExpression) {
    const callee = getCalleeInfo(callExpression);
    return Boolean(callee && callee.isPropertyAccess && PROCEDURE_KINDS.has(callee.name));
  }

  function getFunctionNode(file, expression, seen = new Set()) {
    const value = unwrap(expression);
    if (
      ts.isArrowFunction(value) ||
      ts.isFunctionExpression(value) ||
      ts.isFunctionDeclaration(value)
    ) {
      return { file, node: value };
    }
    if (ts.isIdentifier(value) || ts.isPropertyAccessExpression(value)) {
      const resolved = resolveIdentifierOrProperty(file, value, seen);
      if (!resolved) return null;
      if (resolved.kind === 'function') return { file: resolved.file, node: resolved.node };
      if (resolved.kind === 'expression') {
        const inner = unwrap(resolved.node);
        if (ts.isArrowFunction(inner) || ts.isFunctionExpression(inner)) {
          return { file: resolved.file, node: inner };
        }
      }
    }
    return null;
  }

  function resolveCallable(file, calleeExpression, seen = new Set()) {
    return getFunctionNode(file, calleeExpression, seen);
  }

  function getReturnExpressions(file, functionNode) {
    const fn = unwrap(functionNode);
    if (ts.isArrowFunction(fn) && !ts.isBlock(fn.body)) {
      return [{ file, node: fn.body }];
    }
    const results = [];
    const visit = (node) => {
      if (
        node !== fn &&
        (ts.isFunctionDeclaration(node) ||
          ts.isFunctionExpression(node) ||
          ts.isArrowFunction(node) ||
          ts.isMethodDeclaration(node))
      ) {
        return;
      }
      if (ts.isReturnStatement(node) && node.expression) {
        results.push({ file, node: node.expression });
      }
      ts.forEachChild(node, visit);
    };
    if (fn.body) visit(fn.body);
    return results;
  }

  function resolveObjectExpressions(file, expression, seen = new Set()) {
    const value = unwrap(expression);
    if (ts.isObjectLiteralExpression(value)) {
      return [{ file, node: value }];
    }
    if (ts.isIdentifier(value) || ts.isPropertyAccessExpression(value)) {
      const key = nodeKey(file, value);
      if (seen.has(key)) return [];
      seen.add(key);
      const resolved = resolveIdentifierOrProperty(file, value, new Set());
      if (!resolved) return [];
      if (resolved.kind === 'expression')
        return resolveObjectExpressions(resolved.file, resolved.node, seen);
      return [];
    }
    if (ts.isCallExpression(value)) {
      if (isRouterFactoryCall(value) || isMergeRoutersCall(value)) return [];
      const fn = resolveCallable(file, value.expression);
      if (!fn) return [];
      return getReturnExpressions(fn.file, fn.node).flatMap((ret) =>
        resolveObjectExpressions(ret.file, ret.node, new Set(seen)),
      );
    }
    return [];
  }

  function getObjectEntries(file, objectExpression, stack = new Set()) {
    const entries = new Map();
    for (const property of objectExpression.properties) {
      if (ts.isSpreadAssignment(property)) {
        const spreadObjects = resolveObjectExpressions(file, property.expression);
        for (const spread of spreadObjects) {
          const spreadKey = nodeKey(spread.file, spread.node);
          if (stack.has(spreadKey)) continue;
          stack.add(spreadKey);
          try {
            const spreadEntries = getObjectEntries(spread.file, spread.node, stack);
            for (const [key, entry] of spreadEntries) entries.set(key, entry);
          } finally {
            stack.delete(spreadKey);
          }
        }
        continue;
      }

      if (ts.isPropertyAssignment(property)) {
        const key = pickName(property.name);
        if (!key) {
          throw new Error(
            `Unsupported property name at ${relativeFile(file)}:${lineOf(file, property.name)}`,
          );
        }
        entries.set(key, {
          expr: property.initializer,
          file,
          mountFile: file,
          mountNode: property.name,
        });
        continue;
      }

      if (ts.isShorthandPropertyAssignment(property)) {
        entries.set(property.name.text, {
          expr: property.name,
          file,
          mountFile: file,
          mountNode: property.name,
        });
        continue;
      }

      if (ts.isMethodDeclaration(property)) {
        throw new Error(
          `Unsupported method property at ${relativeFile(file)}:${lineOf(file, property.name)}`,
        );
      }
    }
    return entries;
  }

  function detectProcedure(file, expression, stack = new Set()) {
    const value = unwrap(expression);
    if (ts.isCallExpression(value)) {
      const callee = getCalleeInfo(value);
      if (!callee) return null;
      if (isRouterFactoryCall(value) || isMergeRoutersCall(value)) return null;
      if (isTerminalProcedureCall(value)) {
        return { file, kind: callee.name, terminalCall: value };
      }
      const fn = resolveCallable(file, value.expression);
      if (!fn) return null;
      const key = `call:${nodeKey(fn.file, fn.node)}`;
      if (stack.has(key)) return null;
      stack.add(key);
      try {
        for (const returned of getReturnExpressions(fn.file, fn.node)) {
          const found = detectProcedure(returned.file, returned.node, stack);
          if (found) return found;
        }
      } finally {
        stack.delete(key);
      }
      return null;
    }

    if (ts.isIdentifier(value) || ts.isPropertyAccessExpression(value)) {
      const key = `ident:${nodeKey(file, value)}`;
      if (stack.has(key)) return null;
      stack.add(key);
      try {
        const resolved = resolveIdentifierOrProperty(file, value);
        if (resolved?.kind === 'expression') {
          return detectProcedure(resolved.file, resolved.node, stack);
        }
      } finally {
        stack.delete(key);
      }
    }
    return null;
  }

  function isRouterExpression(file, expression, stack = new Set()) {
    const value = unwrap(expression);
    if (ts.isCallExpression(value)) {
      if (isRouterFactoryCall(value) || isMergeRoutersCall(value)) return true;
      if (isTerminalProcedureCall(value)) return false;
      const fn = resolveCallable(file, value.expression);
      if (!fn) return false;
      const key = `routerCall:${nodeKey(fn.file, fn.node)}`;
      if (stack.has(key)) return false;
      stack.add(key);
      try {
        return getReturnExpressions(fn.file, fn.node).some((returned) =>
          isRouterExpression(returned.file, returned.node, stack),
        );
      } finally {
        stack.delete(key);
      }
    }
    if (ts.isIdentifier(value) || ts.isPropertyAccessExpression(value)) {
      const key = `routerIdent:${nodeKey(file, value)}`;
      if (stack.has(key)) return false;
      stack.add(key);
      try {
        const resolved = resolveIdentifierOrProperty(file, value);
        if (resolved?.kind === 'expression') {
          if (detectProcedure(resolved.file, resolved.node, new Set())) return false;
          return isRouterExpression(resolved.file, resolved.node, stack);
        }
      } finally {
        stack.delete(key);
      }
    }
    return false;
  }

  function walkRouter(file, expression, prefix, out, stack = new Set()) {
    const value = unwrap(expression);
    const guard = `walk:${nodeKey(file, value)}`;
    if (stack.has(guard)) {
      throw new Error(`Router resolution cycle at ${relativeFile(file)}:${lineOf(file, value)}`);
    }
    stack.add(guard);
    try {
      if (ts.isObjectLiteralExpression(value)) {
        walkRouterObject(file, value, prefix, out, stack);
        return;
      }

      if (ts.isIdentifier(value) || ts.isPropertyAccessExpression(value)) {
        const resolved = resolveIdentifierOrProperty(file, value);
        if (!resolved) {
          throw new Error(
            `Unresolved router reference "${value.getText(sourceFile(file))}" at ${relativeFile(file)}:${lineOf(file, value)}`,
          );
        }
        if (resolved.kind === 'expression') {
          walkRouter(resolved.file, resolved.node, prefix, out, stack);
          return;
        }
        throw new Error(
          `Router reference does not resolve to an expression at ${relativeFile(file)}:${lineOf(file, value)}`,
        );
      }

      if (ts.isCallExpression(value)) {
        if (isRouterFactoryCall(value)) {
          const arg = value.arguments[0];
          if (!arg) {
            throw new Error(`Empty router call at ${relativeFile(file)}:${lineOf(file, value)}`);
          }
          walkRouter(file, arg, prefix, out, stack);
          return;
        }
        if (isMergeRoutersCall(value)) {
          for (const arg of value.arguments) walkRouter(file, arg, prefix, out, stack);
          return;
        }
        if (isTerminalProcedureCall(value)) {
          throw new Error(
            `Encountered procedure where router was expected at ${relativeFile(file)}:${lineOf(file, value)}`,
          );
        }
        const fn = resolveCallable(file, value.expression);
        if (!fn) {
          throw new Error(
            `Unable to resolve router factory "${value.expression.getText(sourceFile(file))}" at ${relativeFile(file)}:${lineOf(file, value)}`,
          );
        }
        const returned = getReturnExpressions(fn.file, fn.node);
        if (!returned.length) {
          throw new Error(
            `Router factory has no return expression at ${relativeFile(fn.file)}:${lineOf(fn.file, fn.node)}`,
          );
        }
        for (const item of returned) walkRouter(item.file, item.node, prefix, out, stack);
        return;
      }

      throw new Error(
        `Unsupported router expression ${ts.SyntaxKind[value.kind]} at ${relativeFile(file)}:${lineOf(file, value)}`,
      );
    } finally {
      stack.delete(guard);
    }
  }

  function walkRouterObject(file, objectExpression, prefix, out, stack) {
    const entries = getObjectEntries(file, objectExpression, stack);
    for (const [key, entry] of entries) {
      const nextPath = [...prefix, key];
      const procedure = analyzeProcedure(entry.file, entry.expr, entry, stack);
      if (procedure) {
        out.push({ path: nextPath, ...procedure });
        continue;
      }
      if (isRouterExpression(entry.file, entry.expr, stack)) {
        walkRouter(entry.file, entry.expr, nextPath, out, stack);
        continue;
      }
      throw new Error(
        `Unclassified router entry "${nextPath.join('.')}" at ${relativeFile(entry.mountFile)}:${lineOf(entry.mountFile, entry.mountNode)}`,
      );
    }
  }

  function renderSchema(node, file, depth = 0) {
    const sf = sourceFile(file);
    const value = unwrap(node);
    if (!value) return 'unknown';

    if (ts.isIdentifier(value)) return value.text;
    if (ts.isPropertyAccessExpression(value)) return compactText(value.getText(sf), 100);
    if (ts.isTypeReferenceNode(value)) return compactText(value.getText(sf), 160);
    if (ts.isUnionTypeNode(value)) {
      return value.types.map((item) => renderSchema(item, file, depth + 1)).join('|');
    }
    if (ts.isArrayTypeNode(value)) {
      return `array<${renderSchema(value.elementType, file, depth + 1)}>`;
    }

    if (ts.isCallExpression(value)) {
      const callee = getCalleeInfo(value);
      const calleeText = compactText(value.expression.getText(sf).replaceAll(/\s+/g, ''), 120);
      if (callee?.isPropertyAccess && callee.name === 'optional') {
        return `${renderSchema(value.expression.expression, file, depth + 1)}?`;
      }
      if (callee?.isPropertyAccess && callee.name === 'nullable') {
        return `${renderSchema(value.expression.expression, file, depth + 1)}|null`;
      }
      if (callee?.isPropertyAccess && callee.name === 'nullish') {
        return `${renderSchema(value.expression.expression, file, depth + 1)}?|null`;
      }
      if (callee?.isPropertyAccess && callee.name === 'default') {
        const fallback = value.arguments[0] ? compactText(value.arguments[0].getText(sf), 40) : '…';
        return `${renderSchema(value.expression.expression, file, depth + 1)}=${fallback}`;
      }
      if (
        callee?.isPropertyAccess &&
        ['brand', 'catch', 'describe', 'pipe', 'refine', 'superRefine', 'transform'].includes(
          callee.name,
        )
      ) {
        return renderSchema(value.expression.expression, file, depth + 1);
      }

      if (/^z\.(strictObject|object)$/.test(calleeText)) {
        const argument = value.arguments[0];
        if (argument && ts.isObjectLiteralExpression(argument)) {
          const keys = [];
          for (const property of argument.properties.slice(0, 12)) {
            if (ts.isSpreadAssignment(property)) {
              keys.push(`...${compactText(property.expression.getText(sf), 40)}`);
            } else if (
              ts.isPropertyAssignment(property) ||
              ts.isShorthandPropertyAssignment(property)
            ) {
              const key = pickName(property.name) ?? '…';
              const initializer = ts.isPropertyAssignment(property)
                ? property.initializer
                : property.name;
              keys.push(isOptionalSchemaNode(initializer) ? `${key}?` : key);
            } else {
              keys.push('…');
            }
          }
          if (argument.properties.length > 12) keys.push('…');
          return `${calleeText}{${keys.join(',')}}`;
        }
        if (argument) return `${calleeText}(${renderSchema(argument, file, depth + 1)})`;
        return calleeText;
      }

      if (calleeText === 'z.array' && value.arguments[0]) {
        return `z.array<${renderSchema(value.arguments[0], file, depth + 1)}>`;
      }
      if ((calleeText === 'z.record' || calleeText === 'z.map') && value.arguments.length >= 2) {
        return `${calleeText}<${renderSchema(value.arguments[0], file, depth + 1)},${renderSchema(value.arguments[1], file, depth + 1)}>`;
      }
      if (calleeText === 'z.set' && value.arguments[0]) {
        return `z.set<${renderSchema(value.arguments[0], file, depth + 1)}>`;
      }
      if (
        (calleeText === 'z.union' || calleeText === 'z.discriminatedUnion') &&
        value.arguments.length > 0
      ) {
        const tuple = value.arguments.at(-1);
        if (ts.isArrayLiteralExpression(tuple)) {
          const items = tuple.elements
            .slice(0, 8)
            .map((item) => renderSchema(item, file, depth + 1));
          if (tuple.elements.length > 8) items.push('…');
          return `${calleeText}<${items.join('|')}>`;
        }
      }
      if (calleeText === 'z.enum' && value.arguments[0]) {
        const values = arrayLiteralStrings(value.arguments[0]);
        if (values) {
          const shown = values.slice(0, 8);
          if (values.length > 8) shown.push('…');
          return `z.enum[${shown.join('|')}]`;
        }
      }
      if (calleeText === 'z.literal' && value.arguments[0]) {
        return `z.literal(${compactText(value.arguments[0].getText(sf), 40)})`;
      }
      if (calleeText.startsWith('z.') || calleeText.startsWith('z.coerce.')) return calleeText;

      if (depth >= 2) return calleeText;
      const args = value.arguments
        .slice(0, 2)
        .map((argument) => renderSchema(argument, file, depth + 1));
      return args.length ? `${calleeText}(${args.join(',')})` : calleeText;
    }

    if (ts.isObjectLiteralExpression(value)) {
      const keys = value.properties
        .slice(0, 8)
        .map((property) =>
          property.name && (ts.isIdentifier(property.name) || ts.isStringLiteral(property.name))
            ? property.name.text
            : '…',
        );
      return `{${keys.join(',')}}`;
    }
    return compactText(value.getText(sf), 120);
  }

  function schemaId(calleeText) {
    return calleeText.replaceAll(/\s+/g, '');
  }

  function addTypeReferenceTags(typeName, tags) {
    const name = typeName.split('.').at(-1);
    if (!name) return;
    if (name === 'Date') tags.add('Date');
    if (name === 'BigInt' || name === 'bigint') tags.add('BigInt');
    if (name === 'Map' || name === 'ReadonlyMap') tags.add('Map');
    if (name === 'Set' || name === 'ReadonlySet') tags.add('Set');
    if (name === 'File' || name === 'Blob' || name === 'FileList') tags.add('File/Blob');
    if (['ArrayBuffer', 'Buffer', 'Uint8Array'].includes(name)) tags.add('Bytes');
    if (['JSONValue', 'JsonValue', 'JSONObject'].includes(name)) tags.add('JSON');
    if (name === 'Record') tags.add('Record');
  }

  function scanSpecialTypes(file, node, tags, visited = new Set(), depth = 0) {
    if (!node || depth > 6) return;
    const value = unwrap(node);
    if (!value) return;
    const sf = sourceFile(file);
    const key = nodeKey(file, value);
    if (visited.has(key)) return;
    visited.add(key);

    if (ts.isIdentifier(value)) {
      const parent = value.parent;
      const isPropertyPart = ts.isPropertyAccessExpression(parent) && parent.expression === value;
      const isCallee = ts.isCallExpression(parent) && parent.expression === value;
      if (!isPropertyPart && !isCallee) {
        const resolved = resolveIdentifierOrProperty(file, value);
        if (resolved?.kind === 'expression') {
          scanSpecialTypes(resolved.file, resolved.node, tags, visited, depth + 1);
        }
      }
      return;
    }

    if (ts.isPropertyAccessExpression(value)) {
      const text = value.getText(sf).replaceAll(/\s+/g, '');
      if (!text.startsWith('z.')) {
        const resolved = resolveIdentifierOrProperty(file, value);
        if (resolved?.kind === 'expression') {
          scanSpecialTypes(resolved.file, resolved.node, tags, visited, depth + 1);
          return;
        }
      }
    }

    if (ts.isTypeReferenceNode(value)) {
      addTypeReferenceTags(value.typeName.getText(sf), tags);
      if (value.typeName.getText(sf).endsWith('Record')) {
        const argsText = value.typeArguments?.map((arg) => arg.getText(sf)).join(',') ?? '';
        if (/\b(any|unknown)\b/.test(argsText)) tags.add('LargeJSON');
      }
    }

    if (ts.isCallExpression(value)) {
      const calleeText = schemaId(value.expression.getText(sf));
      if (/^z(?:\.coerce)?\.date$/.test(calleeText)) tags.add('Date');
      if (/^z(?:\.coerce)?\.bigint$/.test(calleeText)) tags.add('BigInt');
      if (/^z\.map$/.test(calleeText)) tags.add('Map');
      if (/^z\.set$/.test(calleeText)) tags.add('Set');
      if (/^z\.tuple$/.test(calleeText)) tags.add('Tuple');
      if (/^z\.(any|unknown|json)$/.test(calleeText)) {
        tags.add('ArbitraryJSON');
        tags.add('LargeJSON');
      }
      if (/^z\.record$/.test(calleeText)) {
        tags.add('Record');
        const argsText = value.arguments.map((arg) => arg.getText(sf)).join(',');
        if (/\bz\.(any|unknown|json|record)\b/.test(argsText)) tags.add('LargeJSON');
      }
      if (/^z\.instanceof$/.test(calleeText) && value.arguments[0]) {
        const target = value.arguments[0].getText(sf);
        if (/\b(File|Blob|FileList)\b/.test(target)) tags.add('File/Blob');
        if (/\b(ArrayBuffer|Buffer|Uint8Array)\b/.test(target)) tags.add('Bytes');
      }
    }

    if (ts.isPropertyAssignment(value)) {
      const keyName = pickName(value.name) ?? '';
      if (/base64/i.test(keyName)) tags.add('Base64');
      if (
        /(metadata|config|configuration|payload|snapshot|schema|settings|blocks|args|parameters|result|fixtureData|inputSchema|outputSchema|toolArgs)/i.test(
          keyName,
        ) &&
        /\bz\.(any|unknown|json|record)\b/.test(value.initializer.getText(sf))
      ) {
        tags.add('LargeJSON');
      }
    }

    ts.forEachChild(value, (child) => scanSpecialTypes(file, child, tags, visited, depth));
  }

  function handlerHasYield(functionNode) {
    let found = false;
    const visit = (node) => {
      if (found) return;
      if (
        node !== functionNode &&
        (ts.isFunctionDeclaration(node) ||
          ts.isFunctionExpression(node) ||
          ts.isArrowFunction(node) ||
          ts.isMethodDeclaration(node))
      ) {
        return;
      }
      if (ts.isYieldExpression(node)) {
        found = true;
        return;
      }
      ts.forEachChild(node, visit);
    };
    if (functionNode.body) visit(functionNode.body);
    return found;
  }

  function analyzeProcedure(file, expression, mountEntry, stack) {
    const detected = detectProcedure(file, expression, stack);
    if (!detected) return null;

    const terminal = detected.terminalCall;
    const defFile = detected.file;
    const inputs = [];
    const outputs = [];

    let current = terminal.expression.expression;
    while (current && ts.isCallExpression(current)) {
      const callee = getCalleeInfo(current);
      if (!callee?.isPropertyAccess) break;
      if (callee.name === 'input' && current.arguments[0]) inputs.push(current.arguments[0]);
      if (callee.name === 'output' && current.arguments[0]) outputs.push(current.arguments[0]);
      current = current.expression.expression;
    }

    const handlerArg = terminal.arguments.at(-1);
    const handler = handlerArg ? resolveCallable(defFile, handlerArg) : null;
    const handlerReturnType = handler?.node.type
      ? compactText(handler.node.type.getText(sourceFile(handler.file)), 200)
      : null;
    const handlerReturnText = handler?.node.type?.getText(sourceFile(handler.file)) ?? '';

    const streamingByReturn =
      /(AsyncIterable|AsyncGenerator|ReadableStream|AsyncIterator|EventEmitter|ServerSentEvent)/i.test(
        handlerReturnText,
      );
    const streamingByYield = handler ? handlerHasYield(handler.node) : false;
    const streaming = detected.kind === 'subscription' || streamingByReturn || streamingByYield;

    let streamingKind = null;
    if (detected.kind === 'subscription') streamingKind = 'subscription';
    else if (streamingByReturn && /ReadableStream/i.test(handlerReturnText))
      streamingKind = 'readable_stream';
    else if (
      streamingByYield ||
      /AsyncIterable|AsyncGenerator|AsyncIterator/i.test(handlerReturnText)
    ) {
      streamingKind = 'async_iterable';
    }

    const inputType = inputs.length
      ? inputs.map((input) => renderSchema(input, defFile)).join(' + ')
      : 'void';
    const outputType = outputs.length
      ? outputs.map((output) => renderSchema(output, defFile)).join(' + ')
      : (handlerReturnType ?? 'inferred');

    const specialTypes = new Set();
    for (const input of inputs) scanSpecialTypes(defFile, input, specialTypes);
    for (const output of outputs) scanSpecialTypes(defFile, output, specialTypes);
    if (handler?.node.type) scanSpecialTypes(handler.file, handler.node.type, specialTypes);

    const defLine = lineOf(defFile, terminal);
    const mountLine = lineOf(mountEntry.mountFile, mountEntry.mountNode);

    return {
      definitionFile: relativeFile(defFile),
      definitionLine: defLine,
      inputType,
      kind: detected.kind,
      mountFile: relativeFile(mountEntry.mountFile),
      mountLine,
      outputType,
      sourceFile: relativeFile(defFile),
      sourceLine: defLine,
      specialTypes: [...specialTypes].sort(),
      streamMode: streaming ? 'server_stream' : 'unary',
      streaming,
      streamingKind,
    };
  }

  function enumerateRouter(entryFile, exportName) {
    const file = path.normalize(entryFile);
    const resolved = resolveExport(file, exportName);
    if (!resolved) {
      throw new Error(`Unable to resolve export "${exportName}" from ${relativeFile(file)}`);
    }
    const out = [];
    if (resolved.kind === 'expression') {
      walkRouter(resolved.file, resolved.node, [], out);
    } else if (resolved.kind === 'function') {
      const rets = getReturnExpressions(resolved.file, resolved.node);
      for (const ret of rets) walkRouter(ret.file, ret.node, [], out);
    } else {
      throw new Error(`Export "${exportName}" is not a router expression`);
    }
    return out;
  }

  function collectTopLevelKeys(file, expression, keys, stack = new Set()) {
    const value = unwrap(expression);
    const guard = `keys:${nodeKey(file, value)}`;
    if (stack.has(guard)) return;
    stack.add(guard);
    try {
      if (ts.isObjectLiteralExpression(value)) {
        for (const key of getObjectEntries(file, value).keys()) keys.add(key);
        return;
      }
      if (ts.isIdentifier(value) || ts.isPropertyAccessExpression(value)) {
        const resolved = resolveIdentifierOrProperty(file, value);
        if (resolved?.kind === 'expression') {
          collectTopLevelKeys(resolved.file, resolved.node, keys, stack);
        }
        return;
      }
      if (ts.isCallExpression(value)) {
        if (isRouterFactoryCall(value) && value.arguments[0]) {
          collectTopLevelKeys(file, value.arguments[0], keys, stack);
          return;
        }
        if (isMergeRoutersCall(value)) {
          for (const arg of value.arguments) collectTopLevelKeys(file, arg, keys, stack);
          return;
        }
        const fn = resolveCallable(file, value.expression);
        if (fn) {
          for (const returned of getReturnExpressions(fn.file, fn.node)) {
            collectTopLevelKeys(returned.file, returned.node, keys, stack);
          }
        }
      }
    } finally {
      stack.delete(guard);
    }
  }

  function listRouterTopLevelKeys(entryFile, exportName) {
    const file = path.normalize(entryFile);
    const resolved = resolveExport(file, exportName);
    if (!resolved) {
      throw new Error(`Unable to resolve export "${exportName}" from ${relativeFile(file)}`);
    }
    const keys = new Set();
    if (resolved.kind === 'expression') {
      collectTopLevelKeys(resolved.file, resolved.node, keys);
    } else if (resolved.kind === 'function') {
      for (const returned of getReturnExpressions(resolved.file, resolved.node)) {
        collectTopLevelKeys(returned.file, returned.node, keys);
      }
    }
    return [...keys].sort();
  }

  function enumerateRouteHandlers(rootDir) {
    const files = [];
    const walk = (dir) => {
      for (const entry of ts.sys.readDirectory(dir, ['.ts'], undefined, ['**/route.ts'])) {
        files.push(path.normalize(entry));
      }
    };
    walk(rootDir);
    files.sort();

    const handlers = files.map((file) => {
      const sf = sourceFile(file);
      const methods = new Set();
      for (const statement of sf.statements) {
        if (
          ts.isFunctionDeclaration(statement) &&
          statement.name &&
          HTTP_METHODS.has(statement.name.text)
        ) {
          methods.add(statement.name.text);
        } else if (ts.isVariableStatement(statement)) {
          for (const declaration of statement.declarationList.declarations) {
            if (ts.isIdentifier(declaration.name) && HTTP_METHODS.has(declaration.name.text)) {
              methods.add(declaration.name.text);
            }
          }
        } else if (
          ts.isExportDeclaration(statement) &&
          statement.exportClause &&
          ts.isNamedExports(statement.exportClause)
        ) {
          for (const element of statement.exportClause.elements) {
            if (HTTP_METHODS.has(element.name.text)) methods.add(element.name.text);
          }
        }
      }
      const text = sf.getFullText();
      const sseLike = /createSSEHeaders|text\/event-stream|new ReadableStream/.test(text);
      return {
        file,
        methods: [...methods].sort(),
        sseLike,
      };
    });

    return handlers;
  }

  return {
    enumerateRouteHandlers,
    enumerateRouter,
    listRouterTopLevelKeys,
    relativeFile,
    sourceFile,
  };
}
