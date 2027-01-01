import { visit } from 'unist-util-visit';

const removeFootnoteLink = (file: any, identifier: string) => {
  const footnoteLinks = file?.data?.footnoteLinks;

  if (footnoteLinks && Object.hasOwn(footnoteLinks, identifier)) {
    delete footnoteLinks[identifier];
  }
};

export const remarkUnreferencedFootnotes = () => (tree: any, file: any) => {
  const referencedIdentifiers = new Set<string>();

  visit(tree, 'footnoteReference', (node: any) => {
    referencedIdentifiers.add(node.identifier);
  });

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
        children: child.children,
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
