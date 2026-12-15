import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  Banner,
  Button,
  Card,
  Checkbox,
  Collapsible,
  Dropdown,
  Empty,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  SideSheet,
  Space,
  Spin,
  TabPane,
  Tabs,
  Tag,
  TextArea,
  Toast,
  Tooltip,
  Typography,
} from '@douyinfe/semi-ui';
import {
  IconBolt,
  IconBranch,
  IconChevronLeft,
  IconChevronRight,
  IconComment,
  IconCopy,
  IconDelete,
  IconFile,
  IconLink,
  IconMore,
  IconPlus,
  IconRefresh,
  IconSearch,
  IconSend,
  IconShield,
  IconStop,
  IconTickCircle,
} from '@douyinfe/semi-icons';
import {
  api,
  getStoredToken,
  notifyJobStarted,
  ProjectDoc,
  ProjectItem,
  RequirementItem,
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

const CHAT_STATE_META: Record<string, { label: string; color: 'green' | 'blue' | 'grey' | 'orange' }> = {
  answering: { label: '回答中', color: 'green' },
  querying: { label: '查询中', color: 'blue' },
  idle: { label: '待回复', color: 'orange' },
  ended: { label: '已结束', color: 'grey' },
};

export const SmartChatPage: React.FC = () => {
  const [searchParams, setSearchParams] = useSearchParams();
  const [projects, setProjects] = useState<ProjectItem[]>([]);
  const [channels, setChannels] = useState<ModelChannel[]>([]);
  const [agents, setAgents] = useState<AgentNode[]>([]);
  const [toolModes, setToolModes] = useState<ToolModeDef[]>([]);

  const [tab, setTab] = useState('mine');
  const [leftOpen, setLeftOpen] = useState(true);
  const [rightOpen, setRightOpen] = useState(true);
  const [stateFilter, setStateFilter] = useState<string>('all');
  const [keyword, setKeyword] = useState('');
  const [msgSearch, setMsgSearch] = useState('');
  const [rightTab, setRightTab] = useState<'drafts' | 'edits'>('drafts');
  const [vaultNoticeKeys, setVaultNoticeKeys] = useState<string[]>([]);
  const [chats, setChats] = useState<SmartChatItem[]>([]);
  const [activeId, setActiveId] = useState<number | null>(() => {
    const raw = Number(searchParams.get('chat_id') || 0);
    return raw > 0 ? raw : null;
  });

  // Manual req-edit patch modal
  const [reqEditModalOpen, setReqEditModalOpen] = useState(false);
  const [patchReqs, setPatchReqs] = useState<RequirementItem[]>([]);
  const [patchReqId, setPatchReqId] = useState<number | undefined>(undefined);
  const [patchKind, setPatchKind] = useState<string>('supplement');
  const [patchSummary, setPatchSummary] = useState('');
  const [patchContentMd, setPatchContentMd] = useState('');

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
  const [newChannelId, setNewChannelId] = useState<number | undefined>(undefined);
  const [newModelName, setNewModelName] = useState('');
  const [newToolMode, setNewToolMode] = useState('');
  const [newAgentId, setNewAgentId] = useState('');

  // Share modal
  const [shareOpen, setShareOpen] = useState(false);
  const [shares, setShares] = useState<SmartChatShare[]>([]);

  // Draft edit modal
  const [editDraft, setEditDraft] = useState<SmartChatDraft | null>(null);
  const [editDraftPreview, setEditDraftPreview] = useState(true);
  const [draftsSyncing, setDraftsSyncing] = useState(false);
  const [dupResult, setDupResult] = useState<{ no: number; list: { id: number; title: string; similarity: number }[] } | null>(null);

  // Smart-merge FULL conversation into existing Panorama PRD chapters (visual 2-stage drawer)
  const [saveDocOpen, setSaveDocOpen] = useState(false);
  const [saveDocProjId, setSaveDocProjId] = useState<number | undefined>(undefined);
  const [saveDocList, setSaveDocList] = useState<ProjectDoc[]>([]);
  const [saveDocLoadingList, setSaveDocLoadingList] = useState(false);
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
        case 'drafts_syncing':
          setDraftsSyncing(!!payload?.syncing);
          break;
        case 'drafts_synced':
          setDraftsSyncing(false);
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

    ['user_message', 'step', 'delta', 'ai_message', 'draft_updated', 'drafts_syncing', 'drafts_synced', 'done', 'stopped', 'error'].forEach(bind);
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

  const openCreateModal = () => {
    const defCh = channels.find((c) => c.is_default && c.enabled) || channels.find((c) => c.enabled) || channels[0];
    setNewChannelId(defCh?.id);
    setNewModelName(defCh?.models?.[0] || '');
    setNewOpen(true);
  };

  const handleCreateChat = async () => {
    const created = await v1Api.createSmartChat({
      title: newTitle.trim() || '新智能会话',
      project_ids: newProjIds,
      mode: newMode,
      channel_id: newMode === 'api' ? newChannelId : undefined,
      model_name: newMode === 'api' ? newModelName.trim() || undefined : undefined,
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

  useEffect(() => {
    const qCid = Number(searchParams.get('chat_id') || 0);
    if (qCid > 0 && qCid !== activeId) {
      setActiveId(qCid);
      const next = new URLSearchParams(searchParams);
      next.delete('chat_id');
      setSearchParams(next, { replace: true });
    }
  }, [searchParams]); // eslint-disable-line react-hooks/exhaustive-deps

  const filteredChats = useMemo(() => {
    if (stateFilter === 'all') return chats;
    return chats.filter((c) => (c.state || 'idle') === stateFilter);
  }, [chats, stateFilter]);

  const filteredMessages = useMemo(() => {
    const q = msgSearch.trim().toLowerCase();
    if (!q) return messages;
    return messages.filter(
      (m) =>
        (m.content_md || '').toLowerCase().includes(q) ||
        (m.author_name || '').toLowerCase().includes(q)
    );
  }, [messages, msgSearch]);

  const handleForkAtMessage = async (m: SmartChatMessage) => {
    if (!chat) return;
    try {
      const forked = await v1Api.copySmartChat(chat.id, { up_to_message_id: m.id, up_to_seq: m.seq });
      Toast.success(`已从第 #${m.seq} 条消息分叉出新会话「${forked.title}」`);
      setActiveId(forked.id);
      loadList();
    } catch {
      // handled
    }
  };

  const openCreateReqEditModal = async () => {
    const pid = chatProjIds[0] || projects[0]?.id;
    setPatchReqId(undefined);
    setPatchKind('supplement');
    setPatchSummary('');
    setPatchContentMd('');
    setReqEditModalOpen(true);
    try {
      const res = await api.listRequirements({ project_id: pid, page_size: 100 });
      setPatchReqs(res.items || []);
    } catch {
      setPatchReqs([]);
    }
  };

  const handleCreateReqEdit = async () => {
    if (!chat || !patchReqId || !patchSummary.trim()) {
      Toast.warning('请选择目标已有需求并填写修改摘要');
      return;
    }
    await v1Api.createReqEdit(chat.id, {
      requirement_id: patchReqId,
      kind: patchKind,
      summary: patchSummary.trim(),
      content_md: patchContentMd.trim() || patchSummary.trim(),
    });
    Toast.success('已生成已有需求修改补丁卡');
    setReqEditModalOpen(false);
    setRightTab('edits');
    setRightOpen(true);
    loadDetail(chat.id);
  };

  const handleSend = async () => {
    if (!chat || !inputVal.trim()) return;
    const text = inputVal.trim();
    setInputVal('');
    setSending(true);
    setStreamDelta('');
    setLiveSteps([]);
    setVaultNoticeKeys([]);
    try {
      const res = await v1Api.sendSmartChatMessage(chat.id, text, chat.tool_mode);
      if (res?.vaulted_env_keys && res.vaulted_env_keys.length > 0) {
        setVaultNoticeKeys(res.vaulted_env_keys);
        Toast.warning({
          content: `检测到明文凭据，已自动脱敏并入库至环境变量：${res.vaulted_env_keys.join(', ')}`,
          duration: 6,
        });
      }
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

  const handleEnterDraft = async (d: SmartChatDraft, startDev = false) => {
    if (!chat) return;
    const targetPid = d.project_id || chatProjIds[0] || projects[0]?.id;
    if (!targetPid) {
      Toast.warning('请先创建或关联一个项目');
      return;
    }
    const res = await v1Api.enterDraft(chat.id, d.no, targetPid, { start_dev: startDev });
    if (startDev) {
      if (res.workflow_warning) {
        Toast.warning(`已录入需求 #${res.requirement_id}，但自动启动 AI 开发失败：${res.workflow_warning}`);
      } else {
        Toast.success(`已录入需求 #${res.requirement_id} 并启动 AI 开发！`);
      }
    } else {
      Toast.success(`已正式录入需求 #${res.requirement_id}`);
    }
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

  const openSaveToDoc = async () => {
    if (!chat) return;
    if (messages.filter((m) => m.role === 1 || m.role === 2).length === 0) {
      Toast.warning('当前会话尚无对话内容，请先完成讨论后再沉淀到全景 PRD');
      return;
    }
    const pid = chatProjIds[0] || projects[0]?.id;
    setSaveDocProjId(pid);
    setMergeProposal(null);
    setMergeSelectedIds([]);
    setMergeEditedMap({});
    setMergeViewModeMap({});
    setMergeProgressMsg('');
    setSaveDocOpen(true);
    loadProjectDocsForMerge(pid);
  };

  const handleStartSmartMerge = async () => {
    if (!chat) return;
    if (!saveDocProjId) {
      Toast.warning('请先选择目标项目');
      return;
    }
    if (saveDocList.length === 0) {
      Toast.warning('该项目尚未创建全景 PRD 章节，请先在项目全景文档中创建章节');
      return;
    }
    setMergingPRD(true);
    setMergeProposal(null);
    setMergeProgressMsg('正在全量读取整场对话记录，并提交 AI 自动匹配改写任务...');
    try {
      const ack = await api.planSmartMergeFromChat(saveDocProjId, {
        chat_id: chat.id,
        chat_title: chat.title || '',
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
          Toast.success(`AI 已基于整场对话全量总结并优化 ${prop.updates?.length || 0} 个全景 PRD 章节`);
          return;
        }
        if (j.status === 'failed') {
          Toast.error('AI 全量沉淀失败：' + (j.error_msg || '请重试'));
          return;
        }
      }
      Toast.warning('任务耗时较长，仍在后台运行，可在右上角「后台任务」查看进度');
    } finally {
      setMergingPRD(false);
    }
  };

  const handleTriggerExtractDrafts = async () => {
    if (!chat) return;
    if (messages.filter((m) => m.role === 1 || m.role === 2).length === 0) {
      Toast.warning('请先进行需求对话，再提炼可开发需求');
      return;
    }
    setDraftsSyncing(true);
    try {
      await v1Api.extractDrafts(chat.id);
      Toast.info('AI 正在全量分析左侧对话，实时提炼可直接进入开发阶段的规范需求...');
    } catch {
      setDraftsSyncing(false);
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

  const rightTotalCount = drafts.length + reqEdits.length;
  const hasAnsweringChat = chats.some((c) => c.state === 'answering' || c.state === 'querying');
  const hasDialogueMsgs = messages.some((m) => m.role === 1 || m.role === 2);

  const enabledChannels = useMemo(() => channels.filter((c) => c.enabled !== false), [channels]);
  const activeChannel = useMemo(() => {
    if (!chat) return undefined;
    return (
      enabledChannels.find((c) => c.id === chat.channel_id) ||
      enabledChannels.find((c) => c.is_default) ||
      enabledChannels[0]
    );
  }, [chat, enabledChannels]);
  const activeChannelModels = useMemo(() => {
    const list = [...(activeChannel?.models || [])];
    if (chat?.model_name && !list.includes(chat.model_name)) {
      list.unshift(chat.model_name);
    }
    return list;
  }, [activeChannel, chat?.model_name]);
  const newModalChannel = useMemo(
    () => enabledChannels.find((c) => c.id === newChannelId) || enabledChannels.find((c) => c.is_default) || enabledChannels[0],
    [enabledChannels, newChannelId]
  );

  const openCreateModalWithPreset = (presetTitle = '', presetToolMode = '') => {
    setNewTitle(presetTitle);
    setNewProjIds(projects.length === 1 ? [projects[0].id] : []);
    setNewMode('api');
    const defCh = enabledChannels.find((c) => c.is_default) || enabledChannels[0];
    setNewChannelId(defCh?.id);
    setNewModelName(defCh?.models?.[0] || '');
    setNewToolMode(presetToolMode);
    setNewAgentId(agents[0]?.agent_id || '');
    setNewOpen(true);
  };

  return (
    <div className="smartchat-layout">
      {/* Left Collapsible Sidebar: Chat List (expanded by default) */}
      <div className={`smartchat-panel smartchat-panel-left${leftOpen ? '' : ' is-collapsed'}`}>
        <div className="smartchat-panel-head">
          <Space spacing={8}>
            <span className="smartchat-panel-icon">
              <IconComment size="small" />
            </span>
            <strong style={{ fontSize: 13.5 }}>会话列表</strong>
            <Tag size="small" type="light" color={hasAnsweringChat ? 'green' : 'blue'}>
              {chats.length}
            </Tag>
          </Space>
          <Tooltip content="收起会话列表" position="right">
            <Button
              size="small"
              theme="borderless"
              icon={<IconChevronLeft />}
              aria-label="收起会话列表"
              onClick={() => setLeftOpen(false)}
            />
          </Tooltip>
        </div>
        <div style={{ padding: '10px 10px 8px', borderBottom: '1px solid var(--semi-color-border)' }}>
          <Button block theme="solid" icon={<IconPlus />} onClick={openCreateModal} style={{ marginBottom: 8 }}>
            新建智能会话
          </Button>
          <Input size="small" prefix={<IconSearch />} placeholder="搜索会话标题..." value={keyword} onChange={setKeyword} showClear />
          <Tabs size="small" activeKey={tab} onChange={setTab} style={{ marginTop: 6 }}>
            <TabPane tab="自建" itemKey="mine" />
            <TabPane tab="共享" itemKey="shared" />
            <TabPane tab="存档" itemKey="archived" />
          </Tabs>
          {/* 4-State Filter Pills */}
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, marginTop: 6 }}>
            {[
              { key: 'all', label: `全部 ${chats.length}` },
              { key: 'answering', label: `回答中 ${chats.filter((c) => c.state === 'answering').length}` },
              { key: 'querying', label: `查询中 ${chats.filter((c) => c.state === 'querying').length}` },
              { key: 'idle', label: `待回复 ${chats.filter((c) => !c.state || c.state === 'idle').length}` },
              { key: 'ended', label: `已结束 ${chats.filter((c) => c.state === 'ended').length}` },
            ].map((pill) => (
              <Tag
                key={pill.key}
                size="small"
                color={stateFilter === pill.key ? 'blue' : 'grey'}
                type={stateFilter === pill.key ? 'solid' : 'light'}
                style={{ cursor: 'pointer', fontSize: 11 }}
                onClick={() => setStateFilter(pill.key)}
              >
                {pill.label}
              </Tag>
            ))}
          </div>
        </div>
        <div style={{ flex: 1, overflowY: 'auto', padding: 8 }}>
          {filteredChats.length === 0 ? (
            <div className="smartchat-empty-box">
              <div style={{ fontWeight: 600, color: 'var(--semi-color-text-1)', marginBottom: 4 }}>暂无智能会话</div>
              <div>点击上方「新建智能会话」开始业务讨论与需求沉淀</div>
            </div>
          ) : (
            filteredChats.map((c) => {
              const stInfo = CHAT_STATE_META[c.state || 'idle'];
              return (
                <div
                  key={c.id}
                  className={`smartchat-item${c.id === activeId ? ' is-active' : ''}`}
                  onClick={() => {
                    setActiveId(c.id);
                    setMsgSearch('');
                    setVaultNoticeKeys([]);
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 4 }}>
                    <div style={{ fontWeight: 500, fontSize: 13, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1 }}>
                      {c.title}
                    </div>
                    <div className="smartchat-item-del" onClick={(e) => e.stopPropagation()}>
                      <Popconfirm
                        title={`确认永久删除会话「${c.title}」？`}
                        content="删除后该会话的消息、草稿与分享链接将一并清除，无法恢复。"
                        onConfirm={() => handleDeleteChat(c.id)}
                      >
                        <Button size="small" type="danger" theme="borderless" icon={<IconDelete />} />
                      </Popconfirm>
                    </div>
                  </div>
                  <Space style={{ marginTop: 5 }} spacing={4} wrap>
                    <Tag size="small" color={c.mode === 'cli' ? 'orange' : 'blue'}>
                      {c.mode === 'cli' ? 'CLI节点' : '内置API'}
                    </Tag>
                    {c.mode !== 'cli' && c.model_name && (
                      <Tag size="small" color="cyan" type="light">{c.model_name}</Tag>
                    )}
                    {stInfo && <Tag size="small" color={stInfo.color} type="light">{stInfo.label}</Tag>}
                    {c.tool_mode && <Tag size="small" type="light">{c.tool_mode}</Tag>}
                  </Space>
                </div>
              );
            })
          )}
        </div>
      </div>

      {/* Center: Live SSE Chat Workspace */}
      <div className="smartchat-center">
        {!chat ? (
          <>
            <div className="smartchat-empty-bar">
              <Space spacing={6}>
                {!leftOpen && (
                  <Button size="small" theme="light" icon={<IconComment />} onClick={() => setLeftOpen(true)}>
                    展开会话列表 ({chats.length})
                  </Button>
                )}
                <Typography.Text type="secondary" size="small">
                  AI 智能需求协作工作台
                </Typography.Text>
              </Space>
              <Space spacing={6}>
                {!rightOpen && (
                  <Button size="small" theme="light" icon={<IconFile />} onClick={() => setRightOpen(true)}>
                    展开需求沉淀 ({rightTotalCount})
                  </Button>
                )}
              </Space>
            </div>
            <div className="smartchat-hero">
              <div className="smartchat-hero-icon">
                <IconComment size="extra-large" />
              </div>
              <h2 className="smartchat-hero-title">欢迎使用 SmartChat 智能会话</h2>
              <p className="smartchat-hero-desc">
                围绕业务需求与技术方案开展多轮对话，实时提炼规范的可开发需求草稿，并一键智能归并到项目全景 PRD 文档。
              </p>
              <div className="smartchat-starter-grid">
                <div
                  className="smartchat-starter-card"
                  onClick={() => openCreateModalWithPreset('新功能需求梳理', 'interview')}
                >
                  <div className="smartchat-starter-title">
                    <IconBolt style={{ color: '#2563eb' }} />
                    <span>需求访谈与拆解</span>
                  </div>
                  <div className="smartchat-starter-sub">
                    澄清业务目标、角色流程与异常边界，自动沉淀结构化开发需求。
                  </div>
                </div>
                <div
                  className="smartchat-starter-card"
                  onClick={() => openCreateModalWithPreset('问题排查与修复方案', '')}
                >
                  <div className="smartchat-starter-title">
                    <IconShield style={{ color: '#10b981' }} />
                    <span>报错诊断与排障</span>
                  </div>
                  <div className="smartchat-starter-sub">
                    粘贴异常日志或现象，定位根因并生成可落地的修复补丁与回归项。
                  </div>
                </div>
                <div
                  className="smartchat-starter-card"
                  onClick={() => openCreateModalWithPreset('技术架构与接口评审', '')}
                >
                  <div className="smartchat-starter-title">
                    <IconBranch style={{ color: '#7c3aed' }} />
                    <span>架构与接口评审</span>
                  </div>
                  <div className="smartchat-starter-sub">
                    收敛数据模型、接口契约与多仓库改动范围，直接同步到全景 PRD。
                  </div>
                </div>
              </div>
              <Space spacing={10}>
                <Button theme="solid" size="large" icon={<IconPlus />} onClick={openCreateModal}>
                  新建智能会话
                </Button>
              </Space>
            </div>
          </>
        ) : (
          <>
            {/* Top Bar Row 1: Title + Primary Actions (46px aligned with side panel headers) */}
            <div className="smartchat-panel-head" style={{ padding: '0 14px', gap: 10 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flex: 1 }}>
                {!leftOpen && (
                  <Tooltip content="展开会话列表">
                    <Button
                      size="small"
                      theme="light"
                      icon={<IconComment />}
                      onClick={() => setLeftOpen(true)}
                    >
                      会话 ({chats.length})
                    </Button>
                  </Tooltip>
                )}
                <Tooltip content={chat.title}>
                  <Typography.Title
                    heading={6}
                    style={{ margin: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                  >
                    {chat.title}
                  </Typography.Title>
                </Tooltip>
                <Tooltip content={`当前上下文占用 ${chat.context_percent}%`}>
                  <Tag size="small" color={chat.context_percent >= 80 ? 'orange' : 'grey'} type="light" style={{ flexShrink: 0 }}>
                    上下文 {chat.context_percent}%
                  </Tag>
                </Tooltip>
              </div>
              <Space spacing={6} style={{ flexShrink: 0 }}>
                {projects.length > 0 && (
                  <Button
                    size="small"
                    theme="solid"
                    type="primary"
                    icon={<IconFile />}
                    disabled={messages.filter((m) => m.role === 1 || m.role === 2).length === 0}
                    onClick={openSaveToDoc}
                  >
                    沉淀到全景 PRD
                  </Button>
                )}
                <Button size="small" theme="light" icon={<IconLink />} onClick={openShareModal}>
                  共聊
                </Button>
                <Dropdown
                  trigger="click"
                  position="bottomRight"
                  render={
                    <Dropdown.Menu>
                      <Dropdown.Item
                        onClick={() =>
                          v1Api.toggleSmartChatArchive(chat.id, !chat.archived).then(() => {
                            Toast.success(chat.archived ? '已取消存档' : '已存档');
                            loadList();
                            loadDetail(chat.id);
                          })
                        }
                      >
                        {chat.archived ? '取消存档并恢复' : '存档当前会话'}
                      </Dropdown.Item>
                      <Dropdown.Divider />
                      <Dropdown.Item
                        type="danger"
                        icon={<IconDelete />}
                        onClick={() =>
                          Modal.confirm({
                            title: `确认永久删除会话「${chat.title}」？`,
                            content: '删除后消息、草稿与分享链接将一并清除，无法恢复。',
                            onOk: () => handleDeleteChat(chat.id),
                          })
                        }
                      >
                        删除会话
                      </Dropdown.Item>
                    </Dropdown.Menu>
                  }
                >
                  <Button size="small" theme="borderless" icon={<IconMore />} aria-label="更多操作" />
                </Dropdown>
                {!rightOpen && (
                  <Tooltip content="展开需求沉淀与修改补丁">
                    <Button
                      size="small"
                      theme="light"
                      type="secondary"
                      icon={<IconFile />}
                      onClick={() => setRightOpen(true)}
                    >
                      需求沉淀 ({rightTotalCount})
                    </Button>
                  </Tooltip>
                )}
              </Space>
            </div>

            {/* Top Bar Row 2: Model / Channel / Tool Controls */}
            <div
              style={{
                padding: '7px 14px',
                borderBottom: '1px solid var(--semi-color-border)',
                display: 'flex',
                alignItems: 'center',
                flexWrap: 'wrap',
                gap: 6,
              }}
            >
              <Select
                size="small"
                style={{ width: 102 }}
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
                <>
                  <Select
                    size="small"
                    style={{ width: 136 }}
                    placeholder="选择模型渠道"
                    value={activeChannel?.id}
                    onChange={(v) => {
                      const nextId = Number(v);
                      const nextCh = enabledChannels.find((c) => c.id === nextId);
                      const nextModels = nextCh?.models || [];
                      const nextModel =
                        chat.model_name && nextModels.includes(chat.model_name)
                          ? chat.model_name
                          : nextModels[0] || '';
                      v1Api
                        .updateSmartChatModel(chat.id, { channel_id: nextId, model_name: nextModel })
                        .then(() => {
                          loadDetail(chat.id);
                          loadList();
                        });
                    }}
                    optionList={enabledChannels.map((ch) => ({ value: ch.id, label: ch.name }))}
                  />
                  <Select
                    size="small"
                    style={{ width: 138 }}
                    filter
                    allowCreate
                    placeholder="选择具体模型"
                    value={chat.model_name || activeChannelModels[0] || undefined}
                    onChange={(v) => {
                      const model = String(v || '').trim();
                      v1Api
                        .updateSmartChatModel(chat.id, {
                          channel_id: activeChannel?.id || chat.channel_id,
                          model_name: model,
                        })
                        .then(() => {
                          Toast.success(`已切换模型为 ${model}`);
                          loadDetail(chat.id);
                          loadList();
                        });
                    }}
                    optionList={activeChannelModels.map((m) => ({ value: m, label: m }))}
                  />
                </>
              ) : (
                <Select
                  size="small"
                  style={{ width: 160 }}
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
                style={{ width: 106 }}
                placeholder="工具模式"
                showClear
                value={chat.tool_mode || undefined}
                onChange={async (v) => {
                  if (!v) await v1Api.endSmartChatToolMode(chat.id);
                  else await v1Api.updateSmartChatModel(chat.id, { tool_mode: String(v) });
                  loadDetail(chat.id);
                }}
                optionList={toolModes.map((t) => ({ value: t.key, label: t.name }))}
              />
            </div>

            {/* P0.2: In-Chat Message Search & Secret Auto-Vault Notice */}
            <div
              style={{
                padding: '6px 14px',
                borderBottom: '1px solid var(--semi-color-border)',
                background: 'var(--app-subtle-bg)',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 8,
                flexWrap: 'wrap',
              }}
            >
              <Space spacing={8}>
                <Input
                  size="small"
                  prefix={<IconSearch />}
                  style={{ width: 240 }}
                  placeholder="会话内搜索消息关键词..."
                  showClear
                  value={msgSearch}
                  onChange={setMsgSearch}
                />
                {msgSearch.trim() && (
                  <Tag size="small" color="blue" type="light">
                    命中 {filteredMessages.length} / {messages.length} 条
                  </Tag>
                )}
              </Space>
              <Typography.Text type="tertiary" size="small" style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                <IconShield size="small" />
                明文密码/API Key 发送时自动脱敏并入库托管环境变量
              </Typography.Text>
            </div>

            {vaultNoticeKeys.length > 0 && (
              <Banner
                type="success"
                fullMode={false}
                onClose={() => setVaultNoticeKeys([])}
                description={`敏感凭据已自动脱敏替换为 {{ENV:...}} 并加密入库节点托管环境变量：${vaultNoticeKeys.join('、')}`}
              />
            )}

            {/* Messages Area */}
            <div style={{ flex: 1, overflowY: 'auto', padding: 16 }}>
              {filteredMessages.map((m) => (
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
                    <span>#{m.seq} · {m.author_name || (m.role === 1 ? '我' : 'AI 助手')}</span>
                    {m.via && m.via !== 'web' && <Tag size="small" color="cyan">来自 {m.via}</Tag>}
                    {m.tokens_used > 0 && <span>{m.tokens_used} tokens / ¥{m.cost_cny}</span>}
                    <Tooltip content="保留到本条消息为止的完整上下文，分叉出一条新会话并行探索">
                      <Button
                        size="small"
                        theme="borderless"
                        icon={<IconBranch />}
                        style={{ padding: '0 4px', height: 20, fontSize: 11.5 }}
                        onClick={() => handleForkAtMessage(m)}
                      >
                        从这里 Fork
                      </Button>
                    </Tooltip>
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

      {/* Right Collapsible Panel: Structured Requirement Drafts & Existing-Req Patch Cards (expanded by default) */}
      <div className={`smartchat-panel smartchat-panel-right${rightOpen ? '' : ' is-collapsed'}`}>
        <div className="smartchat-panel-head">
          <Space spacing={8}>
            <span className="smartchat-panel-icon is-purple">
              <IconFile size="small" />
            </span>
            <strong style={{ fontSize: 13.5, whiteSpace: 'nowrap' }}>需求沉淀</strong>
            <Tag size="small" type="light" color={rightTotalCount > 0 ? 'violet' : 'grey'}>
              {rightTotalCount}
            </Tag>
          </Space>
          <Space spacing={4}>
            {chat && rightTab === 'drafts' && (
              <>
                <Button
                  size="small"
                  theme="light"
                  type="primary"
                  icon={<IconBolt />}
                  loading={draftsSyncing}
                  disabled={!hasDialogueMsgs}
                  onClick={handleTriggerExtractDrafts}
                >
                  提炼
                </Button>
                <Button
                  size="small"
                  icon={<IconPlus />}
                  onClick={() =>
                    v1Api
                      .createDraft(chat.id, {
                        project_id: chatProjIds[0] || projects[0]?.id || 0,
                        title: '新开发需求',
                        body_md:
                          '## 1. 需求背景与业务目标\n\n## 2. 功能范围与交互逻辑\n-\n\n## 3. 数据模型与接口约定\n-\n\n## 4. 边界条件与异常处理\n-\n\n## 5. 验收标准（DoD）\n- [ ] ',
                        billing_points: 2,
                        estimated_days: 1,
                      })
                      .then(() => loadDetail(chat.id))
                  }
                >
                  新建
                </Button>
              </>
            )}
            {chat && rightTab === 'edits' && (
              <Button size="small" theme="light" icon={<IconPlus />} onClick={openCreateReqEditModal}>
                新建补丁
              </Button>
            )}
            <Tooltip content="收起需求沉淀" position="left">
              <Button
                size="small"
                theme="borderless"
                icon={<IconChevronRight />}
                aria-label="收起需求沉淀"
                onClick={() => setRightOpen(false)}
              />
            </Tooltip>
          </Space>
        </div>
        <div style={{ padding: '4px 10px 0', borderBottom: '1px solid var(--semi-color-border)' }}>
          <Tabs size="small" activeKey={rightTab} onChange={(k) => setRightTab(k === 'edits' ? 'edits' : 'drafts')}>
            <TabPane tab={`新需求草稿 (${drafts.length})`} itemKey="drafts" />
            <TabPane tab={`修改已有需求 (${reqEdits.length})`} itemKey="edits" />
          </Tabs>
        </div>

        <div style={{ flex: 1, overflowY: 'auto', padding: 10 }}>
          {rightTab === 'drafts' ? (
            <>
              {draftsSyncing && (
                <div
                  style={{
                    marginBottom: 10,
                    padding: '8px 10px',
                    borderRadius: 8,
                    background: 'var(--semi-color-primary-light-default)',
                    border: '1px solid var(--semi-color-primary-light-active)',
                    display: 'flex',
                    alignItems: 'center',
                    gap: 8,
                    fontSize: 12,
                  }}
                >
                  <Spin size="small" />
                  <span>AI 正在实时分析左侧对话，提炼规范的可开发需求...</span>
                </div>
              )}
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
                <div className="smartchat-empty-box">
                  <div style={{ fontWeight: 600, color: 'var(--semi-color-text-1)', marginBottom: 4 }}>暂无结构化需求草稿</div>
                  <div>随左侧对话收敛出明确方案后，AI 将实时提炼可开发需求（也可点击右上角「提炼」）</div>
                </div>
              ) : (
                drafts.map((d) => (
                  <Card key={d.id} shadows="hover" style={{ marginBottom: 10 }} bodyStyle={{ padding: 12 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
                      <Space spacing={4}>
                        <Tag size="small" color={d.status === 2 ? 'green' : d.status === 3 ? 'grey' : 'blue'}>
                          #{d.no} {d.status === 2 ? `已入库 #${d.entered_req_id}` : d.status === 3 ? '已放弃' : '可进入开发'}
                        </Tag>
                        <Tag size="small" color={d.category === 2 ? 'red' : d.category === 4 ? 'teal' : 'indigo'} type="light">
                          {d.category === 2 ? 'Bug修复' : d.category === 4 ? '自动化测试' : '功能开发'}
                        </Tag>
                      </Space>
                      <span style={{ fontSize: 12, color: 'var(--semi-color-text-2)' }}>
                        {d.billing_points}点 / {d.estimated_days}天
                      </span>
                    </div>
                    <div style={{ fontWeight: 600, marginBottom: 6 }}>{d.title}</div>
                    <div style={{ maxHeight: 130, overflow: 'auto', marginTop: 4, padding: '6px 8px', borderRadius: 6, background: 'var(--app-subtle-bg)', border: '1px solid var(--app-border)' }}>
                      <MarkdownView content={d.body_md} compact emptyText="（暂无规格正文）" />
                    </div>
                    {d.status === 1 && (
                      <Space style={{ marginTop: 10 }} wrap>
                        <Button
                          size="small"
                          onClick={() => {
                            setEditDraftPreview(true);
                            setEditDraft(d);
                          }}
                        >
                          查看规格 / 编辑
                        </Button>
                        <Button size="small" onClick={() => handleCheckDup(d)}>查重</Button>
                        <Button size="small" theme="light" type="primary" icon={<IconTickCircle />} onClick={() => handleEnterDraft(d, false)}>
                          正式入库
                        </Button>
                        <Tooltip content="直接入库并立即在您的执行节点上启动 AI 自动化开发">
                          <Button size="small" theme="solid" type="primary" icon={<IconBolt />} onClick={() => handleEnterDraft(d, true)}>
                            入库并开发
                          </Button>
                        </Tooltip>
                        <Button size="small" type="danger" theme="borderless" onClick={() => chat && v1Api.abandonDraft(chat.id, d.no).then(() => loadDetail(chat.id))}>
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
            </>
          ) : (
            <>
              <Banner
                type="info"
                fullMode={false}
                closeIcon={null}
                style={{ marginBottom: 10 }}
                description="讨论对已有需求的变更时，可生成「需求补丁卡」，确认后一键追加到目标需求的补充信息或正文。"
              />
              {reqEdits.length === 0 ? (
                <Empty description="暂无已有需求修改补丁，点击右上角「新建补丁」可把当前会话结论补充到已有需求" style={{ marginTop: 24 }} />
              ) : (
                reqEdits.map((ed) => (
                  <Card key={ed.id} shadows="hover" style={{ marginBottom: 10 }} bodyStyle={{ padding: 12 }}>
                    <Space style={{ marginBottom: 6 }} wrap spacing={4}>
                      <Tag size="small" color="orange">需求 #{ed.requirement_id}</Tag>
                      <Tag size="small" type="light">
                        {ed.kind === 'supplement' ? '追加补充' : ed.kind === 'update_body' ? '更新正文' : ed.kind}
                      </Tag>
                      <Tag size="small" color={ed.status === 2 ? 'green' : ed.status === 3 ? 'grey' : 'blue'}>
                        {ed.status === 2 ? '已应用' : ed.status === 3 ? '已忽略' : '待确认'}
                      </Tag>
                    </Space>
                    <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 4 }}>{ed.summary}</div>
                    {ed.payload_json && (
                      <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', maxHeight: 110, overflow: 'auto', padding: '6px 8px', borderRadius: 6, background: 'var(--app-subtle-bg)' }}>
                        {(() => {
                          try {
                            const parsed = JSON.parse(ed.payload_json);
                            return <MarkdownView content={parsed.content_md || parsed.body_md || ed.payload_json} compact />;
                          } catch {
                            return ed.payload_json;
                          }
                        })()}
                      </div>
                    )}
                    {ed.status === 1 && chat && (
                      <Space style={{ marginTop: 8 }}>
                        <Button
                          size="small"
                          theme="solid"
                          icon={<IconTickCircle />}
                          onClick={() =>
                            v1Api.applyReqEdit(chat.id, ed.no).then(() => {
                              Toast.success(`已将变更应用到需求 #${ed.requirement_id}`);
                              loadDetail(chat.id);
                            })
                          }
                        >
                          一键应用补丁
                        </Button>
                        <Button size="small" onClick={() => v1Api.abandonReqEdit(chat.id, ed.no).then(() => loadDetail(chat.id))}>
                          忽略
                        </Button>
                      </Space>
                    )}
                  </Card>
                ))
              )}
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
          {newMode === 'api' && (
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, width: '100%' }}>
              <div>
                <div style={{ marginBottom: 4 }}>模型渠道</div>
                <Select
                  style={{ width: '100%' }}
                  placeholder="默认模型渠道"
                  value={newModalChannel?.id}
                  onChange={(v) => {
                    const nextId = Number(v);
                    const ch = enabledChannels.find((c) => c.id === nextId);
                    setNewChannelId(nextId);
                    setNewModelName(ch?.models?.[0] || '');
                  }}
                  optionList={enabledChannels.map((ch) => ({ value: ch.id, label: ch.name }))}
                />
              </div>
              <div>
                <div style={{ marginBottom: 4 }}>具体模型</div>
                <Select
                  style={{ width: '100%' }}
                  filter
                  allowCreate
                  placeholder="选择具体模型"
                  value={newModelName || newModalChannel?.models?.[0] || undefined}
                  onChange={(v) => setNewModelName(String(v || ''))}
                  optionList={(newModalChannel?.models || []).map((m) => ({ value: m, label: m }))}
                />
              </div>
            </div>
          )}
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

      {/* Edit / View Structured Requirement Draft Modal */}
      <Modal
        title={editDraft ? `结构化开发需求规格 #${editDraft.no}` : ''}
        visible={!!editDraft}
        onCancel={() => setEditDraft(null)}
        onOk={async () => {
          if (!editDraft || !chat) return;
          await v1Api.updateDraft(chat.id, editDraft.no, editDraft);
          Toast.success('需求规格已保存');
          setEditDraft(null);
          loadDetail(chat.id);
        }}
        okText="保存规格"
        width={760}
        bodyStyle={{ maxHeight: '72vh', overflowY: 'auto' }}
      >
        {editDraft && (
          <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
            <div style={{ width: '100%' }}>
              <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 4 }}>需求标题</div>
              <Input value={editDraft.title} onChange={(v) => setEditDraft({ ...editDraft, title: v })} />
            </div>
            <Space wrap>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>目标项目</div>
                <Select
                  style={{ width: 200 }}
                  value={editDraft.project_id || undefined}
                  onChange={(v) => setEditDraft({ ...editDraft, project_id: Number(v) })}
                  optionList={projects.map((p) => ({ value: p.id, label: p.name }))}
                />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>需求类型</div>
                <Select
                  style={{ width: 130 }}
                  value={editDraft.category || 1}
                  onChange={(v) => setEditDraft({ ...editDraft, category: Number(v) })}
                  optionList={[
                    { value: 1, label: '功能开发' },
                    { value: 2, label: 'Bug修复' },
                    { value: 4, label: '自动化测试' },
                  ]}
                />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>计费点数</div>
                <InputNumber value={editDraft.billing_points} onChange={(v) => setEditDraft({ ...editDraft, billing_points: Number(v) })} />
              </div>
              <div>
                <div style={{ fontSize: 12, marginBottom: 4 }}>预计天数</div>
                <InputNumber value={editDraft.estimated_days} onChange={(v) => setEditDraft({ ...editDraft, estimated_days: Number(v) })} />
              </div>
            </Space>
            <div style={{ width: '100%' }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 6 }}>
                <span style={{ fontSize: 12, fontWeight: 600 }}>标准开发需求规格 (PRD / 验收标准)</span>
                <Button size="small" theme={editDraftPreview ? 'light' : 'solid'} onClick={() => setEditDraftPreview(!editDraftPreview)}>
                  {editDraftPreview ? '编辑 Markdown 源码' : '查看渲染预览'}
                </Button>
              </div>
              {editDraftPreview ? (
                <div
                  style={{
                    padding: '14px 18px',
                    borderRadius: 10,
                    background: 'var(--app-surface-bg)',
                    border: '1px solid var(--app-border)',
                    maxHeight: 360,
                    overflowY: 'auto',
                  }}
                >
                  <MarkdownView content={editDraft.body_md} compact emptyText="（暂无规格正文）" />
                </div>
              ) : (
                <TextArea
                  rows={14}
                  value={editDraft.body_md}
                  onChange={(v) => setEditDraft({ ...editDraft, body_md: v })}
                  style={{ fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 12.5, lineHeight: 1.6 }}
                />
              )}
            </div>
          </Space>
        )}
      </Modal>

      {/* Visual AI Full-Conversation Auto-Match & Rewrite Panorama PRD SideSheet */}
      <SideSheet
        title={
          <Space spacing={10}>
            <span>整场会话全量沉淀到全景 PRD</span>
            <Tag size="small" color="indigo" type="light">
              全量总结 · 规范 PRD 格式 · 自动匹配已有章节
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
                  仅基于项目已有章节自动融合改写，不会在会话中新建章节
                </Typography.Text>
              </div>

              <div>
                <div style={{ fontSize: 12, color: 'var(--semi-color-text-2)', marginBottom: 6 }}>
                  当前项目已有全景 PRD 章节（{saveDocList.length} 章，将由 AI 自动识别归属并按正式 PRD 格式改写）：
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

          {/* Stage 1: Whole-Conversation Scope Summary */}
          {!mergeProposal && (() => {
            const validMsgs = messages.filter((m) => (m.role === 1 || m.role === 2) && m.content_md?.trim());
            const userTurns = validMsgs.filter((m) => m.role === 1).length;
            return (
              <Card
                title={`本场完整会话全量沉淀范围（共 ${userTurns} 轮对话 · ${validMsgs.length} 条消息）`}
                bodyStyle={{ padding: 14 }}
              >
                <Banner
                  type="info"
                  fullMode={false}
                  style={{ marginBottom: 12 }}
                  description="AI 将通读本场会话的全部多轮对话与已提炼需求，剔除中间寒暄与废弃方案，以最终达成一致的产品结论按标准 PRD 规范自动匹配、优化并融合改写到上方已有章节中。"
                />
                <div
                  style={{
                    maxHeight: 340,
                    overflowY: 'auto',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 8,
                    padding: 10,
                    borderRadius: 10,
                    background: 'var(--app-surface-bg)',
                    border: '1px solid var(--app-border)',
                  }}
                >
                  {validMsgs.map((m, idx) => (
                    <div
                      key={m.id || idx}
                      style={{
                        padding: '8px 10px',
                        borderRadius: 8,
                        background: m.role === 1 ? 'var(--semi-color-primary-light-default)' : 'var(--semi-color-fill-0)',
                        fontSize: 12.5,
                      }}
                    >
                      <div style={{ fontWeight: 600, fontSize: 11.5, marginBottom: 3, color: m.role === 1 ? 'var(--semi-color-primary)' : 'var(--semi-color-text-2)' }}>
                        {m.role === 1 ? `用户提问` : `AI 探讨回答`}
                      </div>
                      <div style={{ maxHeight: 90, overflow: 'hidden', textOverflow: 'ellipsis' }}>
                        <MarkdownView content={m.content_md.slice(0, 320) + (m.content_md.length > 320 ? '...' : '')} compact />
                      </div>
                    </div>
                  ))}
                </div>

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
                      <div style={{ fontWeight: 600, fontSize: 13 }}>AI 正在全量总结整场对话并生成标准 PRD 融合改写方案...</div>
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
                    disabled={!saveDocProjId || saveDocList.length === 0 || validMsgs.length === 0}
                    onClick={handleStartSmartMerge}
                  >
                    AI 全量总结并匹配优化全景 PRD
                  </Button>
                </div>
              </Card>
            );
          })()}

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
                  返回查看全量对话范围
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

      {/* Manual Create Existing-Req Patch Modal */}
      <Modal
        title="新建已有需求补充/修改补丁"
        visible={reqEditModalOpen}
        onOk={handleCreateReqEdit}
        onCancel={() => setReqEditModalOpen(false)}
        width={560}
      >
        <Space vertical align="start" style={{ width: '100%' }} spacing="medium">
          <div style={{ width: '100%' }}>
            <div style={{ fontSize: 12, marginBottom: 4 }}>目标已有需求 *</div>
            <Select
              style={{ width: '100%' }}
              filter
              placeholder="选择要补充或修改的已有需求"
              value={patchReqId}
              onChange={(v) => setPatchReqId(Number(v))}
              optionList={patchReqs.map((r) => ({ value: r.id, label: `#${r.id} ${r.title}` }))}
            />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ fontSize: 12, marginBottom: 4 }}>变更方式</div>
            <Select
              style={{ width: '100%' }}
              value={patchKind}
              onChange={(v) => setPatchKind(String(v))}
              optionList={[
                { value: 'supplement', label: '追加为「补充信息」（推荐，AI 开发时优先遵循）' },
                { value: 'update_body', label: '更新需求正文（未锁定需求适用）' },
              ]}
            />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ fontSize: 12, marginBottom: 4 }}>变更摘要 *</div>
            <Input value={patchSummary} onChange={setPatchSummary} placeholder="例如：补充手机号验证码错误 5 次锁定 15 分钟规则" />
          </div>
          <div style={{ width: '100%' }}>
            <div style={{ fontSize: 12, marginBottom: 4 }}>补充详细内容（Markdown）</div>
            <TextArea
              rows={5}
              value={patchContentMd}
              onChange={setPatchContentMd}
              placeholder="输入具体的接口变更、边界约束或验收口径..."
            />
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
