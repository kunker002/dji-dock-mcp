import { Suspense, lazy, useEffect, useState } from 'react'
import { Navigate, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { Avatar, Dropdown, Layout, Menu, Spin, theme } from 'antd'
import {
  ApiOutlined, AlertOutlined, CloudServerOutlined, DashboardOutlined, DatabaseOutlined, LogoutOutlined,
  NodeIndexOutlined, PictureOutlined, EnvironmentOutlined, TeamOutlined, RocketOutlined, ScheduleOutlined, SettingOutlined, UserOutlined, VideoCameraOutlined, KeyOutlined, ProfileOutlined,
} from '@ant-design/icons'
import { TOKEN_KEY, get } from './api'
import Login from './pages/Login'
const Dashboard = lazy(() => import('./pages/Dashboard'))
const Devices = lazy(() => import('./pages/Devices'))
const LiveSettings = lazy(() => import('./pages/LiveSettings'))
const StorageSettings = lazy(() => import('./pages/StorageSettings'))
const PlatformSettings = lazy(() => import('./pages/PlatformSettings'))
const Waylines = lazy(() => import('./pages/Waylines'))
const Tasks = lazy(() => import('./pages/Tasks'))
const Media = lazy(() => import('./pages/Media'))
const Alerts = lazy(() => import('./pages/Alerts'))
const McpPage = lazy(() => import('./pages/Mcp'))
const MapSettings = lazy(() => import('./pages/MapSettings'))
const Places = lazy(() => import('./pages/Places'))
const BrokerPage = lazy(() => import('./pages/Broker'))
const FlightDebug = lazy(() => import('./pages/FlightDebug'))
const Logs = lazy(() => import('./pages/Logs'))
import PasswordModal from './components/PasswordModal'

const { Sider, Header, Content } = Layout

const menu = [
  { key: '/', icon: <DashboardOutlined />, label: '概览' },
  { key: '/devices', icon: <CloudServerOutlined />, label: '设备管理' },
  { key: '/flight-debug', icon: <RocketOutlined />, label: '飞行调试' },
  { key: '/waylines', icon: <NodeIndexOutlined />, label: '航线管理' },
  { key: '/tasks', icon: <ScheduleOutlined />, label: '飞行任务' },
  { key: '/media', icon: <PictureOutlined />, label: '媒体文件' },
  { key: '/alerts', icon: <AlertOutlined />, label: 'HMS 告警' },
  { key: '/places', icon: <EnvironmentOutlined />, label: '地名搜索' },
  {
    key: 'settings', icon: <SettingOutlined />, label: '系统配置', children: [
      { key: '/settings/live', icon: <VideoCameraOutlined />, label: '直播推流' },
      { key: '/settings/storage', icon: <DatabaseOutlined />, label: 'OSS 存储' },
      { key: '/settings/platform', icon: <ApiOutlined />, label: '平台与 MQTT' },
      { key: '/settings/broker', icon: <TeamOutlined />, label: '内置 MQTT' },
      { key: '/settings/map', icon: <EnvironmentOutlined />, label: '高德地图' },
    ],
  },
  { key: '/mcp-service', icon: <KeyOutlined />, label: 'MCP 服务' },
  { key: '/logs', icon: <ProfileOutlined />, label: '事件与审计' },
]

function Shell() {
  const nav = useNavigate()
  const loc = useLocation()
  const [user, setUser] = useState('')
  const [pwOpen, setPwOpen] = useState(false)
  const [collapsed, setCollapsed] = useState(false)
  const { token } = theme.useToken()

  useEffect(() => {
    get<{ username: string }>('/api/me').then((r) => setUser(r.username)).catch(() => {})
  }, [])

  const logout = () => {
    localStorage.removeItem(TOKEN_KEY)
    nav('/login')
  }

  return (
    <Layout style={{ minHeight: '100vh' }}>
      <Sider collapsible collapsed={collapsed} onCollapse={setCollapsed} width={220}>
        <div className="logo">
          <img src="/favicon.svg" alt="" />
          {!collapsed && <span>DJI Dock MCP</span>}
        </div>
        <Menu
          theme="dark"
          mode="inline"
          selectedKeys={[loc.pathname]}
          defaultOpenKeys={['settings']}
          items={menu}
          onClick={(e) => nav(e.key)}
        />
      </Sider>
      <Layout>
        <Header style={{ background: token.colorBgContainer, padding: '0 24px', display: 'flex', justifyContent: 'flex-end', alignItems: 'center' }}>
          <Dropdown
            menu={{
              items: [
                { key: 'pw', icon: <KeyOutlined />, label: '修改密码', onClick: () => setPwOpen(true) },
                { key: 'logout', icon: <LogoutOutlined />, label: '退出登录', onClick: logout },
              ],
            }}
          >
            <span style={{ cursor: 'pointer' }}>
              <Avatar size="small" icon={<UserOutlined />} /> {user}
            </span>
          </Dropdown>
        </Header>
        <Content style={{ margin: 24 }}>
          <Suspense fallback={<Spin style={{ display: 'block', marginTop: 80 }} />}>
          <Routes>
            <Route path="/" element={<Dashboard />} />
            <Route path="/devices" element={<Devices />} />
            <Route path="/flight-debug" element={<FlightDebug />} />
            <Route path="/waylines" element={<Waylines />} />
            <Route path="/tasks" element={<Tasks />} />
            <Route path="/media" element={<Media />} />
            <Route path="/alerts" element={<Alerts />} />
            <Route path="/settings/live" element={<LiveSettings />} />
            <Route path="/settings/storage" element={<StorageSettings />} />
            <Route path="/settings/platform" element={<PlatformSettings />} />
            <Route path="/settings/map" element={<MapSettings />} />
            <Route path="/settings/broker" element={<BrokerPage />} />
            <Route path="/places" element={<Places />} />
            <Route path="/mcp-service" element={<McpPage />} />
            <Route path="/logs" element={<Logs />} />
            <Route path="*" element={<Navigate to="/" />} />
          </Routes>
          </Suspense>
        </Content>
      </Layout>
      <PasswordModal open={pwOpen} onClose={() => setPwOpen(false)} />
    </Layout>
  )
}

export default function App() {
  const authed = !!localStorage.getItem(TOKEN_KEY)
  return (
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route path="/*" element={authed ? <Shell /> : <Navigate to="/login" />} />
    </Routes>
  )
}
