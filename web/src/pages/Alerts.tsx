import { useState } from 'react'
import { Card, Select, Table, Tag } from 'antd'
import { usePoll } from '../hooks'
import { fmtTime } from '../util'

const levels: Record<number, { text: string; color: string }> = {
  0: { text: '通知', color: 'blue' },
  1: { text: '提醒', color: 'orange' },
  2: { text: '警告', color: 'red' },
}

export default function Alerts() {
  const [min, setMin] = useState(0)
  const { data, loading } = usePoll<any[]>(`/api/hms?min_level=${min}`, 10000)
  return (
    <>
      <div className="page-header">
        <h2>HMS 健康告警</h2>
        <Select value={min} onChange={setMin} style={{ width: 140 }}
          options={[{ value: 0, label: '全部等级' }, { value: 1, label: '提醒及以上' }, { value: 2, label: '仅警告' }]} />
      </div>
      <Card>
        <Table rowKey="id" loading={loading && !data} dataSource={data || []}
          columns={[
            { title: '时间', dataIndex: 'created_at', render: fmtTime },
            { title: '网关', dataIndex: 'gateway_sn' },
            { title: '等级', dataIndex: 'level', render: (l: number) => <Tag color={levels[l]?.color}>{levels[l]?.text || l}</Tag> },
            { title: '告警码', dataIndex: 'code', render: (v) => <span className="mono">{v}</span> },
            { title: '设备类型', dataIndex: 'device_type' },
            { title: '模块', dataIndex: 'module' },
            { title: '空中', dataIndex: 'in_the_sky', render: (v) => (v ? '是' : '否') },
            { title: '参数', dataIndex: 'args', render: (v) => <span className="mono">{JSON.stringify(v)}</span> },
          ]} />
      </Card>
    </>
  )
}
