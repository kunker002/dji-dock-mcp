import { useState } from 'react'
import { App, Button, Card, Progress, Space, Table, Tag, Popconfirm } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import { usePoll } from '../hooks'
import { post, type FlightTask } from '../api'
import { fmtTime, taskStatus } from '../util'
import TaskModal from '../components/TaskModal'

export default function Tasks() {
  const { data, loading, reload } = usePoll<FlightTask[]>('/api/tasks', 3000)
  const { message } = App.useApp()
  const [open, setOpen] = useState(false)
  const ctl = async (t: FlightTask, action: string) => {
    try {
      await post('/api/tasks/control', { dock_sn: t.dock_sn, action, flight_ids: [t.flight_id] })
      message.success('指令已下发')
      reload()
    } catch (e: any) {
      message.error(e.message)
    }
  }
  const running = (s: string) => ['sent', 'in_progress', 'paused'].includes(s)
  return (
    <>
      <div className="page-header">
        <h2>飞行任务</h2>
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setOpen(true)}>创建任务</Button>
      </div>
      <Card>
        <Table<FlightTask> rowKey="flight_id" loading={loading && !data} dataSource={data || []}
          columns={[
            { title: '任务', dataIndex: 'name' },
            { title: '机场', dataIndex: 'dock_sn', render: (v) => <span className="mono">{v}</span> },
            { title: '类型', dataIndex: 'task_type', render: (v) => (v === 1 ? '定时' : '立即') },
            { title: '执行时间', dataIndex: 'execute_time', render: fmtTime },
            { title: '状态', dataIndex: 'status', render: (s, t) => <Space direction="vertical" size={0}><Tag color={taskStatus[s]?.color}>{taskStatus[s]?.text || s}</Tag>{t.message && <span style={{ color: '#ff4d4f', fontSize: 12 }}>{t.message}</span>}</Space> },
            { title: '进度', dataIndex: 'progress', width: 160, render: (p) => <Progress percent={p} size="small" /> },
            {
              title: '操作', render: (_, t) => (
                <Space wrap>
                  {running(t.status) && <a onClick={() => ctl(t, 'pause')}>暂停</a>}
                  {t.status === 'paused' && <a onClick={() => ctl(t, 'recovery')}>恢复</a>}
                  {running(t.status) && <Popconfirm title="确认一键返航？" onConfirm={() => ctl(t, 'return_home')}><a>返航</a></Popconfirm>}
                  {t.status === 'prepared' && <Popconfirm title="取消该任务？" onConfirm={() => ctl(t, 'undo')}><a style={{ color: '#ff4d4f' }}>取消</a></Popconfirm>}
                </Space>
              ),
            },
          ]} />
      </Card>
      <TaskModal open={open} onClose={() => setOpen(false)} onDone={reload} />
    </>
  )
}
