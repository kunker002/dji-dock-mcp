import { Card, Table, Tabs } from 'antd'
import { usePoll } from '../hooks'
import { fmtTime } from '../util'

export default function Logs() {
  const ev = usePoll<any[]>('/api/events?limit=200', 5000)
  const au = usePoll<any[]>('/api/audit?limit=200', 10000)
  return (
    <>
      <div className="page-header"><h2>事件与审计</h2></div>
      <Card>
        <Tabs items={[
          {
            key: 'ev', label: '设备事件（内存最近 500 条）', children: (
              <Table size="small" rowKey={(r: any) => `${r.time}-${r.method}-${r.gateway_sn}`} dataSource={ev.data || []}
                expandable={{ expandedRowRender: (r: any) => <pre className="json">{JSON.stringify(r.data, null, 2)}</pre> }}
                columns={[
                  { title: '时间', dataIndex: 'time', render: fmtTime, width: 180 },
                  { title: '网关', dataIndex: 'gateway_sn' },
                  { title: 'Topic', dataIndex: 'topic' },
                  { title: 'Method', dataIndex: 'method', render: (v) => <span className="mono">{v}</span> },
                ]} />
            ),
          },
          {
            key: 'au', label: '指令审计', children: (
              <Table size="small" rowKey="id" dataSource={au.data || []}
                columns={[
                  { title: '时间', dataIndex: 'created_at', render: fmtTime, width: 180 },
                  { title: '来源', dataIndex: 'source' },
                  { title: '操作人', dataIndex: 'actor' },
                  { title: '网关', dataIndex: 'gateway_sn' },
                  { title: 'Method', dataIndex: 'method', render: (v) => <span className="mono">{v}</span> },
                  { title: '参数', dataIndex: 'request', render: (v) => <span className="mono">{v}</span> },
                  { title: '结果', dataIndex: 'result' },
                ]} />
            ),
          },
        ]} />
      </Card>
    </>
  )
}
