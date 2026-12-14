import type React from 'react'
import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  App, Badge, Button, Card, Descriptions, Drawer, Empty, Form, Input, Popconfirm, Select, Space, Table, Tabs, Tag, Typography,
} from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import { usePoll } from '../hooks'
import { del, get, post, put, type Camera, type Device, type LiveStream } from '../api'
import { fmtTime, qualityOptions } from '../util'
import Player from '../components/Player'
import JsonView from '../components/JsonView'
import DockParams from '../components/DockParams'

const kindTag: Record<string, React.ReactNode> = {
  dock: <Tag color="blue">机场</Tag>,
  drone: <Tag color="green">飞行器</Tag>,
  rc: <Tag color="purple">遥控器</Tag>,
  other: <Tag>其他</Tag>,
}

const dockActions: { key: string; label: string; danger?: boolean }[] = [
  { key: 'debug_mode_open', label: '开启远程调试' },
  { key: 'debug_mode_close', label: '关闭远程调试' },
  { key: 'cover_open', label: '打开舱盖' },
  { key: 'cover_close', label: '关闭舱盖' },
  { key: 'drone_open', label: '飞行器开机' },
  { key: 'drone_close', label: '飞行器关机' },
  { key: 'charge_open', label: '开始充电' },
  { key: 'charge_close', label: '停止充电' },
  { key: 'supplement_light_open', label: '打开补光灯' },
  { key: 'supplement_light_close', label: '关闭补光灯' },
  { key: 'return_home', label: '一键返航', danger: true },
  { key: 'device_reboot', label: '机场重启', danger: true },
]

function Summary({ d }: { d: Device }) {
  const s = d.summary || {}
  if (!d.summary) return <Typography.Text type="secondary">暂无遥测</Typography.Text>
  if (d.kind === 'dock')
    return (
      <Space size={4} wrap>
        <Tag>{s.mode ?? '-'}</Tag>
        <Tag>舱盖 {s.cover ?? '-'}</Tag>
        <Tag>{s.drone_in_dock ? '飞机在舱' : '飞机不在舱'}</Tag>
        {s.environment_temperature !== undefined && <Tag>{s.environment_temperature}℃</Tag>}
        {s.wind_speed !== undefined && <Tag>风速 {s.wind_speed}m/s</Tag>}
      </Space>
    )
  if (d.kind === 'drone')
    return (
      <Space size={4} wrap>
        <Tag>{s.mode ?? '-'}</Tag>
        {s.battery_percent !== undefined && <Tag>电量 {s.battery_percent}%</Tag>}
        {s.height !== undefined && <Tag>高度 {Number(s.height).toFixed(1)}m</Tag>}
      </Space>
    )
  return null
}

