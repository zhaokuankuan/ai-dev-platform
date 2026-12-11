import React, { useEffect, useRef, useState } from 'react';
import { Avatar, Button, Input, Modal, Space, Toast, Typography } from '@douyinfe/semi-ui';
import { IconTick, IconUpload } from '@douyinfe/semi-icons';
import { api } from '../api/client';
import { PRESET_AVATARS, resolveAvatarSrc } from '../constants/avatars';

export const UserAvatar: React.FC<{
  avatar?: string;
  nickname?: string;
  size?: 'extra-extra-small' | 'extra-small' | 'small' | 'default' | 'medium' | 'large' | 'extra-large';
  className?: string;
}> = ({ avatar, nickname, size = 'small', className }) => {
  const src = resolveAvatarSrc(avatar);
  if (src) {
    return <Avatar size={size} src={src} className={className} alt={nickname || 'avatar'} />;
  }
  return (
    <Avatar size={size} color="blue" className={className}>
      {(nickname || 'U').slice(0, 1)}
    </Avatar>
  );
};

export const AvatarPickerModal: React.FC<{
  visible: boolean;
  currentAvatar?: string;
  currentNickname?: string;
  onCancel: () => void;
  onSaved: () => void;
}> = ({ visible, currentAvatar, currentNickname, onCancel, onSaved }) => {
  const [selected, setSelected] = useState(currentAvatar || '');
  const [nickname, setNickname] = useState(currentNickname || '');
  const [saving, setSaving] = useState(false);
  const fileRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (visible) {
      setSelected(currentAvatar || '');
      setNickname(currentNickname || '');
    }
  }, [visible, currentAvatar, currentNickname]);

  const handleFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (!file.type.startsWith('image/')) {
      Toast.warning('请选择图片文件（PNG / JPG / SVG / WebP）');
      return;
    }
    if (file.size > 150 * 1024) {
      Toast.warning('自定义头像图片请控制在 150KB 以内');
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === 'string') {
        setSelected(reader.result);
      }
    };
    reader.readAsDataURL(file);
    e.target.value = '';
  };

  const handleSave = async () => {
    if (!nickname.trim()) {
      Toast.warning('昵称不能为空');
      return;
    }
    setSaving(true);
    try {
      await api.updateMyProfile({ nickname: nickname.trim(), avatar: selected });
      Toast.success('头像与个人资料已更新');
      onSaved();
      onCancel();
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title="修改个人头像与昵称"
      visible={visible}
      onCancel={onCancel}
      onOk={handleSave}
      confirmLoading={saving}
      width={560}
    >
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
        {/* Live Preview + Nickname */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 16,
            padding: 14,
            borderRadius: 12,
            background: 'var(--app-subtle-bg)',
            border: '1px solid var(--app-border)',
          }}
        >
          <UserAvatar avatar={selected} nickname={nickname} size="large" />
          <div style={{ flex: 1, display: 'flex', flexDirection: 'column', gap: 6 }}>
            <div style={{ fontSize: 12, fontWeight: 600, color: 'var(--semi-color-text-2)' }}>显示昵称</div>
            <Input value={nickname} onChange={setNickname} placeholder="输入你的昵称" maxLength={32} />
          </div>
        </div>

        {/* Built-in Avatar Gallery */}
        <div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 10 }}>
            <Typography.Text strong style={{ fontSize: 13 }}>
              选择内置头像（共 {PRESET_AVATARS.length} 款）
            </Typography.Text>
            <Space spacing={6}>
              <input
                ref={fileRef}
                type="file"
                accept="image/*"
                style={{ display: 'none' }}
                onChange={handleFileChange}
              />
              <Button size="small" theme="light" icon={<IconUpload />} onClick={() => fileRef.current?.click()}>
                上传本地图片
              </Button>
              {selected && (
                <Button size="small" theme="borderless" type="tertiary" onClick={() => setSelected('')}>
                  恢复文字头像
                </Button>
              )}
            </Space>
          </div>

          <div className="avatar-picker-grid">
            {PRESET_AVATARS.map((item) => {
              const active = selected === item.key;
              return (
                <div
                  key={item.id}
                  className={`avatar-picker-tile ${active ? 'is-selected' : ''}`}
                  onClick={() => setSelected(item.key)}
                >
                  <div className="avatar-picker-img-wrap">
                    <img src={item.src} alt={item.label} className="avatar-picker-img" />
                    {active && (
                      <span className="avatar-picker-check">
                        <IconTick size="extra-small" />
                      </span>
                    )}
                  </div>
                  <span className="avatar-picker-label">{item.label}</span>
                </div>
              );
            })}
          </div>
        </div>
      </div>
    </Modal>
  );
};
