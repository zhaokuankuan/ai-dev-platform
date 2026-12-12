import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Banner,
  Button,
  Card,
  Collapsible,
  Empty,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Progress,
  Select,
  Space,
  TabPane,
  Tabs,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconCopy,
  IconDelete,
  IconFile,
  IconFlag,
  IconLink,
  IconPlus,
  IconRefresh,
  IconSend,
  IconStop,
  IconTickCircle,
} from '@douyinfe/semi-icons';
import { api, getStoredToken, ProjectDoc, ProjectItem } from '../api/client';
import { MarkdownView } from '../components/MarkdownView';
import { copyToClipboard } from '../utils/clipboard';
import {
  AgentNode,
  ModelChannel,
  SmartChatDraft,
  SmartChatItem,
  SmartChatMessage,
  SmartChatReqEdit,
  SmartChatShare,
  ToolModeDef,
  v1Api,
} from '../api/v1';

export const SmartChatPage: React.FC = () => {
  const navigate = useNavigate();
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [channels, setChannels] = useState<ModelChannel[]>([]);
  const [agents, setAgents] = useState<AgentNode[]>([]);
  const [toolModes, setToolModes] = useState<ToolModeDef[]>([]);

  const [tab, setTab] = useState('mine');
  const [keyword, setKeyword] = useState('');
  const [chats, setChats] = useState<SmartChatItem[]>([]);
  const [activeId, setActiveId] = useState<number | null>(null);

  const [chat, setChat] = useState<SmartChatItem | null>(null);
  const [chatProjIds, setChatProjIds] = useState<number[]>([]);
  const [messages, setMessages] = useState<SmartChatMessage[]>([]);
  const [drafts, setDrafts] = useState<SmartChatDraft[]>([]);
  const [reqEdits, setReqEdits] = useState<SmartChatReqEdit[]>([]);
  const [streamDelta, setStreamDelta] = useState('');
  const [liveSteps, setLiveSteps] = useState<{ stage: string; text: string; at?: string }[]>([]);
  const [inputVal, setInputVal] = useState('');
  const [sending, setSending] = useState(false);

  // Create chat modal
  const [newOpen, setNewOpen] = useState(false);
  const [newTitle, setNewTitle] = useState('');
  const [newProjIds, setNewProjIds] = useState<number[]>([]);
  const [newMode, setNewMode] = useState('api');
  const [newToolMode, setNewToolMode] = useState('');
  const [newAgentId, setNewAgentId] = useState('');

  // Share modal
  const [shareOpen, setShareOpen] = useState(false);
  const [shares, setShares] = useState<SmartChatShare[]>([]);

  // Draft edit modal
  const [editDraft, setEditDraft] = useState<SmartChatDraft | null>(null);
  const [dupResult, setDupResult] = useState<{ no: number; list: { id: number; title: string; similarity: number }[] } | null>(null);

  // Save AI reply to Panorama PRD / Epic modals
  const [saveDocOpen, setSaveDocOpen] = useState(false);
  const [saveDocProjId, setSaveDocProjId] = useState<number | undefined>(undefined);
  const [saveDocList, setSaveDocList] = useState<ProjectDoc[]>([]);
  const [saveDocTargetId, setSaveDocTargetId] = useState<number>(0); // 0 = create new chapter
  const [saveDocTitle, setSaveDocTitle] = useState('');
  const [saveDocType, setSaveDocType] = useState('prd');
  const [saveDocContent, setSaveDocContent] = useState('');
  const [savingDoc, setSavingDoc] = useState(false);

  const [saveEpicOpen, setSaveEpicOpen] = useState(false);
  const [saveEpicProjId, setSaveEpicProjId] = useState<number | undefined>(undefined);
  const [saveEpicTitle, setSaveEpicTitle] = useState('');
  const [saveEpicVersion, setSaveEpicVersion] = useState('');
  const [saveEpicGoal, setSaveEpicGoal] = useState('');
  const [savingEpic, setSavingEpic] = useState(false);

  const msgEndRef = useRef<HTMLDivElement | null>(null);

  const loadBase = useCallback(async () => {
    try {
      const [ps, chs, tms, ag] = await Promise.all([
        api.myProjects(),
        v1Api.listModelChannels(),
        v1Api.listToolModes(),
        v1Api.listAgents(),
      ]);
      setProjects(ps);
      setChannels(chs);
      setToolModes(tms);
      setAgents(ag.items || []);
    } catch {
      // ignore
    }
  }, []);

  const loadList = useCallback(async () => {
    try {
      const scope = tab === 'archived' ? 'archived' : tab === 'shared' ? 'all' : 'mine';
      const res = await v1Api.listSmartChats({ scope, keyword: keyword.trim() || undefined });
      const list = res.items || [];
      setChats(list);
      if (!activeId && list.length > 0) {
        setActiveId(list[0].id);
      }
    } catch {
      // ignore
    }
  }, [tab, keyword, activeId]);

  const loadDetail = useCallback(async (id: number) => {
    try {
      const d = await v1Api.getSmartChat(id);
      setChat(d.chat);
      setChatProjIds(d.project_ids || []);
      setMessages(d.messages || []);
      setDrafts(d.drafts || []);
      setReqEdits(d.req_edits || []);
      setStreamDelta('');
      setLiveSteps([]);
      setSending(d.chat?.state === 'answering');
    } catch {
      // ignore
    }
  }, []);

  useEffect(() => {
    loadBase();
  }, [loadBase]);

  useEffect(() => {
    loadList();
  }, [loadList]);

  useEffect(() => {
    if (!activeId) {
      setChat(null);
      setMessages([]);
      setDrafts([]);
      setReqEdits([]);
      setSending(false);
      return;
    }
    setSending(false);
    loadDetail(activeId);

    const tok = getStoredToken();
    const url = `/api/v1/smart-chats/${activeId}/events${tok ? `?token=${encodeURIComponent(tok)}` : ''}`;
    const es = new EventSource(url);

    const handleEvent = (evType: string, payload: any) => {
      switch (evType) {
        case 'user_message':
          if (payload?.id) {
            setMessages((prev) => (prev.some((x) => x.id === payload.id) ? prev : [...prev, payload as SmartChatMessage]));
          }
          break;
        case 'step':
          if (payload) {
            setLiveSteps((prev) => [...prev, payload]);
          }
          break;
        case 'delta':
          if (payload?.delta) {
            setStreamDelta((prev) => prev + payload.delta);
          }
          break;
        case 'ai_message':
          setStreamDelta('');
          setLiveSteps([]);
          if (payload?.id) {
            setMessages((prev) => (prev.some((x) => x.id === payload.id) ? prev : [...prev, payload as SmartChatMessage]));
          }
          break;
        case 'draft_updated':
          loadDetail(activeId);
          break;
        case 'done':
          setSending(false);
          loadDetail(activeId);
          loadList();
          break;
        case 'stopped':
          setSending(false);
          setStreamDelta('');
          loadDetail(activeId);
          loadList();
          break;
        case 'error':
          setSending(false);
          loadDetail(activeId);
          loadList();
          break;
      }
    };

    const bind = (name: string) => {
      es.addEventListener(name, (e) => {
        const raw = (e as MessageEvent).data;
        if (!raw) return;
        try {
          handleEvent(name, JSON.parse(raw));
        } catch {
          if (name === 'done' || name === 'stopped' || name === 'error') {
            setSending(false);
            loadDetail(activeId);
          }
        }
      });
    };

    ['user_message', 'step', 'delta', 'ai_message', 'draft_updated', 'done', 'stopped', 'error'].forEach(bind);
    // Fallback for envelope-wrapped `event: message` payloads
    es.addEventListener('message', (e) => {
      const raw = (e as MessageEvent).data;
      if (!raw) return;
      try {
        const parsed = JSON.parse(raw);
        if (parsed?.type) {
          handleEvent(String(parsed.type), parsed.data);
        }
      } catch {
        // ignore
      }
    });

    return () => {
      es.close();
    };
  }, [activeId, loadDetail, loadList]);

  useEffect(() => {
    msgEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages, streamDelta]);

  const handleCreateChat = async () => {
    const created = await v1Api.createSmartChat({
      title: newTitle.trim() || '新智能会话',
      project_ids: newProjIds,
      mode: newMode,
      tool_mode: newToolMode,
      agent_id: newAgentId,
    });
    setNewOpen(false);
    setNewTitle('');
    setActiveId(created.id);
    loadList();
  };

  const handleDeleteChat = async (id: number) => {
    await v1Api.deleteSmartChat(id);
    Toast.success('已删除智能会话');
    const remaining = chats.filter((x) => x.id !== id);
    setChats(remaining);
    if (activeId === id) {
      setActiveId(remaining.length > 0 ? remaining[0].id : null);
    }
    loadList();
  };

  const handleSend = async () => {
    if (!chat || !inputVal.trim()) return;
    const text = inputVal.trim();
    setInputVal('');
    setSending(true);
    setStreamDelta('');
    setLiveSteps([]);
    try {
      await v1Api.sendSmartChatMessage(chat.id, text, chat.tool_mode);
    } catch {
      setSending(false);
    }
  };

  const handleCheckDup = async (d: SmartChatDraft) => {
    if (!chat) return;
    const res = await v1Api.checkDraftDuplicates(chat.id, d.no);
    setDupResult({ no: d.no, list: res.duplicates || [] });
    if ((res.duplicates || []).length === 0) {
      Toast.success('未检测到相似的历史需求，可放心录入');
    }
  };

  const handleEnterDraft = async (d: SmartChatDraft) => {
    if (!chat) return;
    const targetPid = d.project_id || chatProjIds[0] || projects[0]?.id;
    if (!targetPid) {
      Toast.warning('请先创建或关联一个项目');
      return;
    }
    const res = await v1Api.enterDraft(chat.id, d.no, targetPid);
    Toast.success(`已正式录入需求 #${res.requirement_id}`);
    loadDetail(chat.id);
  };

  const openSaveToDoc = async (content: string) => {
    const pid = chatProjIds[0] || projects[0]?.id;
    setSaveDocProjId(pid);
    setSaveDocTargetId(0);
    setSaveDocTitle(chat?.title ? `${chat.title} - 方案沉淀` : 'AI 讨论沉淀文档');
    setSaveDocType('prd');
    setSaveDocContent(content);
    setSaveDocOpen(true);
    if (pid) {
      api.planListDocs(pid).then((r) => setSaveDocList(r.items || [])).catch(() => setSaveDocList([]));
    }
  };

  const handleSaveToDoc = async () => {
    if (!saveDocProjId) {
      Toast.warning('请选择目标项目');
      return;
    }
    if (!saveDocContent.trim()) {
      Toast.warning('文档内容不能为空');
      return;
    }
    setSavingDoc(true);
    try {
      if (saveDocTargetId > 0) {
        const existing = saveDocList.find((d) => d.id === saveDocTargetId);
        const merged = existing
          ? `${existing.content_md.trim()}\n\n---\n\n${saveDocContent.trim()}`
          : saveDocContent.trim();
        await api.planUpdateDoc(saveDocProjId, saveDocTargetId, {
          content_md: merged,
          change_note: `从智能会话「${chat?.title || ''}」追加沉淀`,
        });
        Toast.success('已追加到选定全景 PRD 章节');
      } else {
        await api.planCreateDoc(saveDocProjId, {
          title: saveDocTitle.trim() || '智能会话沉淀文档',
          doc_type: saveDocType,
          content_md: saveDocContent.trim(),
          pinned_to_ai: true,
        });
        Toast.success('已沉淀为新的全景 PRD 章节');
      }
      setSaveDocOpen(false);
    } finally {
      setSavingDoc(false);
    }
  };

  const openSaveToEpic = (content: string) => {
    const pid = chatProjIds[0] || projects[0]?.id;
    setSaveEpicProjId(pid);
    const firstLine = content.split('\n').find((l) => l.trim())?.replace(/^#+\s*/, '').slice(0, 40) || '新史诗规划';
    setSaveEpicTitle(firstLine);
    setSaveEpicVersion('');
    setSaveEpicGoal(content);
    setSaveEpicOpen(true);
  };

  const handleSaveToEpic = async () => {
    if (!saveEpicProjId) {
      Toast.warning('请选择目标项目');
      return;
    }
    if (!saveEpicTitle.trim()) {
      Toast.warning('请填写史诗名称');
      return;
    }
    setSavingEpic(true);
    try {
      await api.planCreateEpic(saveEpicProjId, {
        title: saveEpicTitle.trim(),
        version_tag: saveEpicVersion.trim(),
        goal_md: saveEpicGoal.trim(),
        status: 'planning',
      });
      Toast.success('已转为项目史诗 Epic，可前往「全景需求规划」一键拆解需求');
      setSaveEpicOpen(false);
    } finally {
      setSavingEpic(false);
    }
  };

  const openShareModal = async () => {
    if (!chat) return;
    const list = await v1Api.listShares(chat.id);
    setShares(list);
    setShareOpen(true);
  };

  const createShareLink = async (mode: 'invite' | 'copy') => {
    if (!chat) return;
    await v1Api.createShare(chat.id, { mode, permanent: false, expire_hours: 72 });
    const list = await v1Api.listShares(chat.id);
    setShares(list);
    Toast.success(mode === 'invite' ? '已生成共聊邀请链接' : '已生成副本分享链接');
  };

  return (
    <div style={{ display: 'flex', gap: 12, height: 'calc(100vh - 96px)' }}>
      {/* Left Sidebar: Chat List */}
      <div
        style={{
          width: 260,
          border: '1px solid var(--semi-color-border)',
          borderRadius: 8,
          display: 'flex',
          flexDirection: 'column',
          background: 'var(--semi-color-bg-1)',
          overflow: 'hidden',
        }}
      >
        <div style={{ padding: 10, borderBottom: '1px solid var(--semi-color-border)' }}>
          <Button block theme="solid" icon={<IconPlus />} onClick={() => setNewOpen(true)} style={{ marginBottom: 8 }}>
            新建智能会话
          </Button>
          <Input size="small" placeholder="搜索会话标题" value={keyword} onChange={setKeyword} showClear />
          <Tabs size="small" activeKey={tab} onChange={setTab} style={{ marginTop: 6 }}>
            <TabPane tab="自建" itemKey="mine" />
            <TabPane tab="共享" itemKey="shared" />
            <TabPane tab="存档" itemKey="archived" />
          </Tabs>
        </div>
        <div style={{ flex: 1, overflowY: 'auto', padding: 6 }}>
          {chats.length === 0 ? (
            <Empty description="暂无会话，点击上方新建" style={{ marginTop: 32 }} />
          ) : (
            chats.map((c) => (
              <div
                key={c.id}
                onClick={() => setActiveId(c.id)}
                style={{
                  padding: '8px 10px',
                  borderRadius: 6,
                  cursor: 'pointer',
                  marginBottom: 4,
                  background: c.id === activeId ? 'var(--semi-color-primary-light-default)' : 'transparent',
                }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 4 }}>
                  <div style={{ fontWeight: 500, fontSize: 13, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1 }}>
                    {c.title}
                  </div>
                  <div onClick={(e) => e.stopPropagation()}>
                    <Popconfirm
                      title={`确认永久删除会话「${c.title}」？`}
                      content="删除后该会话的消息、草稿与分享链接将一并清除，无法恢复。"
                      onConfirm={() => handleDeleteChat(c.id)}
                    >
                      <Button size="small" type="danger" theme="borderless" icon={<IconDelete />} />
                    </Popconfirm>
                  </div>
                </div>
                <Space style={{ marginTop: 4 }} spacing={4}>
                  <Tag size="small" color={c.mode === 'cli' ? 'orange' : 'blue'}>
                    {c.mode === 'cli' ? 'CLI节点' : '内置API'}
                  </Tag>
                  {c.state === 'answering' && <Tag size="small" color="green">回答中</Tag>}
                  {c.tool_mode && <Tag size="small" type="light">{c.tool_mode}</Tag>}
                </Space>
              </div>
            ))
          )}
        </div>
      </div>

      {/* Center: Live SSE Chat Workspace */}
      <div
        style={{
          flex: 1,
          border: '1px solid var(--semi-color-border)',
          borderRadius: 8,
          display: 'flex',
          flexDirection: 'column',
          background: 'var(--semi-color-bg-1)',
          overflow: 'hidden',
        }}
      >
        {!chat ? (
          <div style={{ flex: 1, display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
            <Empty title="欢迎使用 SmartChat 智能会话" description="选择左侧会话或新建会话，直接对话生成结构化需求草稿并一键入库" />
          </div>
        ) : (
          <>
            {/* Top Bar */}
            <div
              style={{
                padding: '10px 14px',
                borderBottom: '1px solid var(--semi-color-border)',
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                flexWrap: 'wrap',
                gap: 8,
              }}
            >
              <Space wrap>
                <Typography.Title heading={6} style={{ margin: 0 }}>{chat.title}</Typography.Title>
                <Select
                  size="small"
                  style={{ width: 110 }}
                  value={chat.mode}
                  onChange={(v) =>
                    v1Api.updateSmartChatModel(chat.id, { mode: String(v) }).then(() => loadDetail(chat.id))
                  }
                  optionList={[
                    { value: 'api', label: '内置 API' },
                    { value: 'cli', label: '节点 CLI' },
                  ]}
                />
                {chat.mode === 'api' ? (
                  <Select
                    size="small"
                    style={{ width: 170 }}
                    placeholder="选择模型渠道"
                    value={chat.channel_id || undefined}
                    onChange={(v) =>
                      v1Api.updateSmartChatModel(chat.id, { channel_id: Number(v) }).then(() => loadDetail(chat.id))
                    }
                    optionList={channels.map((ch) => ({ value: ch.id, label: ch.name }))}
                  />
                ) : (
                  <Select
                    size="small"
                    style={{ width: 170 }}
                    placeholder="选择执行节点"
                    value={chat.agent_id || undefined}
                    onChange={(v) =>
                      v1Api.updateSmartChatModel(chat.id, { agent_id: String(v) }).then(() => loadDetail(chat.id))
                    }
                    optionList={agents.map((a) => ({ value: a.agent_id, label: `${a.name} (${a.online ? '在线' : '离线'})` }))}
                  />
                )}
                <Select
                  size="small"
                  style={{ width: 150 }}
                  placeholder="选择工具模式"
                  showClear
                  value={chat.tool_mode || undefined}
                  onChange={async (v) => {
                    if (!v) await v1Api.endSmartChatToolMode(chat.id);
                    else await v1Api.updateSmartChatModel(chat.id, { tool_mode: String(v) });
                    loadDetail(chat.id);
                  }}
                  optionList={toolModes.map((t) => ({ value: t.key, label: t.name }))}
                />
              </Space>

              <Space>
                <div style={{ width: 100 }}>
                  <div style={{ fontSize: 11, color: 'var(--semi-color-text-2)' }}>上下文 {chat.context_percent}%</div>
                  <Progress percent={chat.context_percent} size="small" />
                </div>
                <Button size="small" icon={<IconLink />} onClick={openShareModal}>共聊 / 分享</Button>
                <Button
                  size="small"
                  onClick={() =>
                    v1Api.toggleSmartChatArchive(chat.id, !chat.archived).then(() => {
                      Toast.success(chat.archived ? '已取消存档' : '已存档');
                      loadList();
                      loadDetail(chat.id);
                    })
                  }
                >
                  {chat.archived ? '恢复' : '存档'}
                </Button>
                <Popconfirm
                  title={`确认永久删除会话「${chat.title}」？`}
                  content="删除后消息、草稿与分享链接将一并清除。"
                  onConfirm={() => handleDeleteChat(chat.id)}
                >
                  <Button size="small" type="danger" icon={<IconDelete />}>删除</Button>
                </Popconfirm>
              </Space>
            </div>

            {/* Messages Area */}
            <div style={{ flex: 1, overflowY: 'auto', padding: 16 }}>
              {messages.map((m) => (
                <div
                  key={m.id}
                  style={{
                    marginBottom: 14,
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: m.role === 1 ? 'flex-end' : 'flex-start',
                  }}
                >
                  <Space spacing={6} style={{ marginBottom: 4, fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                    <span>{m.author_name || (m.role === 1 ? '我' : 'AI 助手')}</span>
                    {m.via && m.via !== 'web' && <Tag size="small" color="cyan">来自 {m.via}</Tag>}
                    {m.tokens_used > 0 && <span>{m.tokens_used} tokens / ¥{m.cost_cny}</span>}
                  </Space>
                  <div
                    style={{
                      maxWidth: '85%',
                      padding: m.role === 1 ? '10px 14px' : '12px 16px',
                      borderRadius: 10,
                      whiteSpace: m.role === 1 ? 'pre-wrap' : undefined,
                      lineHeight: 1.65,
                      background: m.role === 1 ? 'var(--semi-color-primary)' : 'var(--app-subtle-bg)',
                      border: m.role === 1 ? undefined : '1px solid var(--app-border)',
                      color: m.role === 1 ? '#fff' : 'var(--semi-color-text-0)',
                    }}
                  >
                    {m.role === 1 ? m.content_md : <MarkdownView content={m.content_md} compact />}
                  </div>
                  {m.role !== 1 && m.content_md && projects.length > 0 && (
                    <Space spacing={4} style={{ marginTop: 4 }}>
                      <Button
                        size="small"
                        theme="borderless"
                        icon={<IconFile />}
                        onClick={() => openSaveToDoc(m.content_md)}
                      >
                        沉淀到全景 PRD
                      </Button>
                      <Button
                        size="small"
                        theme="borderless"
                        icon={<IconFlag />}
                        onClick={() => openSaveToEpic(m.content_md)}
                      >
                        转为史诗 Epic
                      </Button>
                    </Space>
                  )}
                </div>
              ))}

              {(liveSteps.length > 0 || streamDelta) && (
                <div style={{ marginBottom: 14 }}>
                  {liveSteps.length > 0 && (
                    <Card bodyStyle={{ padding: '8px 12px' }} style={{ marginBottom: 8 }}>
                      <Collapsible isOpen>
                        {liveSteps.map((s, i) => (
                          <div key={i} style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                            [{s.at || '...'}] {s.text}
                          </div>
                        ))}
                      </Collapsible>
                    </Card>
                  )}
                  {streamDelta && (
                    <div
                      style={{
                        maxWidth: '85%',
                        padding: '12px 16px',
                        borderRadius: 10,
                        background: 'var(--app-subtle-bg)',
                        border: '1px solid var(--app-border)',
                      }}
                    >
                      <MarkdownView content={streamDelta} compact />
                    </div>
                  )}
                </div>
              )}
              <div ref={msgEndRef} />
            </div>

            {/* Composer */}
            <div style={{ padding: 12, borderTop: '1px solid var(--semi-color-border)' }}>
              <TextArea
                rows={3}
                placeholder="输入业务诉求、粘贴会议纪要或报错日志（Ctrl+Enter 发送）..."
                value={inputVal}
                onChange={setInputVal}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
                    e.preventDefault();
                    handleSend();
                  }
                }}
              />
              <div style={{ marginTop: 8, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                  累计 {chat.total_tokens} tokens · 预估费用 ¥{chat.total_cost_cny}
                </span>
                <Space>
                  {(sending || chat.state === 'answering') && (
                    <Button type="danger" size="small" icon={<IconStop />} onClick={() => v1Api.stopSmartChat(chat.id)}>
                      停止生成
                    </Button>
                  )}
                  <Button size="small" icon={<IconRefresh />} onClick={() => v1Api.retrySmartChat(chat.id)}>
                    重试上一轮
                  </Button>
                  <Button theme="solid" icon={<IconSend />} loading={sending} onClick={handleSend}>
                    发送
                  </Button>
                </Space>
              </div>
            </div>
          </>
        )}
      </div>

      {/* Right Panel: Structured Requirement Drafts & Req-Edit Cards */}
      <div
        style={{
          width: 340,
          border: '1px solid var(--semi-color-border)',
          borderRadius: 8,
          display: 'flex',
          flexDirection: 'column',
          background: 'var(--semi-color-bg-1)',
          overflow: 'hidden',
        }}
      >
        <div style={{ padding: '10px 12px', borderBottom: '1px solid var(--semi-color-border)', display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <strong>结构化需求草稿 ({drafts.length})</strong>
          {chat && (
            <Button
              size="small"
              icon={<IconPlus />}
              onClick={() =>
                v1Api
                  .createDraft(chat.id, {
                    project_id: chatProjIds[0] || projects[0]?.id || 0,
                    title: '新需求草稿',
                    body_md: '',
                    billing_points: 2,
                    estimated_days: 1,
                  })
                  .then(() => loadDetail(chat.id))
              }
            >
              手动新建
            </Button>
          )}
        </div>

        <div style={{ flex: 1, overflowY: 'auto', padding: 10 }}>
          {dupResult && dupResult.list.length > 0 && (
            <Banner
              type="warning"
              fullMode={false}
              closeIcon={null}
              style={{ marginBottom: 10 }}
              description={
                <div>
                  <div>草稿 #{dupResult.no} 检测到相似需求：</div>
                  {dupResult.list.map((x) => (
                    <div key={x.id} style={{ fontSize: 12 }}>
                      • #{x.id} {x.title}（相似度 {Math.round(x.similarity * 100)}%）
                    </div>
                  ))}
                </div>
              }
            />
          )}

          {drafts.length === 0 ? (
            <Empty description="在中间对话后，AI 将自动沉淀结构化需求草稿到此处" style={{ marginTop: 28 }} />
          ) : (
            drafts.map((d) => (
              <Card key={d.id} shadows="hover" style={{ marginBottom: 10 }} bodyStyle={{ padding: 12 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 6 }}>
                  <Tag size="small" color={d.status === 2 ? 'green' : d.status === 3 ? 'grey' : 'blue'}>
                    #{d.no} {d.status === 2 ? `已入库 #${d.entered_req_id}` : d.status === 3 ? '已放弃' : '待录入'}
                  </Tag>
                  <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                    {d.billing_points}点 / {d.estimated_days}天
                  </span>
                </div>
                <div style={{ fontWeight: 600, marginBottom: 6 }}>{d.title}</div>
                <div style={{ maxHeight: 110, overflow: 'auto', marginTop: 4 }}>
                  <MarkdownView content={d.body_md} compact emptyText="（暂无正文）" />
                </div>
                {d.status === 1 && (
                  <Space style={{ marginTop: 10 }} wrap>
                    <Button size="small" onClick={() => setEditDraft(d)}>编辑</Button>
                    <Button size="small" onClick={() => handleCheckDup(d)}>查重</Button>
                    <Button size="small" theme="solid" icon={<IconTickCircle />} onClick={() => handleEnterDraft(d)}>
                      一键正式录入
                    </Button>
                    <Button size="small" type="danger" onClick={() => chat && v1Api.abandonDraft(chat.id, d.no).then(() => loadDetail(chat.id))}>
                      放弃
                    </Button>
                  </Space>
                )}
                {d.status === 3 && (
                  <Button size="small" style={{ marginTop: 8 }} onClick={() => chat && v1Api.restoreDraft(chat.id, d.no).then(() => loadDetail(chat.id))}>
                    恢复草稿
                  </Button>
                )}
              </Card>
            ))
          )}

          {reqEdits.length > 0 && (
            <>
              <Typography.Title heading={6} style={{ marginTop: 14 }}>
                已有需求修改建议卡 ({reqEdits.length})
              </Typography.Title>
              {reqEdits.map((ed) => (
                <Card key={ed.id} style={{ marginBottom: 8 }} bodyStyle={{ padding: 10 }}>
                  <Space style={{ marginBottom: 4 }}>
                    <Tag size="small" color="orange">需求 #{ed.requirement_id}</Tag>
                    <Tag size="small">{ed.kind}</Tag>
                    <Tag size="small" color={ed.status === 2 ? 'green' : 'blue'}>
                      {ed.status === 2 ? '已应用' : ed.status === 3 ? '已放弃' : '待确认'}
                    </Tag>
                  </Space>
                  <div style={{ fontSize: 13 }}>{ed.summary}</div>
                  {ed.status === 1 && chat && (
                    <Space style={{ marginTop: 8 }}>
                      <Button size="small" theme="solid" onClick={() => v1Api.applyReqEdit(chat.id, ed.no).then(() => loadDetail(chat.id))}>
                        应用变更
                      </Button>
                      <Button size="small" onClick={() => v1Api.abandonReqEdit(chat.id, ed.no).then(() => loadDetail(chat.id))}>
                        忽略
                      </Button>
                    </Space>
                  )}
                </Card>
              ))}
            </>
          )}
        </div>
      </div>

      {/* Create Chat Modal */}
      <Modal title="新建智能会话" visible={newOpen} onOk={handleCreateChat} onCancel={() => setNewOpen(false)} width={520}>
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>会话标题</div>
            <Input value={newTitle} onChange={setNewTitle} placeholder="留空将根据首条消息自动命名" />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ marginBottom: 4 }}>关联项目（可选，多选）</div>
            <Select
              multiple
              style={{ width: '100%' }}
              value={newProjIds}
              onChange={(v) => setNewProjIds((v as number[]) || [])}
              optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
            />
          </div>
          <Space style={{ width: '100%' }}>
            <div>
              <div style={{ marginBottom: 4 }}>执行引擎模式</div>
              <Select
                style={{ width: 160 }}
                value={newMode}
                onChange={(v) => setNewMode(String(v))}
                optionList={[
                  { value: 'api', label: '内置 API 引擎' },
                  { value: 'cli', label: '节点 AI CLI 模式' },
                ]}
              />
            </div>
            <div>
              <div style={{ marginBottom: 4 }}>工具模式</div>
              <Select
                style={{ width: 200 }}
                showClear
                placeholder="自由对话"
                value={newToolMode || undefined}
                onChange={(v) => setNewToolMode(v ? String(v) : '')}
                optionList={toolModes.map((t) => ({ value: t.key, label: t.name }))}
              />
            </div>
          </Space>
          {newMode === 'cli' && (
            <div style={{ width: '100%' }}>
              <div style={{ marginBottom: 4 }}>绑定执行节点</div>
              <Select
                style={{ width: '100%' }}
                value={newAgentId || undefined}
                onChange={(v) => setNewAgentId(String(v))}
                optionList={agents.map((a) => ({ value: a.agent_id, label: `${a.name} (${a.online ? '在线' : '离线'})` }))}
              />
            </div>
          )}
        </Space>
      </Modal>

      {/* Edit Draft Modal */}
      <Modal
        title={editDraft ? `编辑需求草稿 #${editDraft.no}` : ''}
        visible={!!editDraft}
        onCancel={() => setEditDraft(null)}
        onOk={async () => {
          if (!editDraft || !chat) return;
          await v1Api.updateDraft(chat.id, editDraft.no, editDraft);
          Toast.success('草稿已保存');
          setEditDraft(null);
          loadDetail(chat.id);
        }}
        width={600}
      >
        {editDraft && (
          <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
            <div style={{ width: '100%' }}>
              <div>标题</div>
              <Input value={editDraft.title} onChange={(v) => setEditDraft({ ...editDraft, title: v })} />
            </div>
            <Space>
              <div>
                <div>目标项目</div>
                <Select
                  style={{ width: 200 }}
                  value={editDraft.project_id || undefined}
                  onChange={(v) => setEditDraft({ ...editDraft, project_id: Number(v) })}
                  optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
                />
              </div>
              <div>
                <div>计费点数</div>
                <InputNumber value={editDraft.billing_points} onChange={(v) => setEditDraft({ ...editDraft, billing_points: Number(v) })} />
              </div>
              <div>
                <div>预计天数</div>
                <InputNumber value={editDraft.estimated_days} onChange={(v) => setEditDraft({ ...editDraft, estimated_days: Number(v) })} />
              </div>
            </Space>
            <div style={{ width: '100%' }}>
              <div>需求正文 (Markdown)</div>
              <TextArea rows={8} value={editDraft.body_md} onChange={(v) => setEditDraft({ ...editDraft, body_md: v })} />
            </div>
          </Space>
        )}
      </Modal>

      {/* Save AI Reply to Panorama PRD Modal */}
      <Modal
        title="沉淀到项目全景 PRD"
        visible={saveDocOpen}
        onCancel={() => setSaveDocOpen(false)}
        onOk={handleSaveToDoc}
        confirmLoading={savingDoc}
        width={620}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, width: '100%' }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>目标项目 *</div>
              <Select
                style={{ width: '100%' }}
                value={saveDocProjId}
                onChange={(v) => {
                  const pid = Number(v);
                  setSaveDocProjId(pid);
                  setSaveDocTargetId(0);
                  api.planListDocs(pid).then((r) => setSaveDocList(r.items || [])).catch(() => setSaveDocList([]));
                }}
                optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>写入方式</div>
              <Select
                style={{ width: '100%' }}
                value={saveDocTargetId}
                onChange={(v) => setSaveDocTargetId(Number(v) || 0)}
                optionList={[
                  { value: 0, label: '新建独立全景 PRD 章节' },
                  ...saveDocList.map((d) => ({ value: d.id, label: `追加到：${d.title}` })),
                ]}
              />
            </div>
          </div>
          {saveDocTargetId === 0 && (
            <div style={{ display: 'grid', gridTemplateColumns: '2fr 1fr', gap: 10, width: '100%' }}>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>新章节标题</div>
                <Input value={saveDocTitle} onChange={setSaveDocTitle} placeholder="如：订单结算模块设计" />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>章节类型</div>
                <Select
                  style={{ width: '100%' }}
                  value={saveDocType}
                  onChange={(v) => setSaveDocType(String(v))}
                  optionList={[
                    { value: 'overview', label: '产品愿景与角色' },
                    { value: 'business_flow', label: '核心业务流程' },
                    { value: 'modules', label: '功能模块蓝图' },
                    { value: 'architecture', label: '数据与接口约定' },
                    { value: 'roadmap', label: '路线图与非功能' },
                    { value: 'prd', label: '自定义 PRD' },
                  ]}
                />
              </div>
            </div>
          )}
          <div style={{ width: '100%' }}>
            <div style={{ fontSize: 12, marginBottom: 4 }}>沉淀内容 (Markdown)</div>
            <TextArea rows={10} value={saveDocContent} onChange={setSaveDocContent} />
          </div>
          {saveDocProjId && (
            <Button size="small" theme="borderless" onClick={() => navigate(`/planning?project_id=${saveDocProjId}`)}>
              打开该项目「全景需求规划」页面 →
            </Button>
          )}
        </Space>
      </Modal>

      {/* Create Epic from AI Reply Modal */}
      <Modal
        title="将方案转为史诗 / 里程碑 (Epic)"
        visible={saveEpicOpen}
        onCancel={() => setSaveEpicOpen(false)}
        onOk={handleSaveToEpic}
        confirmLoading={savingEpic}
        width={600}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, width: '100%' }}>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>目标项目 *</div>
              <Select
                style={{ width: '100%' }}
                value={saveEpicProjId}
                onChange={(v) => setSaveEpicProjId(Number(v))}
                optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
              />
            </div>
            <div>
              <div style={{ fontSize: 12, marginBottom: 4 }}>版本 / 里程碑标签</div>
              <Input value={saveEpicVersion} onChange={setSaveEpicVersion} placeholder="如：V1.2" />
            </div>
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ fontSize: 12, marginBottom: 4 }}>史诗标题 *</div>
            <Input value={saveEpicTitle} onChange={setSaveEpicTitle} placeholder="如：工单流转与 SLA 预警体系" />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ fontSize: 12, marginBottom: 4 }}>目标说明与范围 (Markdown)</div>
            <TextArea rows={9} value={saveEpicGoal} onChange={setSaveEpicGoal} />
          </div>
        </Space>
      </Modal>

      {/* Share & Co-Chat Modal */}
      <Modal title="共聊邀请与副本分享" visible={shareOpen} onCancel={() => setShareOpen(false)} footer={null} width={560}>
        <Space style={{ marginBottom: 14 }}>
          <Button theme="solid" onClick={() => createShareLink('invite')}>生成共聊邀请链接</Button>
          <Button onClick={() => createShareLink('copy')}>生成只读副本链接</Button>
        </Space>
        {shares.length === 0 ? (
          <Empty description="暂无有效分享链接" />
        ) : (
          shares.map((s) => {
            const url = `${window.location.origin}/smart-chat/share/${s.token}`;
            return (
              <Card key={s.id} style={{ marginBottom: 8 }} bodyStyle={{ padding: 10 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <Space>
                    <Tag color={s.mode === 'invite' ? 'blue' : 'purple'}>
                      {s.mode === 'invite' ? '共聊邀请' : '副本复制'}
                    </Tag>
                    <code style={{ fontSize: 12 }}>{url}</code>
                  </Space>
                  <Space>
                    <Button
                      size="small"
                      icon={<IconCopy />}
                      onClick={() => {
                        void copyToClipboard(url, '链接已复制');
                      }}
                    />
                    <Button
                      size="small"
                      type="danger"
                      onClick={() => chat && v1Api.revokeShare(chat.id, s.id).then(openShareModal)}
                    >
                      撤销
                    </Button>
                  </Space>
                </div>
              </Card>
            );
          })
        )}
      </Modal>
    </div>
  );
};
