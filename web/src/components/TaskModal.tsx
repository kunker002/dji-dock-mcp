import { useEffect, useState } from 'react'
import { App, DatePicker, Form, InputNumber, Input, Modal, Radio, Select } from 'antd'
import type { Dayjs } from 'dayjs'
import { get, post, type Device, type Wayline } from '../api'

export default function TaskModal({ open, wayline, onClose, onDone }: { open: boolean; wayline?: string; onClose: () => void; onDone?: () => void }) {
  const [form] = Form.useForm()
  const { message } = App.useApp()
  const [docks, setDocks] = useState<Device[]>([])
  const [waylines, setWaylines] = useState<Wayline[]>([])
  const [busy, setBusy] = useState(false)
  const type = Form.useWatch('task_type', form)
  useEffect(() => {
    if (!open) return
    get<Device[]>('/api/devices').then((l) => setDocks(l.filter((d) => d.kind === 'dock')))
    get<Wayline[]>('/api/waylines').then(setWaylines)
    form.setFieldsValue({ wayline_id: wayline, task_type: 0, rth_altitude: 100, out_of_control_action: 0 })
  }, [open, wayline, form])
  const submit = async () => {
    const v = await form.validateFields()
    setBusy(true)
    try {
      await post('/api/tasks', { ...v, execute_time: v.execute_time ? (v.execute_time as Dayjs).valueOf() : 0 })
      message.success(v.task_type === 0 ? '任务已下发，机场即将起飞' : '定时任务已下发')
      onDone?.()
      onClose()
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title="创建飞行任务" open={open} onCancel={onClose} onOk={submit} confirmLoading={busy} okText="下发任务" destroyOnHidden>
      <Form form={form} layout="vertical">
        <Form.Item name="name" label="任务名称"><Input placeholder="可选" /></Form.Item>
        <Form.Item name="dock_sn" label="执行机场" rules={[{ required: true }]}>
          <Select options={docks.map((d) => ({ value: d.sn, label: `${d.callsign || d.nickname || d.sn} (${d.sn})${d.online ? '' : ' · 离线'}`, disabled: !d.online }))} />
        </Form.Item>
        <Form.Item name="wayline_id" label="航线" rules={[{ required: true }]}>
          <Select options={waylines.map((w) => ({ value: w.id, label: w.name }))} />
        </Form.Item>
        <Form.Item name="task_type" label="执行方式">
          <Radio.Group options={[{ value: 0, label: '立即执行' }, { value: 1, label: '定时执行' }]} />
        </Form.Item>
        {type === 1 && (
          <Form.Item name="execute_time" label="执行时间" rules={[{ required: true }]}>
            <DatePicker showTime style={{ width: '100%' }} />
          </Form.Item>
        )}
        <Form.Item name="rth_altitude" label="返航高度(米)"><InputNumber min={20} max={1500} /></Form.Item>
        <Form.Item name="out_of_control_action" label="失控动作">
          <Radio.Group options={[{ value: 0, label: '返航' }, { value: 1, label: '悬停' }, { value: 2, label: '降落' }]} />
        </Form.Item>
      </Form>
    </Modal>
  )
}
