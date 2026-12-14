import { Alert, Card, Col, Descriptions, Row, Space, Statistic, Table, Tag, Typography } from 'antd'
import { usePoll } from '../hooks'
import type { FlightTask } from '../api'
import { fmtTime, taskStatus } from '../util'

interface Overview {
  version: string
  mqtt: { status: string; connected: number; total: number; brokers: { id: string; name: string; broker_url: string; status: string; error: string }[] }
  counts: Record<string, number>
  lives: number
  tasks: FlightTask[]
  runtime: Record<string, any>
  mcp_url: string
}

const mqttColor: Record<string, string> = { connected: 'success', connecting: 'processing', reconnecting: 'warning', error: 'error', disconnected: 'default' }

export default function Dashboard() {
  const { data } = usePoll<Overview>('/api/overview', 5000)
  const c = data?.counts || {}
  return (
    <>
      <div className="page-header"><h2>概览</h2></div>
      {data && data.mqtt.status !== 'connected' && (
        <Alert style={{ marginBottom: 16 }} type="warning" showIcon
          message={`MQTT 已连接 ${data.mqtt.connected}/${data.mqtt.total}`} description={data.mqtt.brokers.filter((b) => b.status !== 'connected').map((b) => `${b.name}: ${b.status} ${b.error}`).join('；') || '请到「系统配置 → 平台与 MQTT」检查 Broker 配置'} />
      )}
      <Row gutter={16}>
        <Col xs={12} md={6}><Card><Statistic title="机场 在线/总数" value={c.dock_online || 0} suffix={`/ ${c.dock_total || 0}`} /></Card></Col>
        <Col xs={12} md={6}><Card><Statistic title="飞行器 在线/总数" value={c.drone_online || 0} suffix={`/ ${c.drone_total || 0}`} /></Card></Col>
        <Col xs={12} md={6}><Card><Statistic title="进行中的直播" value={data?.lives || 0} /></Card></Col>
        <Col xs={12} md={6}><Card><Statistic title="遥控器 在线/总数" value={c.rc_online || 0} suffix={`/ ${c.rc_total || 0}`} /></Card></Col>
      </Row>
      <Row gutter={16} style={{ marginTop: 16 }}>
        <Col xs={24} lg={10}>
          <Card title="服务状态">
            <Descriptions column={1} size="small">
              <Descriptions.Item label="版本">{data?.version}</Descriptions.Item>
              <Descriptions.Item label="MQTT">
                <Space direction="vertical" size={2}>
                  {data?.mqtt.brokers.map((b) => (
                    <span key={b.id}><Tag color={mqttColor[b.status] || 'default'}>{b.status}</Tag>{b.name} <span className="mono">{b.broker_url}</span></span>
                  ))}
                </Space>
              </Descriptions.Item>
              <Descriptions.Item label="内置 Broker">
                {data?.runtime?.embedded_broker ? <Tag color="blue">启用 {data.runtime.embedded_broker_addr}</Tag> : <Tag>未启用</Tag>}
              </Descriptions.Item>
              <Descriptions.Item label="MCP 地址">
                <Typography.Text copyable className="mono">{data?.mcp_url}</Typography.Text>
              </Descriptions.Item>
            </Descriptions>
          </Card>
        </Col>
        <Col xs={24} lg={14}>
          <Card title="最近任务">
            <Table<FlightTask> size="small" rowKey="flight_id" pagination={false} dataSource={data?.tasks || []}
              columns={[
                { title: '任务', dataIndex: 'name' },
                { title: '机场', dataIndex: 'dock_sn' },
                { title: '状态', dataIndex: 'status', render: (s) => <Tag color={taskStatus[s]?.color}>{taskStatus[s]?.text || s}</Tag> },
                { title: '进度', dataIndex: 'progress', render: (p) => `${p}%` },
                { title: '创建时间', dataIndex: 'created_at', render: fmtTime },
              ]} />
          </Card>
        </Col>
      </Row>
    </>
  )
}
