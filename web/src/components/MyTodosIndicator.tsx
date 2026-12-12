import React, { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Badge, Button, Empty, SideSheet, Space, TabPane, Tabs, Tag, Tooltip, Typography } from '@douyinfe/semi-ui';
import { IconBell, IconRefresh } from '@douyinfe/semi-icons';
import { api, TodoItem } from '../api/client';
import { formatDateTime } from '../constants/requirement';

interface TodosData {
  total: number;
  counts: {
    pending_review: number;
    dev_or_rework: number;
    pending_test: number;
    qa_failures: number;
  };
  items: {
    pending_review: TodoItem[];
    dev_or_rework: TodoItem[];
    pending_test: TodoItem[];
    qa_failures: TodoItem[];
  };
}

const EMPTY_TODOS: TodosData = {
  total: 0,
  counts: { pending_review: 0, dev_or_rework: 0, pending_test: 0, qa_failures: 0 },
  items: { pending_review: [], dev_or_rework: [], pending_test: [], qa_failures: [] },
};

const BUCKET_META = [
  { key: 'pending_review', label: '待我审核', color: 'violet' as const },
  { key: 'dev_or_rework', label: '待开发 / 返工', color: 'blue' as const },
  { key: 'pending_test', label: '待测试确认', color: 'orange' as const },
  { key: 'qa_failures', label: 'QA 失败门禁', color: 'red' as const },
] as const;

export const MyTodosIndicator: React.FC = () => {
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [activeTab, setActiveTab] = useState<string>('pending_review');
  const [data, setData] = useState<TodosData>(EMPTY_TODOS);

  const load = useCallback(async (showSpinner = false) => {
    if (showSpinner) setLoading(true);
    try {
      const res = await api.myTodos(true);
      setData(res || EMPTY_TODOS);
    } catch {
      // ignore
    } finally {
      if (showSpinner) setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
    const timer = window.setInterval(() => load(false), 30000);
    const onFocus = () => load(false);
    window.addEventListener('focus', onFocus);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', onFocus);
    };
  }, [load]);

  const handleOpen = () => {
    setOpen(true);
    load(true);
    // Auto-select the first non-empty tab for convenience
    const firstNonEmpty = BUCKET_META.find((b) => (data.counts[b.key] || 0) > 0);
    if (firstNonEmpty) {
      setActiveTab(firstNonEmpty.key);
    }
  };

  const renderList = (list: TodoItem[], color: 'violet' | 'blue' | 'orange' | 'red') => {
    if (!list || list.length === 0) {
      return <Empty description="暂无该类待办事项" style={{ padding: '40px 0' }} />;
    }
    return (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 8, paddingTop: 10 }}>
        {list.map((it) => (
          <div
            key={`${it.kind}-${it.id}`}
            onClick={() => {
              setOpen(false);
              navigate(it.target_path);
            }}
            style={{
              padding: '10px 12px',
              borderRadius: 9,
              border: '1px solid var(--semi-color-border)',
              background: 'var(--app-surface-bg)',
              cursor: 'pointer',
              display: 'flex',
              flexDirection: 'column',
              gap: 5,
            }}
          >
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
              <Space spacing={6}>
                <Tag size="small" color="cyan" type="light">
                  {it.project_name || `项目 #${it.project_id}`}
                </Tag>
                <Tag size="small" color={color} type="light">
                  {it.subtitle}
                </Tag>
                {it.back_count && it.back_count > 0 ? (
                  <Tag size="small" color="red">
                    返工×{it.back_count}
                  </Tag>
                ) : null}
              </Space>
              <Typography.Text type="tertiary" size="small">
                {formatDateTime(it.updated_at)}
              </Typography.Text>
            </div>
            <div style={{ fontWeight: 600, fontSize: 13.5, color: 'var(--semi-color-text-0)' }}>
              {it.kind === 'qa_failures' ? `Run #${it.id} · ${it.title}` : `#${it.id} ${it.title}`}
            </div>
          </div>
        ))}
      </div>
    );
  };

  return (
    <>
      <Tooltip content={data.total > 0 ? `我的待办（${data.total} 条待处理）` : '我的待办（已清空）'}>
        <Badge count={data.total > 0 ? data.total : null} overflowCount={99} type="danger">
          <Button
            className="app-header-icon-btn"
            theme="borderless"
            icon={<IconBell />}
            onClick={handleOpen}
            aria-label="我的待办"
          />
        </Badge>
      </Tooltip>

      <SideSheet
        title={
          <Space spacing={10}>
            <span>我的待办中心</span>
            <Tag size="small" color={data.total > 0 ? 'red' : 'green'} type="light">
              共 {data.total} 条
            </Tag>
          </Space>
        }
        visible={open}
        onCancel={() => setOpen(false)}
        width={540}
        headerStyle={{ borderBottom: '1px solid var(--semi-color-border)' }}
      >
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 8 }}>
          <Typography.Text type="tertiary" size="small">
            按当前账号有权限的活跃项目自动聚合，点击任意条目直达详情
          </Typography.Text>
          <Button size="small" theme="borderless" icon={<IconRefresh />} loading={loading} onClick={() => load(true)}>
            刷新
          </Button>
        </div>

        <Tabs type="line" activeKey={activeTab} onChange={setActiveTab}>
          {BUCKET_META.map((b) => (
            <TabPane
              key={b.key}
              itemKey={b.key}
              tab={
                <Space spacing={4}>
                  <span>{b.label}</span>
                  {(data.counts[b.key] || 0) > 0 && (
                    <Tag size="small" color={b.color} type="solid">
                      {data.counts[b.key]}
                    </Tag>
                  )}
                </Space>
              }
            >
              {renderList(data.items[b.key] || [], b.color)}
            </TabPane>
          ))}
        </Tabs>
      </SideSheet>
    </>
  );
};
