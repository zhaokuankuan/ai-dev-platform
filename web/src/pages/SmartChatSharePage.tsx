import React, { useEffect, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { Button, Card, Space, Spin, Tag, Toast, Typography } from '@douyinfe/semi-ui';
import { SmartChatShare, v1Api } from '../api/v1';

export const SmartChatSharePage: React.FC = () => {
  const { token } = useParams();
  const navigate = useNavigate();
  const [info, setInfo] = useState<{
    share: SmartChatShare;
    chat_title: string;
    creator_name: string;
    message_count: number;
  } | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    if (!token) return;
    v1Api
      .inspectShare(token)
      .then(setInfo)
      .catch(() => {})
      .finally(() => setLoading(false));
  }, [token]);

  if (loading) {
    return (
      <div style={{ padding: 80, textAlign: 'center' }}>
        <Spin size="large" />
      </div>
    );
  }
  if (!info) {
    return <Card style={{ maxWidth: 480, margin: '80px auto' }}>分享链接无效或已过期</Card>;
  }

  return (
    <Card style={{ maxWidth: 520, margin: '80px auto' }}>
      <Tag color={info.share.mode === 'invite' ? 'blue' : 'purple'} style={{ marginBottom: 12 }}>
        {info.share.mode === 'invite' ? '多人共聊邀请' : '智能会话副本分享'}
      </Tag>
      <Typography.Title heading={4}>{info.chat_title}</Typography.Title>
      <Typography.Text type="secondary">
        发起人：{info.creator_name} · 已有 {info.message_count} 条消息
      </Typography.Text>
      <div style={{ marginTop: 24 }}>
        <Space>
          {info.share.mode === 'invite' ? (
            <Button
              theme="solid"
              onClick={async () => {
                await v1Api.joinShare(token!);
                Toast.success('已加入共聊会话');
                navigate('/smart-chat');
              }}
            >
              加入共聊
            </Button>
          ) : (
            <Button
              theme="solid"
              onClick={async () => {
                await v1Api.copyFromShare(token!);
                Toast.success('已复制为我的独立会话');
                navigate('/smart-chat');
              }}
            >
              复制为独立会话
            </Button>
          )}
          <Button onClick={() => navigate('/smart-chat')}>返回会话列表</Button>
        </Space>
      </div>
    </Card>
  );
};
