import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  Banner,
  Button,
  Card,
  Checkbox,
  Collapsible,
  Empty,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Progress,
  Select,
  SideSheet,
  Space,
  Spin,
  TabPane,
  Tabs,
  Tag,
  TextArea,
  Toast,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconBolt,
  IconCopy,
  IconDelete,
  IconFile,
  IconLink,
  IconPlus,
  IconRefresh,
  IconSend,
  IconStop,
  IconTickCircle,
} from '@douyinfe/semi-icons';
import {
  api,
  getStoredToken,
  notifyJobStarted,
  ProjectDoc,
  ProjectItem,
  SmartMergeProposal,
} from '../api/client';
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

  // Smart-merge AI reply into existing Panorama PRD chapters (visual 2-stage drawer)
  const [saveDocOpen, setSaveDocOpen] = useState(false);
  const [saveDocProjId, setSaveDocProjId] = useState<number | undefined>(undefined);
  const [saveDocList, setSaveDocList] = useState<ProjectDoc[]>([]);
  const [saveDocLoadingList, setSaveDocLoadingList] = useState(false);
  const [saveDocContent, setSaveDocContent] = useState('');
  const [saveDocEditRaw, setSaveDocEditRaw] = useState(false);
  const [mergingPRD, setMergingPRD] = useState(false);
  const [mergeProgressMsg, setMergeProgressMsg] = useState('');
  const [mergeProposal, setMergeProposal] = useState<SmartMergeProposal | null>(null);
  const [mergeSelectedIds, setMergeSelectedIds] = useState<number[]>([]);
  const [mergeEditedMap, setMergeEditedMap] = useState<Record<number, string>>({});
  const [mergeViewModeMap, setMergeViewModeMap] = useState<Record<number, 'preview' | 'compare' | 'edit'>>({});
  const [applyingMerge, setApplyingMerge] = useState(false);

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

  const loadProjectDocsForMerge = useCallback(async (pid?: number) => {
    if (!pid) {
      setSaveDocList([]);
      return;
    }
    setSaveDocLoadingList(true);
    try {
      const r = await api.planListDocs(pid);
      setSaveDocList((r.items || []).filter((d) => d.doc_type !== 'release_note'));
    } catch {
      setSaveDocList([]);
    } finally {
      setSaveDocLoadingList(false);
    }
  }, []);

  const openSaveToDoc = async (content: string) => {
    const pid = chatProjIds[0] || projects[0]?.id;
    setSaveDocProjId(pid);
    setSaveDocContent(content);
    setSaveDocEditRaw(false);
    setMergeProposal(null);
    setMergeSelectedIds([]);
    setMergeEditedMap({});
    setMergeViewModeMap({});
    setMergeProgressMsg('');
    setSaveDocOpen(true);
    loadProjectDocsForMerge(pid);
  };

  const handleStartSmartMerge = async () => {
    if (!saveDocProjId) {
      Toast.warning('请先选择目标项目');
      return;
    }
    if (!saveDocContent.trim()) {
      Toast.warning('沉淀内容不能为空');
      return;
    }
    if (saveDocList.length === 0) {
      Toast.warning('该项目尚未创建全景 PRD 章节，请先在项目全景文档中创建章节');
      return;
    }
    setMergingPRD(true);
    setMergeProposal(null);
    setMergeProgressMsg('正在提交 AI 自动匹配章节任务...');
    try {
      const ack = await api.planSmartMergeFromChat(saveDocProjId, {
        content_md: saveDocContent.trim(),
        chat_title: chat?.title || '',
      });
      notifyJobStarted(ack.job);
      const jobId = ack.job?.id;
      if (!jobId) {
        Toast.error('任务创建失败，请重试');
        return;
      }
      for (let i = 0; i < 80; i++) {
        await new Promise((r) => setTimeout(r, 2200));
        const j = await api.getJob<SmartMergeProposal>(jobId, true);
        if (j.progress_msg) {
          setMergeProgressMsg(j.progress_msg);
        }
        if (j.status === 'succeeded' && j.result) {
          const prop = j.result;
          setMergeProposal(prop);
          setMergeSelectedIds((prop.updates || []).map((u) => u.doc_id));
          const editMap: Record<number, string> = {};
          const viewMap: Record<number, 'preview' | 'compare' | 'edit'> = {};
          for (const u of prop.updates || []) {
            editMap[u.doc_id] = u.updated_content_md;
            viewMap[u.doc_id] = 'preview';
          }
          setMergeEditedMap(editMap);
          setMergeViewModeMap(viewMap);
          Toast.success(`AI 已自动匹配并优化 ${prop.updates?.length || 0} 个全景 PRD 章节，请审阅后确认写入`);
          return;
        }
        if (j.status === 'failed') {
          Toast.error('AI 自动匹配融合失败：' + (j.error_msg || '请重试'));
          return;
        }
      }
      Toast.warning('任务耗时较长，仍在后台运行，可在右上角「后台任务」查看进度');
    } finally {
      setMergingPRD(false);
    }
  };

  const handleApplySmartMerge = async () => {
    if (!saveDocProjId || !mergeProposal) return;
    const chosen = mergeProposal.updates.filter((u) => mergeSelectedIds.includes(u.doc_id));
    if (chosen.length === 0) {
      Toast.warning('请至少勾选一个要更新的章节');
      return;
    }
    setApplyingMerge(true);
    try {
      const res = await api.planApplySmartMerge(saveDocProjId, {
        chat_title: chat?.title || '',
        items: chosen.map((u) => ({
          doc_id: u.doc_id,
          updated_content_md: mergeEditedMap[u.doc_id] ?? u.updated_content_md,
          change_note:
            u.changes && u.changes.length > 0
              ? `智能会话「${chat?.title || ''}」自动融合：${u.changes.slice(0, 3).join('；')}`
              : `智能会话「${chat?.title || ''}」AI 自动融合改写`,
        })),
      });
      Toast.success(`已成功优化写入 ${res.updated_count} 个全景 PRD 章节（历史版本已留存）`);
      setSaveDocOpen(false);
    } finally {
      setApplyingMerge(false);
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

      {/* Visual AI Auto-Match & Rewrite Panorama PRD SideSheet */}
      <SideSheet
        title={
          <Space spacing={10}>
            <span>沉淀到项目全景 PRD</span>
            <Tag size="small" color="indigo" type="light">
              AI 自动匹配已有章节 · 优化改写
            </Tag>
          </Space>
        }
        visible={saveDocOpen}
        onCancel={() => setSaveDocOpen(false)}
        width={880}
        bodyStyle={{ paddingBottom: 36 }}
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          {/* Target Project & Existing Chapters Scope */}
          <Card bodyStyle={{ padding: 14 }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
                <Space spacing={8}>
                  <span style={{ fontSize: 13, fontWeight: 600 }}>目标项目：</span>
                  <Select
                    style={{ width: 260 }}
                    value={saveDocProjId}
                    disabled={mergingPRD || applyingMerge}
                    onChange={(v) => {
                      const pid = Number(v);
                      setSaveDocProjId(pid);
                      setMergeProposal(null);
                      loadProjectDocsForMerge(pid);
                    }}
                    optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
                  />
                </Space>
                <Typography.Text type="tertiary" size="small">
                  仅基于项目已有章节智能融合与改写，不会在会话中新建章节
                </Typography.Text>
              </div>

              <div>
                <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginBottom: 6 }}>
                  当前项目已有全景 PRD 章节（{saveDocList.length} 章，将由 AI 自动识别归属与优化）：
                </div>
                {saveDocLoadingList ? (
                  <Spin size="small" />
                ) : saveDocList.length === 0 ? (
                  <Banner
                    type="warning"
                    fullMode={false}
                    description="该项目尚未创建全景 PRD 章节，请先在项目下初始化或创建章节后再进行沉淀。"
                  />
                ) : (
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                    {saveDocList.map((d) => {
                      const isMatched = mergeProposal?.updates?.some((u) => u.doc_id === d.id);
                      return (
                        <Tag
                          key={d.id}
                          size="large"
                          color={isMatched ? 'green' : 'blue'}
                          type={isMatched ? 'solid' : 'light'}
                        >
                          {d.title} · v{d.version}
                          {isMatched ? '（已命中优化）' : ''}
                        </Tag>
                      );
                    })}
                  </div>
                )}
              </div>
            </div>
          </Card>

          {/* Stage 1: Visual Preview of Distilled Conversation Content */}
          {!mergeProposal && (
            <Card
              title="待沉淀的会话内容预览"
              headerExtraContent={
                <Space spacing={6}>
                  <Button
                    size="small"
                    theme={saveDocEditRaw ? 'solid' : 'light'}
                    onClick={() => setSaveDocEditRaw(!saveDocEditRaw)}
                    disabled={mergingPRD}
                  >
                    {saveDocEditRaw ? '完成微调 · 返回可视化预览' : '微调原文'}
                  </Button>
                </Space>
              }
              bodyStyle={{ padding: 14 }}
            >
              {saveDocEditRaw ? (
                <TextArea
                  rows={14}
                  value={saveDocContent}
                  onChange={setSaveDocContent}
                  style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12.5, lineHeight: 1.6 }}
                />
              ) : (
                <div
                  style={{
                    padding: '16px 20px',
                    borderRadius: 10,
                    background: 'var(--app-surface-bg)',
                    border: '1px solid var(--app-border)',
                    maxHeight: 420,
                    overflowY: 'auto',
                  }}
                >
                  <MarkdownView content={saveDocContent} />
                </div>
              )}

              {mergingPRD && (
                <div
                  style={{
                    marginTop: 14,
                    padding: '12px 16px',
                    borderRadius: 10,
                    background: 'var(--semi-color-primary-light-default)',
                    border: '1px solid var(--semi-color-primary-light-active)',
                    display: 'flex',
                    alignItems: 'center',
                    gap: 10,
                  }}
                >
                  <Spin size="small" />
                  <div>
                    <div style={{ fontWeight: 600, fontSize: 13 }}>AI 正在分析项目已有章节并生成融合改写方案...</div>
                    <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginTop: 2 }}>
                      {mergeProgressMsg}
                    </div>
                  </div>
                </div>
              )}

              <div style={{ marginTop: 16, display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
                <Button onClick={() => setSaveDocOpen(false)}>取消</Button>
                <Button
                  theme="solid"
                  type="primary"
                  icon={<IconBolt />}
                  loading={mergingPRD}
                  disabled={!saveDocProjId || saveDocList.length === 0 || !saveDocContent.trim()}
                  onClick={handleStartSmartMerge}
                >
                  AI 自动匹配章节并优化改写
                </Button>
              </div>
            </Card>
          )}

          {/* Stage 2: Visual Review of AI-Matched & Rewritten Chapters */}
          {mergeProposal && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
              <Banner
                type="success"
                fullMode={false}
                title={`AI 智能融合方案已生成（命中 ${mergeProposal.updates.length} 章 · 保留原样 ${mergeProposal.skipped_docs.length} 章）`}
                description={mergeProposal.overall_summary}
              />

              {mergeProposal.updates.map((u) => {
                const checked = mergeSelectedIds.includes(u.doc_id);
                const viewMode = mergeViewModeMap[u.doc_id] || 'preview';
                const currentText = mergeEditedMap[u.doc_id] ?? u.updated_content_md;
                return (
                  <Card
                    key={u.doc_id}
                    bodyStyle={{ padding: 14 }}
                    style={{
                      border: checked ? '1.5px solid var(--semi-color-primary)' : '1px solid var(--semi-color-border)',
                      opacity: checked ? 1 : 0.65,
                    }}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: 10, flexWrap: 'wrap', marginBottom: 10 }}>
                      <Space spacing={8} wrap>
                        <Checkbox
                          checked={checked}
                          onChange={(e) => {
                            if (e.target.checked) {
                              setMergeSelectedIds((prev) => Array.from(new Set([...prev, u.doc_id])));
                            } else {
                              setMergeSelectedIds((prev) => prev.filter((id) => id !== u.doc_id));
                            }
                          }}
                        />
                        <strong style={{ fontSize: 14.5 }}>{u.title}</strong>
                        <Tag size="small" color="indigo" type="light">
                          v{u.current_version} → v{u.current_version + 1}
                        </Tag>
                      </Space>
                      <Space spacing={4}>
                        <Button
                          size="small"
                          theme={viewMode === 'preview' ? 'solid' : 'light'}
                          onClick={() => setMergeViewModeMap((m) => ({ ...m, [u.doc_id]: 'preview' }))}
                        >
                          优化后预览
                        </Button>
                        <Button
                          size="small"
                          theme={viewMode === 'compare' ? 'solid' : 'light'}
                          onClick={() => setMergeViewModeMap((m) => ({ ...m, [u.doc_id]: 'compare' }))}
                        >
                          原版对照
                        </Button>
                        <Button
                          size="small"
                          theme={viewMode === 'edit' ? 'solid' : 'light'}
                          onClick={() => setMergeViewModeMap((m) => ({ ...m, [u.doc_id]: 'edit' }))}
                        >
                          微调源码
                        </Button>
                      </Space>
                    </div>

                    {u.reason && (
                      <div style={{ fontSize: 12.5, color: 'var(--semi-color-text-1)', marginBottom: 8 }}>
                        <b>匹配依据：</b>{u.reason}
                      </div>
                    )}

                    {u.changes && u.changes.length > 0 && (
                      <div
                        style={{
                          padding: '8px 12px',
                          borderRadius: 8,
                          background: 'rgba(16, 185, 129, 0.08)',
                          border: '1px solid rgba(16, 185, 129, 0.25)',
                          marginBottom: 12,
                        }}
                      >
                        <div style={{ fontSize: 12, fontWeight: 600, color: '#059669', marginBottom: 4 }}>
                          本次融合变更要点：
                        </div>
                        <ul style={{ margin: 0, paddingLeft: 18, fontSize: 12.5, lineHeight: 1.65 }}>
                          {u.changes.map((c, idx) => (
                            <li key={idx}>{c}</li>
                          ))}
                        </ul>
                      </div>
                    )}

                    {viewMode === 'preview' && (
                      <div
                        style={{
                          padding: '14px 18px',
                          borderRadius: 10,
                          background: 'var(--app-surface-bg)',
                          border: '1px solid var(--app-border)',
                          maxHeight: 340,
                          overflowY: 'auto',
                        }}
                      >
                        <MarkdownView content={currentText} compact />
                      </div>
                    )}

                    {viewMode === 'compare' && (
                      <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10 }}>
                        <div>
                          <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 4, color: 'var(--semi-color-text-2)' }}>
                            原章节内容 (v{u.current_version})
                          </div>
                          <div
                            style={{
                              padding: '12px 14px',
                              borderRadius: 8,
                              background: 'var(--semi-color-fill-0)',
                              border: '1px solid var(--semi-color-border)',
                              maxHeight: 320,
                              overflowY: 'auto',
                            }}
                          >
                            <MarkdownView content={u.original_content_md} compact emptyText="（原章节为空）" />
                          </div>
                        </div>
                        <div>
                          <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 4, color: '#059669' }}>
                            AI 优化改写后 (v{u.current_version + 1})
                          </div>
                          <div
                            style={{
                              padding: '12px 14px',
                              borderRadius: 8,
                              background: 'var(--app-surface-bg)',
                              border: '1px solid rgba(16, 185, 129, 0.4)',
                              maxHeight: 320,
                              overflowY: 'auto',
                            }}
                          >
                            <MarkdownView content={currentText} compact />
                          </div>
                        </div>
                      </div>
                    )}

                    {viewMode === 'edit' && (
                      <TextArea
                        rows={12}
                        value={currentText}
                        onChange={(v) => setMergeEditedMap((m) => ({ ...m, [u.doc_id]: v }))}
                        style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12.5, lineHeight: 1.6 }}
                      />
                    )}
                  </Card>
                );
              })}

              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10 }}>
                <Button onClick={() => setMergeProposal(null)} disabled={applyingMerge}>
                  返回修改沉淀原文
                </Button>
                <Space>
                  <Button onClick={() => setSaveDocOpen(false)} disabled={applyingMerge}>
                    取消
                  </Button>
                  <Button
                    theme="solid"
                    type="primary"
                    icon={<IconTickCircle />}
                    loading={applyingMerge}
                    disabled={mergeSelectedIds.length === 0}
                    onClick={handleApplySmartMerge}
                  >
                    确认写入选中的 {mergeSelectedIds.length} 个章节
                  </Button>
                </Space>
              </div>
            </div>
          )}
        </div>
      </SideSheet>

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
