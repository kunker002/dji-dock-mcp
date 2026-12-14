import { useState } from 'react'
import { App, Button, Card, Form, Input, Modal, Popconfirm, Space, Table, Typography, Upload } from 'antd'
import { InboxOutlined, UploadOutlined } from '@ant-design/icons'
import { usePoll } from '../hooks'
import { TOKEN_KEY, del, type Wayline } from '../api'
import { fmtTime } from '../util'
import TaskModal from '../components/TaskModal'

export default function Waylines() {
  const { data, loading, reload } = usePoll<Wayline[]>('/api/waylines')
  const { message } = App.useApp()
  const [open, setOpen] = useState(false)
  const [file, setFile] = useState<File>()
  const [busy, setBusy] = useState(false)
  const [task, setTask] = useState<string>()
  const [form] = Form.useForm()

  const upload = async () => {
    if (!file) return message.warning('请选择 KMZ 文件')
    const v = form.getFieldsValue()
    const fd = new FormData()
    fd.append('file', file)
    fd.append('name', v.name || '')
    fd.append('remark', v.remark || '')
    setBusy(true)
    try {
      const r = await fetch('/api/waylines', { method: 'POST', body: fd, headers: { Authorization: `Bearer ${localStorage.getItem(TOKEN_KEY)}` } })
      const j = await r.json()
      if (!r.ok) throw new Error(j.error)
      message.success('上传成功')
      setOpen(false)
      setFile(undefined)
      form.resetFields()
      reload()
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <div className="page-header">
        <h2>航线管理</h2>
        <Button type="primary" icon={<UploadOutlined />} onClick={() => setOpen(true)}>上传航线</Button>
      </div>
      <Card>
        <Table<Wayline> rowKey="id" loading={loading} dataSource={data || []}
          columns={[
            { title: '名称', dataIndex: 'name' },
            { title: '文件', dataIndex: 'file_name' },
            { title: 'ID', dataIndex: 'id', render: (v) => <Typography.Text copyable className="mono">{v}</Typography.Text> },
            { title: 'MD5', dataIndex: 'fingerprint', render: (v) => <span className="mono">{v}</span> },
            { title: '大小', dataIndex: 'size', render: (v) => `${(v / 1024).toFixed(1)} KB` },
            { title: '备注', dataIndex: 'remark' },
            { title: '上传时间', dataIndex: 'created_at', render: fmtTime },
            {
              title: '操作', render: (_, w) => (
                <Space>
                  <a onClick={() => setTask(w.id)}>执行任务</a>
                  <a href={`/files/waylines/${w.id}.kmz`}>下载</a>
                  <Popconfirm title="删除该航线？" onConfirm={async () => { await del(`/api/waylines/${w.id}`); reload() }}>
                    <a style={{ color: '#ff4d4f' }}>删除</a>
                  </Popconfirm>
                </Space>
              ),
            },
          ]} />
      </Card>
      <Modal title="上传航线 (KMZ)" open={open} onCancel={() => setOpen(false)} onOk={upload} confirmLoading={busy} destroyOnHidden>
        <Form form={form} layout="vertical">
          <Form.Item label="航线文件">
            <Upload.Dragger accept=".kmz" maxCount={1} beforeUpload={(f) => { setFile(f); return false }} onRemove={() => setFile(undefined)}>
              <p className="ant-upload-drag-icon"><InboxOutlined /></p>
              <p>点击或拖拽 KMZ 航线文件（司空 2 / Pilot 2 导出的 WPML 航线）</p>
            </Upload.Dragger>
          </Form.Item>
          <Form.Item name="name" label="名称"><Input placeholder="默认使用文件名" /></Form.Item>
          <Form.Item name="remark" label="备注"><Input /></Form.Item>
        </Form>
      </Modal>
      <TaskModal open={!!task} wayline={task} onClose={() => setTask(undefined)} />
    </>
  )
}
