import { visit } from 'unist-util-visit';

const removeFootnoteLink = (file: any, identifier: string) => {
  const footnoteLinks = file?.data?.footnoteLinks;

  if (footnoteLinks && Object.hasOwn(footnoteLinks, identifier)) {
    delete footnoteLinks[identifier];
  }
};

const collectBodyReferences = (node: any, identifiers: Set<string>) => {
  if (node.type === 'footnoteDefinition') return;

  if (node.type === 'footnoteReference') {
    identifiers.add(node.identifier);
  }

  for (const child of node.children ?? []) {
    collectBodyReferences(child, identifiers);
  }
};

const collectDefinitionReferences = (node: any, identifiers: Set<string>) => {
  for (const child of node.children ?? []) {
    if (child.type === 'footnoteReference') {
      identifiers.add(child.identifier);
    }

    collectDefinitionReferences(child, identifiers);
  }
};

const replaceFootnoteReferences = (node: any): any => {
  if (node.type === 'footnoteReference') {
    return {
      position: node.position,
      type: 'text',
      value: `[^${node.label ?? node.identifier}]`,
    };
  }

  if (!node.children) return node;

  return {
    ...node,
    children: node.children.map(replaceFootnoteReferences),
  };
};

export const remarkUnreferencedFootnotes = () => (tree: any, file: any) => {
  const definitionsByIdentifier = new Map<string, any[]>();

  visit(tree, 'footnoteDefinition', (node: any) => {
    const definitions = definitionsByIdentifier.get(node.identifier) ?? [];
    definitions.push(node);
    definitionsByIdentifier.set(node.identifier, definitions);
  });

  const referencedIdentifiers = new Set<string>();
  collectBodyReferences(tree, referencedIdentifiers);

  const pendingIdentifiers = [...referencedIdentifiers];

  while (pendingIdentifiers.length > 0) {
    const identifier = pendingIdentifiers.pop()!;

    for (const definition of definitionsByIdentifier.get(identifier) ?? []) {
      const nestedIdentifiers = new Set<string>();
      collectDefinitionReferences(definition, nestedIdentifiers);

      for (const nestedIdentifier of nestedIdentifiers) {
        if (!referencedIdentifiers.has(nestedIdentifier)) {
          referencedIdentifiers.add(nestedIdentifier);
          pendingIdentifiers.push(nestedIdentifier);
        }
      }
    }
  }

  const parents = new Set<any>();

  visit(tree, 'footnoteDefinition', (node: any, _index, parent: any) => {
    if (parent && !referencedIdentifiers.has(node.identifier)) {
      parents.add(parent);
    }
  });

  for (const parent of parents) {
    const children: any[] = [];
    let activeList: any;

    for (const child of parent.children) {
      if (child.type !== 'footnoteDefinition' || referencedIdentifiers.has(child.identifier)) {
        children.push(child);
        activeList = undefined;
        continue;
      }

      const listItem = {
        children: child.children.map(replaceFootnoteReferences),
        position: child.position,
        spread: false,
        type: 'listItem',
      };

      if (activeList) {
        activeList.children.push(listItem);
        if (activeList.position && child.position?.end) {
          activeList.position = { ...activeList.position, end: child.position.end };
        }
      } else {
        activeList = {
          children: [listItem],
          ordered: true,
          position: child.position,
          spread: false,
          type: 'list',
        };
        children.push(activeList);
      }

      removeFootnoteLink(file, child.identifier);
    }

    parent.children = children;
  }
};
