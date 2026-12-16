import React, { useEffect, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { Button, Divider, Input, TabPane, Tabs, Toast } from '@douyinfe/semi-ui';
import { IconBolt, IconKey, IconTerminal, IconTickCircle, IconUser } from '@douyinfe/semi-icons';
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
  const tagline = cfg?.sider_tagline || '研发自动化中枢';
  const versionText = cfg?.version_label || cfg?.version || 'v1.0';
  const registerEnabled = cfg?.register_enabled === true;

  return (
    <div className="login-shell">
      <div className="login-grid-bg" />

      <div className="login-stage">
        {/* Left Brand & Capabilities Panel */}
        <section className="login-hero">
          <div className="login-status-pill">
            <span className="login-status-dot" />
            <span>{tagline}</span>
            <span style={{ opacity: 0.4 }}>·</span>
            <span style={{ color: '#94a3b8' }}>{versionText}</span>
          </div>

          <div className="login-brand-row">
            <PlatformLogo logo={cfg?.logo} size={54} radius={15} />
            <div>
              <h1 className="login-hero-title">{title}</h1>
              <p className="login-hero-subtitle">{subtitle}</p>
            </div>
          </div>

          <div className="login-feature-list">
            <div className="login-feature-item">
              <span className="login-feature-icon is-blue">
                <IconBolt />
              </span>
              <div>
                <div className="login-feature-title">全景 PRD 与一键拆解开工</div>
                <div className="login-feature-desc">
                  支持文档导入归类与智能会话沉淀，AI 自动拆解带前置依赖的子需求并直通开发看板。
                </div>
              </div>
            </div>

            <div className="login-feature-item">
              <span className="login-feature-icon is-cyan">
                <IconTerminal />
              </span>
              <div>
                <div className="login-feature-title">多端节点隔离与并行交付</div>
                <div className="login-feature-desc">
                  每位研发独占本人执行终端与本机工作区，支持多仓库 Worktree 隔离开发与实时终端接管。
                </div>
              </div>
            </div>

            <div className="login-feature-item">
              <span className="login-feature-icon is-emerald">
                <IconTickCircle />
              </span>
              <div>
                <div className="login-feature-title">自动回归验收与 Token 精准计量</div>
                <div className="login-feature-desc">
                  研发就绪自动拉起测试环境与用例回归，四类缓存分档精确核对每一次模型消耗成本。
                </div>
              </div>
            </div>
          </div>
        </section>

        {/* Right Obsidian Auth Card */}
        <section className="login-card">
          <div className="login-card-mobile-brand">
            <PlatformLogo logo={cfg?.logo} size={42} radius={12} />
            <div>
              <div style={{ fontSize: 18, fontWeight: 700, color: '#f8fafc' }}>{title}</div>
              <div style={{ fontSize: 12, color: '#94a3b8' }}>{subtitle}</div>
            </div>
          </div>

          <div className="login-card-head">
            <div className="login-card-title">{tab === 'register' ? '创建平台账号' : '登录工作台'}</div>
            <div className="login-card-sub">
              {tab === 'register' ? '填写基本信息以加入项目协作' : '使用您的企业账号登录研发控制面'}
            </div>
          </div>

          {registerEnabled ? (
            <Tabs activeKey={tab} onChange={setTab}>
              <TabPane tab="账号登录" itemKey="login">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 15, marginTop: 18 }}>
                  <div>
                    <label className="login-field-label">登录名</label>
                    <Input
                      prefix={<IconUser />}
                      size="large"
                      autoComplete="username"
                      placeholder="请输入登录名"
                      value={username}
                      onChange={setUsername}
                      onEnterPress={handleLogin}
                    />
                  </div>
                  <div>
                    <label className="login-field-label">登录密码</label>
                    <Input
                      prefix={<IconKey />}
                      mode="password"
                      size="large"
                      autoComplete="current-password"
                      placeholder="请输入登录密码"
                      value={password}
                      onChange={setPassword}
                      onEnterPress={handleLogin}
                    />
                  </div>
                  <Button
                    className="login-submit-btn"
                    theme="solid"
                    size="large"
                    block
                    loading={submitting}
                    onClick={handleLogin}
                    style={{ marginTop: 4 }}
                  >
                    立即登录
                  </Button>
                </div>
              </TabPane>

              <TabPane tab="新用户注册" itemKey="register">
                <div style={{ display: 'flex', flexDirection: 'column', gap: 14, marginTop: 18 }}>
                  <div>
                    <label className="login-field-label">登录名</label>
                    <Input size="large" placeholder="3~32 位字母/数字" value={regUsername} onChange={setRegUsername} />
                  </div>
                  <div>
                    <label className="login-field-label">姓名 / 昵称</label>
                    <Input size="large" placeholder="真实姓名或昵称" value={regNickname} onChange={setRegNickname} />
                  </div>
                  <div>
                    <label className="login-field-label">登录密码</label>
                    <Input
                      mode="password"
                      size="large"
                      placeholder="至少 6 位密码"
                      value={regPassword}
                      onChange={setRegPassword}
                      onEnterPress={handleRegister}
                    />
                  </div>
                  <Button
                    className="login-submit-btn"
                    theme="solid"
                    size="large"
                    block
                    loading={submitting}
                    onClick={handleRegister}
                    style={{ marginTop: 4 }}
                  >
                    提交注册
                  </Button>
                </div>
              </TabPane>
            </Tabs>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 16, marginTop: 6 }}>
              <div>
                <label className="login-field-label">登录名</label>
                <Input
                  prefix={<IconUser />}
                  size="large"
                  autoComplete="username"
                  placeholder="请输入登录名"
                  value={username}
                  onChange={setUsername}
                  onEnterPress={handleLogin}
                />
              </div>
              <div>
                <label className="login-field-label">登录密码</label>
                <Input
                  prefix={<IconKey />}
                  mode="password"
                  size="large"
                  autoComplete="current-password"
                  placeholder="请输入登录密码"
                  value={password}
                  onChange={setPassword}
                  onEnterPress={handleLogin}
                />
              </div>
              <Button
                className="login-submit-btn"
                theme="solid"
                size="large"
                block
                loading={submitting}
                onClick={handleLogin}
                style={{ marginTop: 6 }}
              >
                立即登录
              </Button>
            </div>
          )}

          {(cfg?.feishu_oauth_enabled || cfg?.dingtalk_oauth_enabled) && (
            <>
              <Divider margin="20px">企业单点登录</Divider>
              <div style={{ display: 'flex', gap: 10 }}>
                {cfg.feishu_oauth_enabled && (
                  <Button className="login-oauth-btn" block onClick={() => handleOAuth('feishu')}>
                    飞书登录
                  </Button>
                )}
                {cfg.dingtalk_oauth_enabled && (
                  <Button className="login-oauth-btn" block onClick={() => handleOAuth('dingtalk')}>
                    钉钉登录
                  </Button>
                )}
              </div>
            </>
          )}

          <div className="login-card-footer">
            <span>{cfg?.footer_text || '统一身份认证 · 安全连接'}</span>
            <span>{versionText}</span>
          </div>
        </section>
      </div>
    </div>
  );
};
