import React, { useEffect, useState } from 'react';
import { Button, Tooltip } from '@douyinfe/semi-ui';
import { IconArrowDown, IconArrowUp, IconSearch } from '@douyinfe/semi-icons';

interface Props {
  containerRef: React.RefObject<HTMLElement | null>;
  onOpenSearch: () => void;
}

export const FloatingPageNav: React.FC<Props> = ({ containerRef, onOpenSearch }) => {
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const onScroll = () => {
      setVisible(el.scrollTop > 220 || el.scrollHeight > el.clientHeight + 500);
    };
    onScroll();
    el.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('resize', onScroll);
    return () => {
      el.removeEventListener('scroll', onScroll);
      window.removeEventListener('resize', onScroll);
    };
  }, [containerRef]);

  if (!visible) return null;

  return (
    <div className="floating-page-nav">
      <Tooltip content="返回顶部" position="left">
        <Button
          size="small"
          theme="light"
          icon={<IconArrowUp />}
          onClick={() => containerRef.current?.scrollTo({ top: 0, behavior: 'smooth' })}
          aria-label="返回顶部"
        />
      </Tooltip>
      <Tooltip content="快捷搜索 (Ctrl+K)" position="left">
        <Button
          size="small"
          theme="light"
          icon={<IconSearch />}
          onClick={onOpenSearch}
          aria-label="快捷搜索"
        />
      </Tooltip>
      <Tooltip content="直达底部" position="left">
        <Button
          size="small"
          theme="light"
          icon={<IconArrowDown />}
          onClick={() =>
            containerRef.current?.scrollTo({
              top: containerRef.current.scrollHeight,
              behavior: 'smooth',
            })
          }
          aria-label="直达底部"
        />
      </Tooltip>
    </div>
  );
};
