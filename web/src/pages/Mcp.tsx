import { useState } from 'react'
import { Alert, App, Button, Card, Col, Form, Input, Modal, Popconfirm, Row, Space, Switch, Table, Tabs, Tag, Typography } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import { useSection } from '../components/useSection'
import { usePoll } from '../hooks'
import { del, post, put } from '../api'
import { fmtTime } from '../util'

interface Key { id: string; name: string; key_prefix: string; enabled: boolean; created_at: number; last_used_at: number }

const tools = [
  ['list_devices', '设备列表与实时状态摘要'],
  ['get_device', '设备详情 / 原始 OSD'],
  ['list_cameras', '可直播相机与播放地址'],
  ['start_live / stop_live', '开始 / 停止直播推流'],
  ['set_live_quality / switch_live_lens', '直播清晰度 / 镜头切换'],
  ['get_live_streams', '当前直播与播放地址'],
  ['dock_control', '机场远程调试（开关舱盖、开关机、重启、返航…）'],
  ['list_waylines', '航线列表'],
  ['create_flight_task', '创建并执行航线任务'],
  ['flight_task_control', '暂停 / 恢复 / 取消 / 返航'],
  ['list_flight_tasks / get_flight_task', '任务状态与进度'],
  ['list_media', '媒体文件与访问链接'],
  ['list_hms_alerts', 'HMS 告警'],
  ['get_recent_events', '最近设备事件'],
  ['get_dock_safety_params', '机场安全飞行参数'],
  ['takeoff_to_point', '一键起飞到经纬度或地名'],
  ['fly_to_point / fly_to_point_stop', '空中指点飞行 / 停止'],
  ['get_flight_status', '机场与飞行器状态、起飞前检查'],
  ['get_payloads', '飞行器相机负载与云台状态'],
  ['camera_control', '云台回中 / 向下 / 微调 / 对准，拍照录像，变焦，分屏'],
  ['search_place', '高德地名 / POI 搜索'],
  ['geocode / reverse_geocode', '地址 ↔ 经纬度'],
  ['get_platform_info', '平台、MQTT、直播、OSS 配置信息'],
  ['send_service_command', '发送任意 services 指令（需开启）'],
]

export default function McpPage() {
  const { form, save, saving, all } = useSection('mcp')
  const { message } = App.useApp()
  const keys = usePoll<Key[]>('/api/mcp-keys')
  const [newKey, setNewKey] = useState<string>()
  const [name, setName] = useState('')
  const [nameOpen, setNameOpen] = useState(false)
  const base = (all?.platform?.public_base_url || location.origin).replace(/\/$/, '')
  const url = `${base}/mcp`
  const sampleKey = newKey || '<YOUR_API_KEY>'

  const create = async () => {
    try {
      const r = await post<{ key: string }>('/api/mcp-keys', { name })
      setNewKey(r.key)
      setNameOpen(false)
      setName('')
      keys.reload()
    } catch (e: any) {
      message.error(e.message)
    }
  }

  const claudeCode = `claude mcp add --transport http dji-dock ${url} --header "Authorization: Bearer ${sampleKey}"`
  const jsonCfg = JSON.stringify({ mcpServers: { 'dji-dock': { type: 'http', url, headers: { Authorization: `Bearer ${sampleKey}` } } } }, null, 2)

  return (
    <>
      <div className="page-header"><h2>MCP 服务</h2><Button type="primary" loading={saving} onClick={save}>保存设置</Button></div>
      <Row gutter={16}>
        <Col xs={24} xl={10}>
          <Card title="服务设置">
            <Form form={form} layout="horizontal" labelCol={{ span: 12 }}>
              <Form.Item name="enabled" label="启用 MCP 服务" valuePropName="checked"><Switch /></Form.Item>
              <Form.Item name="require_key" label="要求 API Key" valuePropName="checked"><Switch /></Form.Item>
              <Form.Item name="allow_control" label="允许控制类工具" valuePropName="checked" extra="关闭后 MCP 只能查询，不能操控设备"><Switch /></Form.Item>
              <Form.Item name="allow_raw_command" label="允许原始指令" valuePropName="checked"><Switch /></Form.Item>
            </Form>
            <Typography.Text type="secondary">Streamable HTTP 地址：</Typography.Text>
            <Typography.Paragraph copyable className="mono">{url}</Typography.Paragraph>
          </Card>
          <Card title="提供的工具" style={{ marginTop: 16 }}>
            {tools.map(([k, v]) => <div key={k} style={{ marginBottom: 6 }}><Typography.Text code>{k}</Typography.Text> {v}</div>)}
          </Card>
        </Col>
        <Col xs={24} xl={14}>
          <Card title="API Key" extra={<Button icon={<PlusOutlined />} onClick={() => setNameOpen(true)}>新建 Key</Button>}>
            {newKey && (
              <Alert style={{ marginBottom: 16 }} type="success" showIcon closable onClose={() => setNewKey(undefined)}
                message="新 Key 仅显示一次，请立即复制保存"
                description={<Typography.Text copyable className="mono">{newKey}</Typography.Text>} />
            )}
            <Table<Key> size="small" rowKey="id" dataSource={keys.data || []} pagination={false}
              columns={[
                { title: '名称', dataIndex: 'name' },
                { title: '前缀', dataIndex: 'key_prefix', render: (v) => <span className="mono">{v}…</span> },
                { title: '状态', dataIndex: 'enabled', render: (v, k) => <Switch size="small" checked={v} onChange={async (c) => { await put(`/api/mcp-keys/${k.id}`, { enabled: c }); keys.reload() }} /> },
                { title: '最近使用', dataIndex: 'last_used_at', render: (v) => (v ? fmtTime(v) : <Tag>未使用</Tag>) },
                { title: '创建', dataIndex: 'created_at', render: fmtTime },
                { title: '', render: (_, k) => <Popconfirm title="删除该 Key？" onConfirm={async () => { await del(`/api/mcp-keys/${k.id}`); keys.reload() }}><a style={{ color: '#ff4d4f' }}>删除</a></Popconfirm> },
              ]} />
          </Card>
          <Card title="客户端接入示例" style={{ marginTop: 16 }}>
            <Tabs items={[
              { key: 'cc', label: 'Claude Code', children: <Typography.Paragraph copyable={{ text: claudeCode }}><pre className="json">{claudeCode}</pre></Typography.Paragraph> },
              { key: 'json', label: 'JSON 配置 (Cursor / Claude Desktop 等)', children: <Typography.Paragraph copyable={{ text: jsonCfg }}><pre className="json">{jsonCfg}</pre></Typography.Paragraph> },
            ]} />
          </Card>
        </Col>
      </Row>
      <Modal title="新建 API Key" open={nameOpen} onCancel={() => setNameOpen(false)} onOk={create} okButtonProps={{ disabled: !name.trim() }}>
        <Space direction="vertical" style={{ width: '100%' }}>
          <Input placeholder="名称，例如 claude-desktop" value={name} onChange={(e) => setName(e.target.value)} />
        </Space>
      </Modal>
    </>
  )
}