function LivePanel({ sn }: { sn: string }) {
  const { message } = App.useApp()
  const [cams, setCams] = useState<Camera[]>([])
  const [cam, setCam] = useState<string>()
  const [quality, setQuality] = useState(0)
  const [live, setLive] = useState<LiveStream>()
  const [busy, setBusy] = useState(false)
  const [manual, setManual] = useState('')

  const load = () =>
    get<Camera[]>(`/api/devices/${sn}/cameras`).then((c) => {
      setCams(c)
      if (c.length && !cam) setCam(c[0].sn + '|' + c[0].camera_index)
    })
  useEffect(() => {
    load()
    get<LiveStream[]>('/api/live').then((l) => setLive(l.find((x) => x.sn === sn || x.gateway_sn === sn)))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sn])

  const sel = cams.find((c) => c.sn + '|' + c.camera_index === cam)
  const start = async () => {
    if (!sel && !manual) return
    setBusy(true)
    try {
      const body = sel
        ? { sn: sel.sn, camera_index: sel.camera_index, video_index: sel.video_index[0], video_quality: quality }
        : { sn, camera_index: manual, video_quality: quality }
      const l = await post<LiveStream>('/api/live/start', body)
      setLive(l)
      message.success('已下发开始推流')
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setBusy(false)
    }
  }
  const stop = async () => {
    if (!live) return
    setBusy(true)
    try {
      await post('/api/live/stop', { sn: live.video_id })
      setLive(undefined)
      message.success('已停止推流')
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Space direction="vertical" style={{ width: '100%' }}>
      {!cams.length && !live && <Empty description="设备尚未上报可直播相机（live_capacity），可手动填写相机索引" />}
      <Space wrap>
        {cams.length ? (
          <Select style={{ width: 280 }} value={cam} onChange={setCam}
            options={cams.map((c) => ({ value: c.sn + '|' + c.camera_index, label: `${c.sn} / ${c.camera_index}` }))} />
        ) : (
          <Input style={{ width: 280 }} placeholder="相机索引，如 165-0-7 / 81-0-0" value={manual} onChange={(e) => setManual(e.target.value)} />
        )}
        <Select style={{ width: 110 }} value={quality} onChange={setQuality} options={qualityOptions} />
        <Button type="primary" loading={busy} onClick={start}>开始直播</Button>
        <Button danger disabled={!live} loading={busy} onClick={stop}>停止直播</Button>
        <Button icon={<ReloadOutlined />} onClick={load} />
      </Space>
      {live ? (
        <>
          <Typography.Text type="secondary">推流地址：<Typography.Text copyable className="mono">{live.push_url}</Typography.Text></Typography.Text>
          <Player urls={live.play_urls} />
        </>
      ) : sel ? (
        <Card size="small" title="播放地址（开始直播后可用）">
          {Object.entries(sel.play_urls).map(([k, v]) => (
            <div key={k}><Typography.Text type="secondary">{k.toUpperCase()}：</Typography.Text><Typography.Text copyable className="mono">{v}</Typography.Text></div>
          ))}
        </Card>
      ) : null}
    </Space>
  )
}

function ControlPanel({ d }: { d: Device }) {
  const { message, modal } = App.useApp()
  const [busy, setBusy] = useState('')
  const [method, setMethod] = useState('')
  const [data, setData] = useState('{}')
  const [result, setResult] = useState<unknown>()

  const run = (key: string, label: string, danger?: boolean) => {
    const go = async () => {
      setBusy(key)
      try {
        const r = await post(`/api/devices/${d.sn}/control`, { action: key })
        setResult(r)
        message.success(`${label}：设备已接受`)
      } catch (e: any) {
        message.error(`${label}：${e.message}`)
      } finally {
        setBusy('')
      }
    }
    if (danger) modal.confirm({ title: `确认执行「${label}」？`, content: '该操作会让真实设备动作', onOk: go })
    else go()
  }
  const sendRaw = async () => {
    try {
      const r = await post(`/api/devices/${d.sn}/command`, { method, data: JSON.parse(data || '{}') })
      setResult(r)
    } catch (e: any) {
      message.error(e.message)
    }
  }
  return (
    <Space direction="vertical" style={{ width: '100%' }}>
      {d.kind === 'dock' && (
        <Card size="small" title="机场远程调试（多数指令需先开启远程调试）">
          <Space wrap>
            {dockActions.map((a) => (
              <Button key={a.key} danger={a.danger} loading={busy === a.key} onClick={() => run(a.key, a.label, a.danger)}>{a.label}</Button>
            ))}
          </Space>
        </Card>
      )}
      <Card size="small" title="发送原始 services 指令">
        <Space direction="vertical" style={{ width: '100%' }}>
          <Input placeholder="method，如 flighttask_pause" value={method} onChange={(e) => setMethod(e.target.value)} />
          <Input.TextArea rows={3} className="mono" value={data} onChange={(e) => setData(e.target.value)} />
          <Button onClick={sendRaw} disabled={!method}>发送</Button>
        </Space>
      </Card>
      {result !== undefined && <JsonView value={result} />}
    </Space>
  )
}

function DeviceDrawer({ sn, onClose }: { sn?: string; onClose: () => void }) {
  const { data: d } = usePoll<Device>(sn ? `/api/devices/${sn}` : null, 3000)
  const gw = d?.kind === 'dock' ? d.sn : d?.gateway_sn
  return (
    <Drawer width={820} open={!!sn} onClose={onClose} title={d ? `${d.nickname || d.callsign || d.sn} · ${d.model_name}` : sn} destroyOnHidden>
      {d && (
        <Tabs items={[
          {
            key: 'info', label: '概况', children: (
              <Space direction="vertical" style={{ width: '100%' }}>
                <Descriptions bordered size="small" column={2}>
                  <Descriptions.Item label="SN">{d.sn}</Descriptions.Item>
                  <Descriptions.Item label="别名">{d.nickname || '-'}</Descriptions.Item>
                  <Descriptions.Item label="设备名称">{d.callsign || '-'}</Descriptions.Item>
                  <Descriptions.Item label="MQTT Broker">{d.broker_id || '-'}</Descriptions.Item>
                  <Descriptions.Item label="状态">{d.online ? <Badge status="success" text="在线" /> : <Badge status="default" text="离线" />}</Descriptions.Item>
                  <Descriptions.Item label="型号">{d.model_name} ({d.model})</Descriptions.Item>
                  <Descriptions.Item label="网关">{d.gateway_sn}</Descriptions.Item>
                  <Descriptions.Item label="固件">{d.firmware_version || '-'}</Descriptions.Item>
                  <Descriptions.Item label="物模型版本">{d.thing_version || '-'}</Descriptions.Item>
                  <Descriptions.Item label="最近遥测">{fmtTime(d.osd_at)}</Descriptions.Item>
                  <Descriptions.Item label="绑定">{d.bound ? '已绑定' : '未绑定'}</Descriptions.Item>
                </Descriptions>
                <Typography.Title level={5}>遥测摘要</Typography.Title>
                <JsonView value={d.summary || {}} />
              </Space>
            ),
          },
          { key: 'live', label: '直播', children: <LivePanel sn={d.sn} /> },
          ...(d.kind === 'dock' ? [{ key: 'params', label: '安全飞行参数', children: <DockParams sn={d.sn} /> }] : []),
          ...(gw ? [{ key: 'ctl', label: '控制', children: <ControlPanel d={d.kind === 'dock' ? d : { ...d, sn: gw, kind: 'other' as const }} /> }] : []),
          { key: 'osd', label: 'OSD 原始数据', children: <JsonView value={d.osd || {}} /> },
          { key: 'state', label: 'State 原始数据', children: <JsonView value={d.state || {}} /> },
        ]} />
      )}
    </Drawer>
  )
}

export default function Devices() {
  const { message } = App.useApp()
  const [onlineOnly, setOnlineOnly] = useState(false)
  const { data, loading, reload } = usePoll<Device[]>(`/api/devices${onlineOnly ? '?online=1' : ''}`, 5000)
  const [sel, setSel] = useState<string>()
  const [edit, setEdit] = useState<Device>()
  const [paramsOf, setParamsOf] = useState<Device>()
  const nav = useNavigate()
  const [form] = Form.useForm()

  return (
    <>
      <div className="page-header">
        <h2>设备管理</h2>
        <Space>
          <Select value={onlineOnly ? 'on' : 'all'} onChange={(v) => setOnlineOnly(v === 'on')}
            options={[{ value: 'all', label: '全部设备' }, { value: 'on', label: '仅在线' }]} />
          <Button icon={<ReloadOutlined />} onClick={() => reload()}>刷新</Button>
        </Space>
      </div>
      <Card>
        <Table<Device> rowKey="sn" loading={loading && !data} dataSource={data || []}
          columns={[
            { title: '别名', render: (_, d) => <a onClick={() => setSel(d.sn)}>{d.nickname || <Typography.Text type="secondary">未设置</Typography.Text>}</a> },
            { title: '设备名称', dataIndex: 'callsign' },
            { title: 'SN', dataIndex: 'sn', render: (v) => <span className="mono">{v}</span> },
            { title: '类型', dataIndex: 'kind', render: (k) => kindTag[k] },
            { title: '型号', dataIndex: 'model_name' },
            { title: '在线', dataIndex: 'online', render: (o) => (o ? <Badge status="success" text="在线" /> : <Badge status="default" text="离线" />) },
            { title: '实时状态', render: (_, d) => <Summary d={d} /> },
            { title: '网关', dataIndex: 'gateway_sn', render: (v, d) => (v && v !== d.sn ? <span className="mono">{v}</span> : '-') },
            {
              title: '操作', render: (_, d) => (
                <Space>
                  <a onClick={() => setSel(d.sn)}>详情</a>
                  <a onClick={() => { setEdit(d); form.setFieldsValue({ nickname: d.nickname }) }}>设置别名</a>
                  {d.kind === 'dock' && <a onClick={() => setParamsOf(d)}>安全飞行参数</a>}
                  {d.kind === 'dock' && <a onClick={() => nav(`/flight-debug?sn=${encodeURIComponent(d.sn)}`)}>飞行调试</a>}
                  <Popconfirm title="从平台删除该设备记录？（设备再次上线会自动出现）" onConfirm={async () => { await del(`/api/devices/${d.sn}`); reload() }}>
                    <a style={{ color: '#ff4d4f' }}>删除</a>
                  </Popconfirm>
                </Space>
              ),
            },
          ]} />
      </Card>
      <DeviceDrawer sn={sel} onClose={() => setSel(undefined)} />
      <Drawer open={!!paramsOf} title={`安全飞行参数 · ${paramsOf?.nickname || paramsOf?.sn}`} onClose={() => setParamsOf(undefined)} width={560} destroyOnHidden>
        {paramsOf && <DockParams sn={paramsOf.sn} />}
      </Drawer>
      <Drawer open={!!edit} title={`设置别名 · ${edit?.sn}`} onClose={() => setEdit(undefined)} width={400}
        extra={<Button type="primary" onClick={async () => {
          const v = form.getFieldsValue()
          try { await put(`/api/devices/${edit!.sn}`, { nickname: v.nickname }); message.success('已保存'); setEdit(undefined); reload() } catch (e: any) { message.error(e.message) }
        }}>保存</Button>}>
        <Form form={form} layout="vertical"><Form.Item name="nickname" label="别名" extra="别名需唯一，MCP 工具中可直接用别名代替 SN，如「1号机场」"><Input /></Form.Item></Form>
      </Drawer>
    </>
  )
}
