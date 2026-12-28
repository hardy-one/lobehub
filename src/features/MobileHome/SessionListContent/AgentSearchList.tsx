import { AGENT_CHAT_URL, GROUP_CHAT_URL } from '@lobechat/const';
import type { SidebarAgentItem } from '@lobechat/types';
import { agentDisplayName } from '@lobechat/types';
import { Tag } from '@lobehub/ui';
import * as stylex from '@stylexjs/stylex';
import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import LazyLoad from 'react-lazy-load';

import { useAgentDropdownMenu } from '@/features/HomeSidebar/Body/Agent/List/AgentItem/useDropdownMenu';
import Actions from '@/features/HomeSidebar/Body/Agent/List/Item/Actions';
import WorkspaceLink from '@/features/Workspace/WorkspaceLink';
import { useServerConfigStore } from '@/store/serverConfig';

import { getHeterogeneousTypeLabel } from './getHeterogeneousTypeLabel';
import ListItem from './ListItem';
import { useCreateGroupModal } from './useCreateGroupModal';
import { useListNavigation } from './useListNavigation';

const styles = stylex.create({ container: { minHeight: '70px' }, link: { display: 'block' } });

interface AgentSearchListProps {
  dataSource?: SidebarAgentItem[];
}

interface AgentSearchItemProps {
  item: SidebarAgentItem;
}

const AgentSearchItem = memo<AgentSearchItemProps>(({ item }) => {
  const { t } = useTranslation('chat');
  const onNavigate = useListNavigation('search');
  const isMobile = useServerConfigStore((s) => s.isMobile);
  const openCreateGroupModal = useCreateGroupModal(item);

  const title = agentDisplayName(item, t('untitledAgent'));
  const heterogeneousLabel = getHeterogeneousTypeLabel(item.heterogeneousType);
  const dropdownMenu = useAgentDropdownMenu({
    group: undefined,
    id: item.id,
    labels: item.labels,
    name: item.name,
    openCreateGroupModal,
    pinned: item.pinned,
    slug: item.slug,
    title: title ?? t('untitledAgent'),
    userId: item.userId,
    visibility: item.visibility,
  });

  return (
    <LazyLoad className={stylex.props(styles.container).className}>
      <WorkspaceLink
        aria-label={title}
        className={stylex.props(styles.link).className}
        to={AGENT_CHAT_URL(item.id, isMobile)}
        onClick={(event) => onNavigate(event, item)}
      >
        <ListItem
          actions={<Actions dropdownMenu={dropdownMenu} />}
          addon={heterogeneousLabel ? <Tag size="small">{heterogeneousLabel}</Tag> : undefined}
          agentId={item.id}
          avatar={item.avatar || ''}
          avatarBackground={item.backgroundColor || undefined}
          pin={item.pinned}
          title={title}
          type={item.type}
          styles={{
            container: {
              gap: 12,
            },
            content: {
              gap: 6,
              maskImage: `linear-gradient(90deg, #000 90%, transparent)`,
            },
          }}
        />
      </WorkspaceLink>
    </LazyLoad>
  );
});

AgentSearchItem.displayName = 'AgentSearchItem';

const GroupSearchItem = memo<AgentSearchItemProps>(({ item }) => {
  const { t } = useTranslation('chat');
  const onNavigate = useListNavigation('search');
  const title = agentDisplayName(item, t('untitledGroup'));

  return (
    <LazyLoad className={stylex.props(styles.container).className}>
      <WorkspaceLink
        aria-label={title}
        className={stylex.props(styles.link).className}
        to={GROUP_CHAT_URL(item.id)}
        onClick={(event) => onNavigate(event, item)}
      >
        <ListItem
          agentId={item.id}
          avatar={item.avatar || ''}
          avatarBackground={item.backgroundColor || undefined}
          title={title}
          type={item.type}
          styles={{
            container: {
              gap: 12,
            },
            content: {
              gap: 6,
              maskImage: `linear-gradient(90deg, #000 90%, transparent)`,
            },
          }}
        />
      </WorkspaceLink>
    </LazyLoad>
  );
});

GroupSearchItem.displayName = 'GroupSearchItem';

export const AgentSearchList = memo<AgentSearchListProps>(({ dataSource }) =>
  dataSource?.map((item) =>
    item.type === 'group' ? (
      <GroupSearchItem item={item} key={item.id} />
    ) : (
      <AgentSearchItem item={item} key={item.id} />
    ),
  ),
);

AgentSearchList.displayName = 'AgentSearchList';
