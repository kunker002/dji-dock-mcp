import { Button, Card, Col, Form, Input, InputNumber, Row, Space, Switch, Tag } from 'antd'
import { useSection } from '../components/useSection'
import { usePoll } from '../hooks'

export default function PlatformSettings() {
  const p = useSection('platform')
  const m = useSection('mqtt')
  const { data: ov } = usePoll<any>('/api/overview', 5000)
  return (
    <>
      <div className="page-header"><h2>平台与 MQTT 配置</h2></div>
      <Row gutter={16}>
        <Col xs={24} xl={12}>
          <Card title="上云平台信息" extra={<Button type="primary" loading={p.saving} onClick={p.save}>保存</Button>}>
            <Form form={p.form} layout="vertical">
              <Form.Item name="app_id" label="App ID" extra="在大疆开发者网站创建应用获取"><Input /></Form.Item>
              <Form.Item name="app_key" label="App Key"><Input.Password /></Form.Item>
              <Form.Item name="app_license" label="App License"><Input.Password /></Form.Item>
              <Form.Item name="ntp_server_host" label="NTP 服务器"><Input /></Form.Item>
              <Form.Item name="workspace_id" label="组织 ID / 工作空间 ID" extra="在机场 Pilot 2 绑定界面填写的组织 ID" rules={[{ required: true }]}><Input className="mono" /></Form.Item>
              <Form.Item name="organization_name" label="组织名称"><Input /></Form.Item>
              <Form.Item name="device_binding_code" label="设备绑定码（可选）" extra="留空则不校验"><Input /></Form.Item>
              <Form.Item name="auto_bind" label="自动接受设备绑定" valuePropName="checked"><Switch /></Form.Item>
              <Form.Item name="public_base_url" label="平台对外地址" extra="设备下载航线文件、MCP 客户端访问时使用，如 http://192.168.1.10:8080"><Input className="mono" /></Form.Item>
            </Form>
          </Card>
        </Col>
        <Col xs={24} xl={12}>
          <Card title={<Space>MQTT 连接 {ov && <Tag color={ov.mqtt.status === 'connected' ? 'success' : 'warning'}>{ov.mqtt.status}</Tag>}</Space>}
            extra={<Button type="primary" loading={m.saving} onClick={m.save}>保存并重连</Button>}>
            <Form form={m.form} layout="vertical">
              <Form.Item name="broker_url" label="Broker 地址" rules={[{ required: true }]} extra="tcp://host:1883 / ssl://host:8883 / ws://host:8083/mqtt；使用内置 Broker 时保持 tcp://127.0.0.1:1883">
                <Input className="mono" />
              </Form.Item>
              <Row gutter={12}>
                <Col span={12}><Form.Item name="username" label="平台用户名"><Input /></Form.Item></Col>
                <Col span={12}><Form.Item name="password" label="平台密码"><Input.Password /></Form.Item></Col>
              </Row>
              <Form.Item name="client_id" label="Client ID 前缀"><Input /></Form.Item>
              <Row gutter={12}>
                <Col span={12}><Form.Item name="device_username" label="设备接入用户名" extra="内置 Broker 时，机场使用此账号接入"><Input /></Form.Item></Col>
                <Col span={12}><Form.Item name="device_password" label="设备接入密码"><Input.Password /></Form.Item></Col>
              </Row>
              <Form.Item name="service_timeout_sec" label="指令应答超时(秒)"><InputNumber min={5} max={300} /></Form.Item>
            </Form>
            {ov?.mqtt.error && <Tag color="error">{ov.mqtt.error}</Tag>}
          </Card>
        </Col>
      </Row>
    </>
  )
}
