import { useState } from 'react'
import { Alert, App, Button, Card, Descriptions, Form, Input, Modal, Popconfirm, Radio, Space, Switch, Table, Tag, Typography } from 'antd'
import { PlusOutlined, ReloadOutlined } from '@ant-design/icons'
import { usePoll } from '../hooks'
import { del, post, put } from '../api'
import { fmtTime } from '../util'

interface MqttUser { id: string; username: string; role: string; allowed_sns: string; enabled: boolean; remark: string; created_at: number; last_login_at: number }
interface Client { client_id: string; username: string; remote: string; listener: string; role: string; connected_at: number }
interface Info { enabled: boolean; tcp_addr?: string; ws_addr?: string; clients?: number }

const roleTag = (r: string) => (r === 'platform' ? <Tag color="purple">平台（全部权限）</Tag> : <Tag color="blue">设备</Tag>)

export default function BrokerPage() {
  const { message } = App.useApp()
  const info = usePoll<Info>('/api/broker', 10000)
  const enabled = info.data?.enabled
  const users = usePoll<MqttUser[]>(enabled ? '/api/broker/users' : null)
  const clients = usePoll<Client[]>(enabled ? '/api/broker/clients' : null, 5000)
  const [edit, setEdit] = useState<Partial<MqttUser> | null>(null)
  const [form] = Form.useForm()
  const role = Form.useWatch('role', form)

  const open = (u?: MqttUser) => {
    setEdit(u || {})
    form.resetFields()
    form.setFieldsValue(u ? { ...u, password: '' } : { role: 'device', enabled: true })
  }
  const save = async () => {
    const v = await form.validateFields()
    try {
      if (edit?.id) await put(`/api/broker/users/${edit.id}`, v)
      else await post('/api/broker/users', v)
      message.success('已保存')
      setEdit(null)
      users.reload()
    } catch (e: any) {
      message.error(e.message)
    }
  }

  if (info.data && !enabled)
    return <Alert type="info" showIcon message="未启用内置 MQTT Broker" description="启动时设置 MQTT_EMBEDDED=true（默认开启）后可在此管理接入账号。" />

  return (
    <>
      <div className="page-header"><h2>内置 MQTT Broker</h2></div>
      <Card>
        <Descriptions size="small" column={3}>
          <Descriptions.Item label="状态"><Tag color="success">运行中</Tag></Descriptions.Item>
          <Descriptions.Item label="TCP 地址"><span className="mono">{info.data?.tcp_addr}</span></Descriptions.Item>
          <Descriptions.Item label="WebSocket">{info.data?.ws_addr ? <span className="mono">{info.data.ws_addr}</span> : '未启用'}</Descriptions.Item>
        </Descriptions>
        <Typography.Text type="secondary">
          机场在 Pilot 2 中填写 <Typography.Text code>tcp://服务器IP{info.data?.tcp_addr}</Typography.Text> 以及下面的账号即可接入。平台自身的连接账号在「平台与 MQTT」中配置，自动拥有全部权限。
        </Typography.Text>
      </Card>

      <Card title="接入账号" style={{ marginTop: 16 }} extra={<Button type="primary" icon={<PlusOutlined />} onClick={() => open()}>新建账号</Button>}>
        <Table<MqttUser> rowKey="id" loading={users.loading} dataSource={users.data || []} pagination={false}
          columns={[
            { title: '用户名', dataIndex: 'username', render: (v) => <span className="mono">{v}</span> },
            { title: '角色', dataIndex: 'role', render: roleTag },
            { title: '允许的设备 SN', dataIndex: 'allowed_sns', render: (v, u) => (u.role === 'platform' ? '-' : v ? v.split(',').map((s: string) => <Tag key={s}>{s}</Tag>) : <Typography.Text type="secondary">不限</Typography.Text>) },
            { title: '启用', dataIndex: 'enabled', render: (v, u) => <Switch size="small" checked={v} onChange={async (c) => { await put(`/api/broker/users/${u.id}`, { ...u, enabled: c, password: '' }); users.reload() }} /> },
            { title: '备注', dataIndex: 'remark' },
            { title: '最近登录', dataIndex: 'last_login_at', render: (v) => (v ? fmtTime(v) : '-') },
            {
              title: '操作', render: (_, u) => (
                <Space>
                  <a onClick={() => open(u)}>编辑</a>
                  <Popconfirm title="删除该账号？使用该账号的设备会立即断开" onConfirm={async () => { await del(`/api/broker/users/${u.id}`); users.reload(); clients.reload() }}>
                    <a style={{ color: '#ff4d4f' }}>删除</a>
                  </Popconfirm>
                </Space>
              ),
            },
          ]} />
      </Card>

      <Card title={`在线客户端（${clients.data?.length ?? 0}）`} style={{ marginTop: 16 }} extra={<Button icon={<ReloadOutlined />} onClick={() => clients.reload()} />}>
        <Table<Client> rowKey="client_id" size="small" dataSource={clients.data || []} pagination={false}
          columns={[
            { title: 'Client ID', dataIndex: 'client_id', render: (v) => <span className="mono">{v}</span> },
            { title: '用户名', dataIndex: 'username' },
            { title: '角色', dataIndex: 'role', render: (r) => (r ? roleTag(r) : '-') },
            { title: '来源地址', dataIndex: 'remote', render: (v) => <span className="mono">{v}</span> },
            { title: '监听', dataIndex: 'listener' },
            { title: '连接时间', dataIndex: 'connected_at', render: (v) => (v ? fmtTime(v) : '-') },
            {
              title: '', render: (_, c) => (
                <Popconfirm title="断开该客户端？" onConfirm={async () => { await post(`/api/broker/clients/${encodeURIComponent(c.client_id)}/kick`); setTimeout(() => clients.reload(), 300) }}>
                  <a style={{ color: '#ff4d4f' }}>踢下线</a>
                </Popconfirm>
              ),
            },
          ]} />
      </Card>

      <Modal title={edit?.id ? `编辑账号 · ${edit.username}` : '新建账号'} open={!!edit} onCancel={() => setEdit(null)} onOk={save} destroyOnHidden>
        <Form form={form} layout="vertical">
          <Form.Item name="username" label="用户名" rules={[{ required: true }]}><Input disabled={!!edit?.id} /></Form.Item>
          <Form.Item name="password" label="密码" rules={edit?.id ? [] : [{ required: true, min: 6 }]} extra={edit?.id ? '留空则不修改；修改后该账号的连接会被断开重连' : undefined}>
            <Input.Password autoComplete="new-password" />
          </Form.Item>
          <Form.Item name="role" label="角色">
            <Radio.Group options={[{ value: 'device', label: '设备（机场 / 遥控器）' }, { value: 'platform', label: '平台（全部主题权限）' }]} />
          </Form.Item>
          {role !== 'platform' && (
            <Form.Item name="allowed_sns" label="允许的设备 SN" extra="多个用逗号分隔；留空表示不限制。限制后该账号只能收发这些网关 SN 的 thing/product/{sn}、sys/product/{sn} 主题">
              <Input.TextArea rows={2} className="mono" />
            </Form.Item>
          )}
          <Form.Item name="enabled" label="启用" valuePropName="checked"><Switch /></Form.Item>
          <Form.Item name="remark" label="备注"><Input /></Form.Item>
        </Form>
      </Modal>
    </>
  )
}
