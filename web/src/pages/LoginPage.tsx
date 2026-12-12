import React, { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Divider, Input, TabPane, Tabs, Toast, Typography } from '@douyinfe/semi-ui';
import { IconKey, IconUser } from '@douyinfe/semi-icons';
import { api, LoginConfig, setStoredToken } from '../api/client';
import { useAuthStore } from '../stores/authStore';
import { PlatformLogo } from '../components/PlatformLogo';

export const LoginPage: React.FC = () => {
  const navigate = useNavigate();
  const { setUser, setBrand } = useAuthStore();
  const [cfg, setCfg] = useState<LoginConfig | null>(null);
  const [tab, setTab] = useState('login');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [regUsername, setRegUsername] = useState('');
  const [regNickname, setRegNickname] = useState('');
  const [regPassword, setRegPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    api
      .loginConfig()
      .then((c) => {
        setCfg(c);
        setBrand({
          platform_name: c.platform_name,
          subtitle: c.subtitle,
          sider_tagline: c.sider_tagline || '研发自动化中枢',
          logo: c.logo || 'preset:orbit',
          version_label: c.version_label || 'v1.0',
          footer_text: c.footer_text || '',
        });
      })
      .catch(() => {});
  }, [setBrand]);

  const handleLogin = async () => {
    if (!username.trim() || !password) {
      Toast.warning('请输入登录名与密码');
      return;
    }
    setSubmitting(true);
    try {
      const res = await api.login(username.trim(), password);
      setStoredToken(res.token);
      setUser(res.user);
      Toast.success(`欢迎回到${res.user.platform_name || 'AI自动化开发平台'}`);
      navigate('/', { replace: true });
    } catch {
      // handled by interceptor
    } finally {
      setSubmitting(false);
    }
  };

  const handleRegister = async () => {
    if (!regUsername.trim() || regPassword.length < 6) {
      Toast.warning('登录名至少 3 位、密码至少 6 位');
      return;
    }
    setSubmitting(true);
    try {
      await api.register(regUsername.trim(), regNickname.trim(), regPassword);
      Toast.success('注册成功，请登录');
      setUsername(regUsername.trim());
      setPassword(regPassword);
      setTab('login');
    } catch {
      // handled
    } finally {
      setSubmitting(false);
    }
  };

  const handleOAuth = async (provider: 'feishu' | 'dingtalk') => {
    try {
      const res = await api.oauthAuthorize(provider);
      if (res.authorize_url) {
        window.location.href = res.authorize_url;
      }
    } catch {
      // handled
    }
  };

  const title = cfg?.platform_name || 'AI自动化开发平台';
  const subtitle = cfg?.subtitle || '智能项目研发与自动化交付平台';

  return (
    <div className="login-shell">
      <div className="login-card">
        <div style={{ display: 'flex', alignItems: 'center', gap: 14, marginBottom: 8 }}>
          <PlatformLogo logo={cfg?.logo} size={44} radius={12} />
          <div>
            <Typography.Title heading={4} style={{ margin: 0 }}>
              {title}
            </Typography.Title>
            <Typography.Text type="tertiary" size="small">
              {subtitle}
            </Typography.Text>
          </div>
        </div>

        <Tabs activeKey={tab} onChange={setTab} style={{ marginTop: 16 }}>
          <TabPane tab="账号登录" itemKey="login">
            <div style={{ display: 'flex', flexDirection: 'column', gap: 14, marginTop: 14 }}>
              <Input
                prefix={<IconUser />}
                size="large"
                placeholder="请输入登录名"
                value={username}
                onChange={setUsername}
                onEnterPress={handleLogin}
              />
              <Input
                prefix={<IconKey />}
                mode="password"
                size="large"
                placeholder="请输入登录密码"
                value={password}
                onChange={setPassword}
                onEnterPress={handleLogin}
              />
              <Button theme="solid" size="large" block loading={submitting} onClick={handleLogin}>
                立即登录
              </Button>
            </div>
          </TabPane>

          {cfg?.register_enabled !== false && (
            <TabPane tab="新用户注册" itemKey="register">
              <div style={{ display: 'flex', flexDirection: 'column', gap: 14, marginTop: 14 }}>
                <Input size="large" placeholder="登录名（3~32 位）" value={regUsername} onChange={setRegUsername} />
                <Input size="large" placeholder="真实姓名/昵称" value={regNickname} onChange={setRegNickname} />
                <Input
                  mode="password"
                  size="large"
                  placeholder="登录密码（至少 6 位）"
                  value={regPassword}
                  onChange={setRegPassword}
                  onEnterPress={handleRegister}
                />
                <Button theme="solid" size="large" block loading={submitting} onClick={handleRegister}>
                  提交注册
                </Button>
              </div>
            </TabPane>
          )}
        </Tabs>

        {(cfg?.feishu_oauth_enabled || cfg?.dingtalk_oauth_enabled) && (
          <>
            <Divider margin="18px">企业单点登录</Divider>
            <div style={{ display: 'flex', gap: 10 }}>
              {cfg.feishu_oauth_enabled && (
                <Button block onClick={() => handleOAuth('feishu')}>
                  飞书登录
                </Button>
              )}
              {cfg.dingtalk_oauth_enabled && (
                <Button block onClick={() => handleOAuth('dingtalk')}>
                  钉钉登录
                </Button>
              )}
            </div>
          </>
        )}

        <div style={{ marginTop: 22, textAlign: 'center', display: 'flex', flexDirection: 'column', gap: 4 }}>
          {cfg?.footer_text && (
            <Typography.Text type="secondary" size="small">
              {cfg.footer_text}
            </Typography.Text>
          )}
          <Typography.Text type="tertiary" size="small">
            版本 {cfg?.version_label || cfg?.version || 'v1.0'}
          </Typography.Text>
        </div>
      </div>
    </div>
  );
};
