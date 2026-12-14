import React, { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Card, Empty, Modal, Space, Spin, Tag, Typography } from '@douyinfe/semi-ui';
import { IconComment, IconExternalOpen } from '@douyinfe/semi-icons';
import { SmartChatDraft, SmartChatItem, SmartChatMessage, v1Api } from '../api/v1';
import { MarkdownView } from './MarkdownView';

interface Props {
  chatId: number | null;
  onClose: () => void;
}

export const SmartChatPreviewModal: React.FC<Props> = ({ chatId, onClose }) => {
  const navigate = useNavigate();
  const [loading, setLoading] = useState(false);
  const [chat, setChat] = useState<SmartChatItem | null>(null);
  const [messages, setMessages] = useState<SmartChatMessage[]>([]);
  const [drafts, setDrafts] = useState<SmartChatDraft[]>([]);

  useEffect(() => {
    if (!chatId) {
      setChat(null);
      setMessages([]);
      setDrafts([]);
      return;
    }
    setLoading(true);
    v1Api
      .previewSmartChat(chatId)
      .then((res) => {
        setChat(res.chat || null);
        setMessages(res.messages || []);
        setDrafts(res.drafts || []);
      })
      .catch(() => {
        setChat(null);
      })
      .finally(() => setLoading(false));
  }, [chatId]);

  return (
    <Modal
      visible={!!chatId}
      onCancel={onClose}
      width={780}
      title={
        <Space spacing={8}>
          <IconComment />
          <span>来源智能会话预览 {chat ? `#${chat.id} · ${chat.title}` : chatId ? `#${chatId}` : ''}</span>
          {chat && (
            <Tag size="small" color={chat.mode === 'cli' ? 'orange' : 'blue'}>
              {chat.mode === 'cli' ? 'CLI节点' : '内置API'}
            </Tag>
          )}
        </Space>
      }
      footer={
        <Space>
          <Button onClick={onClose}>关闭</Button>
          {chatId && (
            <Button
              theme="solid"
              icon={<IconExternalOpen />}
              onClick={() => {
                onClose();
                navigate(`/smart-chat?chat_id=${chatId}`);
              }}
            >
              在智能会话中完整打开
            </Button>
          )}
        </Space>
      }
      bodyStyle={{ maxHeight: '70vh', overflowY: 'auto' }}
    >
      {loading ? (
        <div style={{ textAlign: 'center', padding: 48 }}>
          <Spin size="large" />
        </div>
      ) : !chat ? (
        <Empty description="未找到对应智能会话或无权访问" />
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
          {drafts.length > 0 && (
            <Card title={`本会话提炼草稿 (${drafts.length})`} bodyStyle={{ padding: 10 }}>
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                {drafts.map((d) => (
                  <Tag key={d.id} size="large" color={d.status === 2 ? 'green' : 'blue'} type="light">
                    #{d.no} {d.title} {d.entered_req_id ? `(需求 #${d.entered_req_id})` : ''}
                  </Tag>
                ))}
              </div>
            </Card>
          )}

          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            {messages.length === 0 ? (
              <Empty description="暂无对话消息" />
            ) : (
              messages.map((m) => (
                <div
                  key={m.id}
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: m.role === 1 ? 'flex-end' : 'flex-start',
                  }}
                >
                  <Typography.Text type="tertiary" size="small" style={{ marginBottom: 3 }}>
                    #{m.seq} · {m.author_name || (m.role === 1 ? '提问人' : 'AI 助手')}
                  </Typography.Text>
                  <div
                    style={{
                      maxWidth: '88%',
                      padding: m.role === 1 ? '8px 12px' : '10px 14px',
                      borderRadius: 9,
                      background: m.role === 1 ? 'var(--semi-color-primary)' : 'var(--app-subtle-bg)',
                      border: m.role === 1 ? undefined : '1px solid var(--app-border)',
                      color: m.role === 1 ? '#fff' : 'var(--semi-color-text-0)',
                      whiteSpace: m.role === 1 ? 'pre-wrap' : undefined,
                      fontSize: 13,
                      lineHeight: 1.6,
                    }}
                  >
                    {m.role === 1 ? m.content_md : <MarkdownView content={m.content_md} compact />}
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      )}
    </Modal>
  );
};
