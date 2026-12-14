import { Card, Image, Table, Tag, Typography } from 'antd'
import { usePoll } from '../hooks'
import { fmtTime } from '../util'

interface MediaFile {
  id: number
  object_key: string
  name: string
  gateway_sn: string
  flight_id: string
  drone_model_key: string
  payload_model_key: string
  is_original: boolean
  metadata: any
  created_at: number
  url?: string
}

const isImage = (n: string) => /\.(jpe?g|png)$/i.test(n)

export default function Media() {
  const { data, loading } = usePoll<MediaFile[]>('/api/media', 10000)
  return (
    <>
      <div className="page-header"><h2>媒体文件</h2></div>
      <Card>
        <Table<MediaFile> rowKey="id" loading={loading && !data} dataSource={data || []}
          columns={[
            { title: '预览', width: 90, render: (_, m) => (m.url && isImage(m.name) ? <Image src={m.url} width={64} /> : '-') },
            { title: '文件名', dataIndex: 'name', render: (v, m) => (m.url ? <a href={m.url} target="_blank" rel="noreferrer">{v}</a> : v) },
            { title: 'Object Key', dataIndex: 'object_key', render: (v) => <Typography.Text copyable className="mono">{v}</Typography.Text> },
            { title: '机场', dataIndex: 'gateway_sn' },
            { title: '任务', dataIndex: 'flight_id', render: (v) => <span className="mono">{v?.slice(0, 8)}</span> },
            { title: '原图', dataIndex: 'is_original', render: (v) => (v ? <Tag color="blue">原图</Tag> : <Tag>缩略</Tag>) },
            { title: '拍摄位置', render: (_, m) => { const p = m.metadata?.shoot_position; return p ? `${p.lat?.toFixed?.(6)}, ${p.lng?.toFixed?.(6)}` : '-' } },
            { title: '上传时间', dataIndex: 'created_at', render: fmtTime },
          ]} />
      </Card>
    </>
  )
}
