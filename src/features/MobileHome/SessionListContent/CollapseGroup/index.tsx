import { Accordion, Text } from '@lobehub/ui';
import { cssVar } from '@lobehub/ui/stylex/cssVar.stylex';
import { media } from '@lobehub/ui/stylex/media.stylex';
import * as stylex from '@stylexjs/stylex';
import { type ReactNode } from 'react';
import { memo } from 'react';

import { useIsMobile } from '@/hooks/useIsMobile';

const styles = stylex.create({
  header: {
    marginBlockStart: { default: null, [media.sm]: '10px' },
    borderRadius: { default: cssVar.borderRadius, [media.sm]: 0 },
    color: {
      'default': cssVar.colorTextDescription,
      ':hover': cssVar.colorText,
      [media.sm]: { 'default': cssVar.colorTextSecondary, ':hover': cssVar.colorText },
    },
    // On mobile the header used to be a full-bleed tinted band. Once the content
    // area took the container surface the band sat brighter than the rows it
    // labels and cut the list into blocks, so the grouping now comes from
    // typography and spacing instead of a background.
    backgroundColor: { 'default': null, ':hover': cssVar.colorFillSecondary },
    backgroundImage: { 'default': null, ':hover': 'none', [media.sm]: 'none' },
  },
});

export interface CollapseGroupItem {
  children: ReactNode;
  extra?: ReactNode;
  key: string;
  label: ReactNode;
}

interface CollapseGroupProps {
  activeKey?: string[];
  items: CollapseGroupItem[];
  onChange?: (keys: string[]) => void;
}

const CollapseGroup = memo<CollapseGroupProps>(({ activeKey, items, onChange }) => {
  const isMobile = useIsMobile();

  return (
    <Accordion
      classNames={{ header: stylex.props(styles.header).className }}
      indicatorPlacement={'end'}
      value={activeKey}
      items={items.map((item) => ({
        action: item.extra,
        alwaysShowAction: isMobile,
        children: item.children,
        key: item.key,
        title: (
          <Text ellipsis {...(isMobile ? { fontSize: 13, weight: 500 } : {})}>
            {item.label}
          </Text>
        ),
      }))}
      styles={{
        header: isMobile ? { marginInline: 0 } : undefined,
        trigger: { minHeight: isMobile ? 44 : undefined, paddingInline: '16px 10px' },
      }}
      onValueChange={onChange}
    />
  );
});

export default CollapseGroup;
