import { Button, Card, Col, Form, Input, InputNumber, Row, Switch, Table, Tag, Tooltip } from 'antd'
import { DeleteOutlined, PlusOutlined } from '@ant-design/icons'
import { useSection } from '../components/useSection'
import { usePoll } from '../hooks'

interface BrokerStatus { id: string; status: string; error: string }

const statusColor: Record<string, string> = { connected: 'success', connecting: 'processing', reconnecting: 'warning', error: 'error' }

export default function PlatformSettings() {
  const p = useSection('platform')
  const m = useSection('mqtt')
  const { data: statuses } = usePoll<BrokerStatus[]>('/api/mqtt/status', 3000)
  const st = (id?: string) => statuses?.find((s) => s.id === id)
  return (
    <>
      <div className="page-header"><h2>平台与 MQTT 配置</h2></div>
      <Card title="MQTT Broker（可配置多个，同时连接，指令自动发往设备所在的 Broker）" extra={<Button type="primary" loading={m.saving} onClick={m.save}>保存并重连</Button>}>
        <Form form={m.form} layout="vertical">
          <Form.List name="brokers">
            {(fields, { add, remove }) => (
              <>
                <Table size="small" pagination={false} rowKey="key" dataSource={fields}
                  columns={[
                    { title: '启用', width: 64, render: (_, f) => <Form.Item noStyle name={[f.name, 'enabled']} valuePropName="checked"><Switch size="small" /></Form.Item> },
                    { title: '名称', width: 150, render: (_, f) => <Form.Item noStyle name={[f.name, 'name']}><Input placeholder="如 深圳站点" /></Form.Item> },
                    { title: '地址', render: (_, f) => <Form.Item noStyle name={[f.name, 'broker_url']} rules={[{ required: true }]}><Input className="mono" placeholder="tcp://host:1883" /></Form.Item> },
                    { title: '用户名', width: 140, render: (_, f) => <Form.Item noStyle name={[f.name, 'username']}><Input /></Form.Item> },
                    { title: '密码', width: 150, render: (_, f) => <Form.Item noStyle name={[f.name, 'password']}><Input.Password /></Form.Item> },
                    { title: 'Client ID 前缀', width: 140, render: (_, f) => <Form.Item noStyle name={[f.name, 'client_id']}><Input /></Form.Item> },
                    {
                      title: '状态', width: 110, render: (_, f) => {
                        const s = st(m.form.getFieldValue(['brokers', f.name, 'id']))
                        return s ? <Tooltip title={s.error}><Tag color={statusColor[s.status]}>{s.status}</Tag></Tooltip> : <Tag>未连接</Tag>
                      },
                    },
                    { title: '', width: 40, render: (_, f) => <Button type="text" danger icon={<DeleteOutlined />} onClick={() => remove(f.name)} /> },
                  ]} />
                <Button style={{ marginTop: 12 }} icon={<PlusOutlined />} onClick={() => add({ enabled: true, name: '', broker_url: 'tcp://', client_id: 'dji-dock-mcp' })}>添加 Broker</Button>
              </>
            )}
          </Form.List>
          <Row gutter={12} style={{ marginTop: 24 }}>
            <Col xs={24} md={8}><Form.Item name="device_username" label="设备接入用户名（内置 Broker）"><Input /></Form.Item></Col>
            <Col xs={24} md={8}><Form.Item name="device_password" label="设备接入密码（内置 Broker）"><Input.Password /></Form.Item></Col>
            <Col xs={24} md={8}><Form.Item name="service_timeout_sec" label="指令应答超时(秒)"><InputNumber min={5} max={300} style={{ width: '100%' }} /></Form.Item></Col>
          </Row>
        </Form>
      </Card>
      <Card title="上云平台信息" style={{ marginTop: 16 }} extra={<Button type="primary" loading={p.saving} onClick={p.save}>保存</Button>}>
        <Form form={p.form} layout="vertical">
          <Row gutter={12}>
            <Col xs={24} md={8}><Form.Item name="app_id" label="App ID" extra="在大疆开发者网站创建应用获取"><Input /></Form.Item></Col>
            <Col xs={24} md={8}><Form.Item name="app_key" label="App Key"><Input.Password /></Form.Item></Col>
            <Col xs={24} md={8}><Form.Item name="app_license" label="App License"><Input.Password /></Form.Item></Col>
            <Col xs={24} md={12}><Form.Item name="workspace_id" label="组织 ID / 工作空间 ID" extra="在机场 Pilot 2 绑定界面填写的组织 ID" rules={[{ required: true }]}><Input className="mono" /></Form.Item></Col>
            <Col xs={24} md={12}><Form.Item name="organization_name" label="组织名称"><Input /></Form.Item></Col>
            <Col xs={24} md={8}><Form.Item name="ntp_server_host" label="NTP 服务器"><Input /></Form.Item></Col>
            <Col xs={24} md={8}><Form.Item name="device_binding_code" label="设备绑定码（可选）" extra="留空则不校验"><Input /></Form.Item></Col>
            <Col xs={24} md={8}><Form.Item name="auto_bind" label="自动接受设备绑定" valuePropName="checked"><Switch /></Form.Item></Col>
            <Col span={24}><Form.Item name="public_base_url" label="平台对外地址" extra="设备下载航线文件、MCP 客户端访问时使用，如 http://192.168.1.10:8080"><Input className="mono" /></Form.Item></Col>
          </Row>
        </Form>
      </Card>
    </>
  )
}
