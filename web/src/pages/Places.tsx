import { useEffect, useState } from 'react'
import { App, Button, Card, Col, Form, Input, InputNumber, Modal, Row, Select, Space, Table, Tabs, Typography, Alert } from 'antd'
import { AimOutlined, SearchOutlined } from '@ant-design/icons'
import { get, post, type Device } from '../api'
import JsonView from '../components/JsonView'

interface Place {
  name: string
  address: string
  province?: string
  city?: string
  district?: string
  type?: string
  latitude: number
  longitude: number
  gcj02_latitude: number
  gcj02_longitude: number
  amap_url: string
}

function TakeoffModal({ place, onClose }: { place?: Place; onClose: () => void }) {
  const { message } = App.useApp()
  const [docks, setDocks] = useState<Device[]>([])
  const [form] = Form.useForm()
  const [busy, setBusy] = useState(false)
  const [res, setRes] = useState<unknown>()
  useEffect(() => {
    if (!place) return
    setRes(undefined)
    get<Device[]>('/api/devices').then((l) => setDocks(l.filter((d) => d.kind === 'dock')))
  }, [place])
  const go = async () => {
    const v = await form.validateFields()
    setBusy(true)
    try {
      const r = await post(`/api/devices/${v.dock}/takeoff`, { latitude: place!.latitude, longitude: place!.longitude, height: v.height || 0, max_speed: v.max_speed || 0 })
      setRes(r)
      message.success('起飞指令已下发')
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal open={!!place} title={`一键起飞到「${place?.name}」`} onCancel={onClose} onOk={go} okText="确认起飞" okButtonProps={{ danger: true }} confirmLoading={busy} destroyOnHidden>
      <Alert type="warning" showIcon style={{ marginBottom: 16 }} message="将使用机场的安全起飞参数（安全起飞高度、返航高度、失控动作等），真实设备会起飞。" />
      <Form form={form} layout="vertical">
        <Form.Item name="dock" label="机场" rules={[{ required: true }]}>
          <Select options={docks.map((d) => ({ value: d.sn, label: `${d.nickname || d.callsign || d.sn}${d.online ? '' : '（离线）'}`, disabled: !d.online }))} />
        </Form.Item>
        <Form.Item label="目标点 (WGS-84)"><span className="mono">{place?.latitude}, {place?.longitude}</span></Form.Item>
        <Row gutter={12}>
          <Col span={12}><Form.Item name="height" label="相对机场高度(米)" extra="留空使用机场的指点飞行高度"><InputNumber min={2} max={3000} style={{ width: '100%' }} /></Form.Item></Col>
          <Col span={12}><Form.Item name="max_speed" label="最大速度(m/s)" extra="留空使用机场参数"><InputNumber min={1} max={15} style={{ width: '100%' }} /></Form.Item></Col>
        </Row>
      </Form>
      {res !== undefined && <JsonView value={res} />}
    </Modal>
  )
}

export default function Places() {
  const { message } = App.useApp()
  const [mode, setMode] = useState('search')
  const [kw, setKw] = useState('')
  const [city, setCity] = useState('')
  const [list, setList] = useState<Place[]>([])
  const [loading, setLoading] = useState(false)
  const [lat, setLat] = useState<number | null>(null)
  const [lng, setLng] = useState<number | null>(null)
  const [target, setTarget] = useState<Place>()

  const run = async () => {
    setLoading(true)
    try {
      if (mode === 'regeo') {
        if (lat == null || lng == null) return message.warning('请输入经纬度')
        const p = await get<Place>(`/api/geo/regeo?lat=${lat}&lng=${lng}`)
        setList([p])
      } else {
        if (!kw.trim()) return message.warning('请输入关键字')
        const q = new URLSearchParams(mode === 'search' ? { keyword: kw, city } : { address: kw, city })
        setList(await get<Place[]>(`/api/geo/${mode === 'search' ? 'search' : 'geocode'}?${q}`))
      }
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setLoading(false)
    }
  }

  return (
    <>
      <div className="page-header"><h2>地名搜索</h2></div>
      <Card>
        <Tabs activeKey={mode} onChange={(k) => { setMode(k); setList([]) }} items={[
          { key: 'search', label: '地名 / POI 搜索' },
          { key: 'geocode', label: '地址转经纬度' },
          { key: 'regeo', label: '经纬度转地址' },
        ]} />
        {mode === 'regeo' ? (
          <Space wrap>
            <InputNumber style={{ width: 200 }} placeholder="纬度 WGS-84" value={lat} onChange={setLat} />
            <InputNumber style={{ width: 200 }} placeholder="经度 WGS-84" value={lng} onChange={setLng} />
            <Button type="primary" icon={<SearchOutlined />} loading={loading} onClick={run}>查询</Button>
          </Space>
        ) : (
          <Space wrap>
            <Input style={{ width: 320 }} placeholder={mode === 'search' ? '如 深圳湾公园' : '如 广东省深圳市南山区科技园'} value={kw} onChange={(e) => setKw(e.target.value)} onPressEnter={run} />
            <Input style={{ width: 160 }} placeholder="城市（可选）" value={city} onChange={(e) => setCity(e.target.value)} onPressEnter={run} />
            <Button type="primary" icon={<SearchOutlined />} loading={loading} onClick={run}>搜索</Button>
          </Space>
        )}
        <Table<Place> style={{ marginTop: 16 }} rowKey={(r) => `${r.name}-${r.gcj02_longitude}-${r.gcj02_latitude}`} dataSource={list} loading={loading} pagination={false}
          columns={[
            { title: '名称', dataIndex: 'name', render: (v, r) => <a href={r.amap_url} target="_blank" rel="noreferrer">{v}</a> },
            { title: '地址', render: (_, r) => [r.province, r.city, r.district, r.address].filter(Boolean).join(' ') },
            { title: 'WGS-84（无人机）', render: (_, r) => <Typography.Text copyable className="mono">{`${r.latitude}, ${r.longitude}`}</Typography.Text> },
            { title: 'GCJ-02（高德）', render: (_, r) => <span className="mono">{`${r.gcj02_latitude}, ${r.gcj02_longitude}`}</span> },
            { title: '', width: 120, render: (_, r) => <Button size="small" icon={<AimOutlined />} onClick={() => setTarget(r)}>起飞前往</Button> },
          ]} />
      </Card>
      <TakeoffModal place={target} onClose={() => setTarget(undefined)} />
    </>
  )
}
