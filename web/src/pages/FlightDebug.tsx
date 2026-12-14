import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import {
  Alert, App, AutoComplete, Badge, Button, Card, Col, Descriptions, Empty, InputNumber, List, Popconfirm, Row, Select, Space, Switch, Table, Tag, Typography,
} from 'antd'
import { CheckCircleFilled, CloseCircleFilled, MinusCircleFilled, ReloadOutlined, RocketOutlined, AimOutlined, HomeOutlined, StopOutlined, SafetyOutlined } from '@ant-design/icons'
import { get, post, type Device } from '../api'
import { usePoll } from '../hooks'
import { fmtTime } from '../util'
import DockParams from '../components/DockParams'
import GimbalPanel from '../components/GimbalPanel'

interface Check { name: string; ok: boolean; detail: string; skip?: boolean }
interface Status {
  dock: Device
  drone?: Device
  params: Record<string, any>
  preflight: Check[]
  events: { time: number; method: string; topic: string; data: any }[]
}
interface Place { name: string; address: string; latitude: number; longitude: number; city?: string; district?: string }

const fmt = (v: any, d = 1) => (typeof v === 'number' ? v.toFixed(d) : v ?? '-')

export default function FlightDebug() {
  const { message } = App.useApp()
  const [params, setParams] = useSearchParams()
  const [docks, setDocks] = useState<Device[]>([])
  const [loaded, setLoaded] = useState(false)
  const sn = params.get('sn') || undefined
  const setSn = (v?: string) => setParams(v ? { sn: v } : {}, { replace: true })
  const { data: st, reload } = usePoll<Status>(sn ? `/api/devices/${sn}/flight-status` : null, 2000)
  const [lat, setLat] = useState<number | null>(null)
  const [lng, setLng] = useState<number | null>(null)
  const [height, setHeight] = useState<number | null>(null)
  const [speed, setSpeed] = useState<number | null>(null)
  const [simulate, setSimulate] = useState(true)
  const [busy, setBusy] = useState('')
  const [kw, setKw] = useState('')
  const [places, setPlaces] = useState<Place[]>([])

  const loadDocks = () => get<Device[]>('/api/devices').then((l) => {
    // 机场是网关设备；kind 判断失败（旧数据）时也把非遥控器的网关列出来
    const ds = l.filter((d) => d.kind === 'dock' || (d.sn === d.gateway_sn && d.kind === 'other'))
    setDocks(ds)
    setLoaded(true)
    if (!sn && ds.length) setSn((ds.find((d) => d.online) || ds[0]).sn)
  }).catch((e) => { setLoaded(true); message.error(e.message) })
  useEffect(() => {
    loadDocks()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const act = async (key: string, label: string, fn: () => Promise<any>) => {
    setBusy(key)
    try {
      await fn()
      message.success(`${label}：已下发`)
      reload(true)
    } catch (e: any) {
      message.error(`${label}：${e.message}`)
    } finally {
      setBusy('')
    }
  }
  const control = (action: string, label: string) => act(action, label, () => post(`/api/devices/${sn}/control`, { action }))
  const needTarget = () => {
    if (lat == null || lng == null) {
      message.warning('请先设置目标点')
      return false
    }
    return true
  }
  const target = () => ({ latitude: lat, longitude: lng, height: height || 0, max_speed: speed || 0 })

  const search = async (v: string) => {
    setKw(v)
    if (v.trim().length < 2) return setPlaces([])
    try {
      setPlaces(await get<Place[]>(`/api/geo/search?keyword=${encodeURIComponent(v)}&limit=8`))
    } catch {
      setPlaces([])
    }
  }
  const setNearDock = (dLat = 0.001, dLng = 0.001) => {
    const s = st?.dock.summary
    if (s?.latitude) {
      setLat(Number((s.latitude + dLat).toFixed(7)))
      setLng(Number((s.longitude + dLng).toFixed(7)))
    }
  }

  const ds = st?.dock.summary || {}
  const rs = st?.drone?.summary || {}
  const allOk = st?.preflight.every((c) => c.ok)

  return (
    <>
      <div className="page-header">
        <h2>飞行调试</h2>
        <Space>
          <Select style={{ width: 320 }} value={sn} onChange={setSn} placeholder={loaded && !docks.length ? '暂无机场，请先让机场接入平台' : '选择机场'}
            showSearch optionFilterProp="label" notFoundContent="暂无机场"
            options={docks.map((d) => ({ value: d.sn, label: `${d.nickname || d.callsign || d.sn}（${d.sn}）${d.online ? '' : ' · 离线'}` }))} />
          <Button icon={<ReloadOutlined />} onClick={() => { loadDocks(); reload() }} />
        </Space>
      </div>
      {!sn ? (
        <Card>
          <Empty description={loaded && !docks.length
            ? <span>还没有机场接入平台。机场在 MQTT 上线并上报 update_topo 后会自动出现在 <Link to="/devices">设备管理</Link> 和这里。</span>
            : '请选择机场'} />
        </Card>
      ) : (
        <Row gutter={16}>
          <Col xs={24} xl={14}>
            <Card title="实时状态" size="small">
              <Row gutter={16}>
                <Col span={12}>
                  <Descriptions size="small" column={1} title={<Space>机场 {st?.dock.online ? <Badge status="success" text="在线" /> : <Badge status="default" text="离线" />}</Space>}>
                    <Descriptions.Item label="状态">{ds.mode ?? '-'}</Descriptions.Item>
                    <Descriptions.Item label="舱盖">{ds.cover ?? '-'}</Descriptions.Item>
                    <Descriptions.Item label="飞机在舱">{ds.drone_in_dock === undefined ? '-' : ds.drone_in_dock ? '是' : '否'}</Descriptions.Item>
                    <Descriptions.Item label="风速 / 降雨">{fmt(ds.wind_speed)} m/s / {ds.rainfall ?? '-'}</Descriptions.Item>
                    <Descriptions.Item label="环境温度">{fmt(ds.environment_temperature)} ℃</Descriptions.Item>
                    <Descriptions.Item label="位置"><span className="mono">{fmt(ds.latitude, 6)}, {fmt(ds.longitude, 6)}</span></Descriptions.Item>
                  </Descriptions>
                </Col>
                <Col span={12}>
                  <Descriptions size="small" column={1} title={<Space>飞行器 {st?.drone ? (st.drone.online ? <Badge status="success" text="在线" /> : <Badge status="default" text="离线" />) : ''}</Space>}>
                    <Descriptions.Item label="SN"><span className="mono">{st?.drone?.sn ?? '-'}</span></Descriptions.Item>
                    <Descriptions.Item label="状态">{rs.mode ?? '-'}</Descriptions.Item>
                    <Descriptions.Item label="电量">{rs.battery_percent ?? ds.drone_charge_state?.capacity_percent ?? '-'}%</Descriptions.Item>
                    <Descriptions.Item label="高度">{fmt(rs.height)} m（椭球高）</Descriptions.Item>
                    <Descriptions.Item label="水平速度">{fmt(rs.horizontal_speed)} m/s</Descriptions.Item>
                    <Descriptions.Item label="位置"><span className="mono">{fmt(rs.latitude, 6)}, {fmt(rs.longitude, 6)}</span></Descriptions.Item>
                  </Descriptions>
                </Col>
              </Row>
            </Card>

            <Card title={<Space><SafetyOutlined />起飞前检查 {st && (allOk ? <Tag color="success">全部通过</Tag> : <Tag color="error">未通过</Tag>)}</Space>} size="small" style={{ marginTop: 16 }}>
              <List size="small" dataSource={st?.preflight || []} renderItem={(c) => (
                <List.Item>
                  <Space>
                    {c.skip ? <MinusCircleFilled style={{ color: '#bfbfbf' }} /> : c.ok ? <CheckCircleFilled style={{ color: '#52c41a' }} /> : <CloseCircleFilled style={{ color: '#ff4d4f' }} />}
                    <b>{c.name}</b>
                    <Typography.Text type="secondary">{c.detail}</Typography.Text>
                  </Space>
                </List.Item>
              )} />
            </Card>

            <Card title="调试操作" size="small" style={{ marginTop: 16 }}>
              <Space direction="vertical" style={{ width: '100%' }}>
                <Space wrap>
                  <AutoComplete style={{ width: 320 }} value={kw} onSearch={search} onChange={setKw}
                    placeholder="搜索地名设置目标点（需配置高德 Key）"
                    options={places.map((p, i) => ({ value: String(i), label: `${p.name}  ${p.district || ''}` }))}
                    onSelect={(v: string) => { const p = places[Number(v)]; setKw(p.name); setLat(p.latitude); setLng(p.longitude) }} />
                  <Button onClick={() => setNearDock()}>机场东北约 140 m</Button>
                </Space>
                <Space wrap>
                  <InputNumber style={{ width: 170 }} addonBefore="纬度" value={lat} onChange={setLat} step={0.0001} />
                  <InputNumber style={{ width: 180 }} addonBefore="经度" value={lng} onChange={setLng} step={0.0001} />
                  <InputNumber style={{ width: 200 }} addonBefore="相对高度" addonAfter="m" min={2} max={3000} value={height} onChange={setHeight}
                    placeholder={String(st?.params.commander_flight_height ?? '')} />
                  <InputNumber style={{ width: 160 }} addonBefore="速度" addonAfter="m/s" min={1} max={15} value={speed} onChange={setSpeed}
                    placeholder={String(st?.params.max_speed ?? '')} />
                </Space>
                <Space>
                  <Switch checked={simulate} onChange={setSimulate} /> 模拟飞行（simulate_mission，飞机不会真实起飞，需 Dock 2/3 支持）
                </Space>
                {!simulate && <Alert type="warning" showIcon message="已关闭模拟飞行：一键起飞会让真实飞行器起飞" />}
                <Space wrap>
                  <Button loading={busy === 'debug_mode_open'} onClick={() => control('debug_mode_open', '开启远程调试')}>开启远程调试</Button>
                  <Button loading={busy === 'debug_mode_close'} onClick={() => control('debug_mode_close', '关闭远程调试')}>关闭远程调试</Button>
                  <Button loading={busy === 'auth'} onClick={() => act('auth', '抢夺飞行控制权', () => post(`/api/devices/${sn}/authority`, {}))}>抢夺飞行控制权</Button>
                </Space>
                <Space wrap>
                  <Popconfirm title={simulate ? '确认模拟起飞？' : '确认真实起飞？飞行器将按安全参数起飞并飞往目标点'} onConfirm={() => needTarget() && act('takeoff', '一键起飞', () => post(`/api/devices/${sn}/takeoff`, { ...target(), simulate }))}>
                    <Button type="primary" danger={!simulate} icon={<RocketOutlined />} loading={busy === 'takeoff'}>一键起飞到目标点</Button>
                  </Popconfirm>
                  <Button icon={<AimOutlined />} loading={busy === 'flyto'} onClick={() => needTarget() && act('flyto', '指点飞行', () => post(`/api/devices/${sn}/flyto`, target()))}>指点飞行</Button>
                  <Button icon={<StopOutlined />} loading={busy === 'flyto-stop'} onClick={() => act('flyto-stop', '停止指点飞行', () => post(`/api/devices/${sn}/flyto-stop`))}>停止指点飞行</Button>
                  <Popconfirm title="确认一键返航？" onConfirm={() => control('return_home', '一键返航')}>
                    <Button icon={<HomeOutlined />} loading={busy === 'return_home'}>一键返航</Button>
                  </Popconfirm>
                  <Button loading={busy === 'return_home_cancel'} onClick={() => control('return_home_cancel', '取消返航')}>取消返航</Button>
                </Space>
              </Space>
            </Card>

            <GimbalPanel sn={sn} target={lat != null && lng != null ? { latitude: lat, longitude: lng } : undefined} />

            <Card title="最近事件" size="small" style={{ marginTop: 16 }}>
              <Table size="small" rowKey={(r) => `${r.time}-${r.method}`} dataSource={st?.events || []} pagination={{ pageSize: 8 }}
                expandable={{ expandedRowRender: (r) => <pre className="json">{JSON.stringify(r.data, null, 2)}</pre> }}
                columns={[
                  { title: '时间', dataIndex: 'time', render: fmtTime, width: 170 },
                  { title: '类型', dataIndex: 'topic', width: 90 },
                  { title: 'Method', dataIndex: 'method', render: (v) => <span className="mono">{v}</span> },
                ]} />
            </Card>
          </Col>
          <Col xs={24} xl={10}>
            <Card title={`安全飞行参数 · ${st?.dock.nickname || st?.dock.callsign || sn}`} size="small">
              <DockParams key={sn} sn={sn} onSaved={() => reload(true)} />
            </Card>
          </Col>
        </Row>
      )}
    </>
  )
}
