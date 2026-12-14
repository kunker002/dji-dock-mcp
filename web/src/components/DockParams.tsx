import { useEffect, useState } from 'react'
import { App, Button, Col, Form, InputNumber, Row, Select, Space, Switch, Typography } from 'antd'
import { get, put } from '../api'

const opt = (pairs: [number, string][]) => pairs.map(([value, label]) => ({ value, label }))

export default function DockParams({ sn, onSaved }: { sn: string; onSaved?: () => void }) {
  const [form] = Form.useForm()
  const { message } = App.useApp()
  const [defaults, setDefaults] = useState<any>()
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    get(`/api/devices/${sn}/params`).then((r) => {
      form.setFieldsValue(r.params)
      setDefaults(r.defaults)
    })
  }, [sn, form])
  const save = async () => {
    const v = await form.validateFields()
    setBusy(true)
    try {
      await put(`/api/devices/${sn}/params`, v)
      message.success('已保存')
      onSaved?.()
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setBusy(false)
    }
  }
  const num = (name: string, label: string, min: number, max: number, extra?: string) => (
    <Col span={12}><Form.Item name={name} label={label} extra={extra} rules={[{ required: true }]}><InputNumber min={min} max={max} style={{ width: '100%' }} /></Form.Item></Col>
  )
  return (
    <>
      <Typography.Paragraph type="secondary">创建航线任务、一键起飞（takeoff_to_point）、指点飞行时默认使用以下参数；立即起飞前会按风速、降雨、电量做安全检查。高度均相对机场。</Typography.Paragraph>
      <Form form={form} layout="vertical">
        <Row gutter={12}>
          {num('security_takeoff_height', '安全起飞高度 (m)', 20, 1500)}
          {num('rth_altitude', '返航高度 (m)', 20, 1500)}
          <Col span={12}><Form.Item name="rth_mode" label="返航模式"><Select options={opt([[0, '智能高度'], [1, '设定高度']])} /></Form.Item></Col>
          {num('commander_flight_height', '指点飞行高度 (m)', 2, 3000)}
          <Col span={12}><Form.Item name="commander_flight_mode" label="指点飞行模式"><Select options={opt([[0, '智能高度飞行'], [1, '设定高度飞行']])} /></Form.Item></Col>
          <Col span={12}><Form.Item name="commander_mode_lost_action" label="指点飞行失联动作"><Select options={opt([[0, '继续执行'], [1, '执行遥控器失控动作']])} /></Form.Item></Col>
          <Col span={12}><Form.Item name="rc_lost_action" label="遥控器失控动作"><Select options={opt([[0, '悬停'], [1, '着陆'], [2, '返航']])} /></Form.Item></Col>
          <Col span={12}><Form.Item name="out_of_control_action" label="航线失控动作"><Select options={opt([[0, '返航'], [1, '悬停'], [2, '降落']])} /></Form.Item></Col>
          <Col span={12}><Form.Item name="exit_wayline_when_rc_lost" label="航线中失联"><Select options={opt([[0, '继续执行航线'], [1, '退出航线并执行失控动作']])} /></Form.Item></Col>
          <Col span={12}><Form.Item name="wayline_precision_type" label="航线精度"><Select options={opt([[-1, '不下发（使用航线设置）'], [0, 'GNSS'], [1, '高精度 RTK']])} /></Form.Item></Col>
          {num('max_speed', '指点飞行最大速度 (m/s)', 1, 15)}
          {num('min_battery', '起飞最低电量 (%)', 0, 100, '0 表示不检查')}
          {num('max_wind_speed', '起飞最大风速 (m/s)', 0, 30, '0 表示不检查')}
          {num('max_distance', '最大飞行距离 (m)', 0, 100000, '目标点距机场的水平距离上限，0 表示不限制')}
          {num('max_height', '最大相对高度 (m)', 0, 3000, '目标点相对机场的高度上限，0 表示不限制')}
          <Col span={12}><Form.Item name="block_on_rain" label="降雨时禁止起飞" valuePropName="checked"><Switch /></Form.Item></Col>
          <Col span={12}><Form.Item name="require_idle" label="起飞前要求机场空闲且飞机在舱" valuePropName="checked"><Switch /></Form.Item></Col>
        </Row>
        <Space>
          <Button type="primary" loading={busy} onClick={save}>保存</Button>
          <Button onClick={() => defaults && form.setFieldsValue(defaults)}>恢复默认</Button>
        </Space>
      </Form>
    </>
  )
}
