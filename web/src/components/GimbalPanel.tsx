import type React from 'react'
import { useState } from 'react'
import { App, Button, Card, Descriptions, InputNumber, Select, Space, Switch, Tooltip, Typography } from 'antd'
import {
  ArrowDownOutlined, ArrowLeftOutlined, ArrowRightOutlined, ArrowUpOutlined, AimOutlined, CameraOutlined,
  VerticalAlignBottomOutlined, VideoCameraOutlined, StopOutlined, ColumnWidthOutlined, LockOutlined,
} from '@ant-design/icons'
import { post } from '../api'
import { usePoll } from '../hooks'

interface Payload {
  payload_index: string
  drone_sn: string
  camera?: Record<string, any>
  gimbal?: Record<string, any>
}

const modeNames: Record<number, string> = { 0: '拍照', 1: '录像', 2: '智能低光', 3: '全景' }
const num = (v: any, d = 1) => (typeof v === 'number' ? v.toFixed(d) : '-')

// 云台与相机控制（DJI 上云 API 负载控制：gimbal_reset / camera_aim / camera_look_at / 拍照录像 / 变焦 / 分屏）
export default function GimbalPanel({ sn, target }: { sn: string; target?: { latitude: number; longitude: number } }) {
  const { message } = App.useApp()
  const { data: payloads } = usePoll<Payload[]>(`/api/devices/${sn}/payloads`, 2000)
  const [sel, setSel] = useState<string>()
  const [lens, setLens] = useState<'wide' | 'zoom' | 'ir'>('wide')
  const [step, setStep] = useState(0.2)
  const [zoom, setZoom] = useState<number | null>(5)
  const [grab, setGrab] = useState(true)
  const [busy, setBusy] = useState('')

  const list = payloads || []
  const idx = sel || list[0]?.payload_index
  const cur = list.find((p) => p.payload_index === idx)

  const send = async (key: string, label: string, body: Record<string, any>) => {
    setBusy(key)
    try {
      await post(`/api/devices/${sn}/camera`, { payload_index: idx, grab_authority: grab, ...body })
      message.success(`${label}：已下发`)
    } catch (e: any) {
      message.error(`${label}失败：${e.message}`)
    } finally {
      setBusy('')
    }
  }
  const btn = (key: string, label: string, body: Record<string, any>, icon?: React.ReactNode, tip?: string) => (
    <Tooltip title={tip}>
      <Button icon={icon} loading={busy === key} disabled={!idx} onClick={() => send(key, label, body)}>{label}</Button>
    </Tooltip>
  )
  const nudge = (dir: string, icon: React.ReactNode, label: string) => (
    <Button icon={icon} loading={busy === `n-${dir}`} disabled={!idx} onClick={() => send(`n-${dir}`, `云台${label}`, { action: 'nudge', direction: dir, step, camera_type: lens })} />
  )

  return (
    <Card title={<Space><CameraOutlined />云台与相机</Space>} size="small" style={{ marginTop: 16 }}
      extra={<Space size={4}><Switch size="small" checked={grab} onChange={setGrab} /><Typography.Text type="secondary">操作前自动抢夺负载控制权</Typography.Text></Space>}>
      <Space direction="vertical" style={{ width: '100%' }}>
        <Space wrap>
          <Select style={{ width: 200 }} value={idx} onChange={setSel} placeholder="飞行器未上线，暂无负载"
            options={list.map((p) => ({ value: p.payload_index, label: `负载 ${p.payload_index}` }))} />
          <Select style={{ width: 120 }} value={lens} onChange={setLens}
            options={[{ value: 'wide', label: '广角' }, { value: 'zoom', label: '变焦' }, { value: 'ir', label: '红外' }]} />
          {btn('grab', '抢夺负载控制权', { action: 'grab', grab_authority: false }, <LockOutlined />, 'payload_authority_grab')}
        </Space>
        {cur && (
          <Descriptions size="small" column={4}>
            <Descriptions.Item label="模式">{modeNames[cur.camera?.camera_mode] ?? '-'}</Descriptions.Item>
            <Descriptions.Item label="录像">{cur.camera?.recording_state === 1 ? <Typography.Text type="danger">录像中</Typography.Text> : '未录像'}</Descriptions.Item>
            <Descriptions.Item label="变焦">{num(cur.camera?.zoom_factor)}x</Descriptions.Item>
            <Descriptions.Item label="云台">俯仰 {num(cur.gimbal?.gimbal_pitch)}° / 偏航 {num(cur.gimbal?.gimbal_yaw)}°</Descriptions.Item>
          </Descriptions>
        )}
        <Space align="start" size={24} wrap>
          <div>
            <Typography.Text type="secondary">方向微调（camera_aim）</Typography.Text>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3, 40px)', gap: 4, marginTop: 6 }}>
              <span />{nudge('up', <ArrowUpOutlined />, '向上')}<span />
              {nudge('left', <ArrowLeftOutlined />, '向左')}
              <Button icon={<AimOutlined />} loading={busy === 'recenter'} disabled={!idx} title="回中"
                onClick={() => send('recenter', '云台回中', { action: 'gimbal_reset', reset_mode: 'recenter' })} />
              {nudge('right', <ArrowRightOutlined />, '向右')}
              <span />{nudge('down', <ArrowDownOutlined />, '向下')}<span />
            </div>
            <Space style={{ marginTop: 6 }}>
              <Typography.Text type="secondary">步长</Typography.Text>
              <InputNumber size="small" min={0.05} max={0.5} step={0.05} value={step} onChange={(v) => setStep(v || 0.2)} />
            </Space>
          </div>
          <Space direction="vertical">
            <Typography.Text type="secondary">云台复位（gimbal_reset）</Typography.Text>
            <Space wrap>
              {btn('r0', '镜头回中', { action: 'gimbal_reset', reset_mode: 'recenter' }, <AimOutlined />)}
              {btn('r1', '镜头向下', { action: 'gimbal_reset', reset_mode: 'down' }, <VerticalAlignBottomOutlined />)}
              {btn('r2', '偏航回中', { action: 'gimbal_reset', reset_mode: 'yaw_recenter' })}
              {btn('r3', '俯仰向下', { action: 'gimbal_reset', reset_mode: 'pitch_down' })}
            </Space>
            <Typography.Text type="secondary">拍照录像</Typography.Text>
            <Space wrap>
              {btn('photo', '拍照', { action: 'photo' }, <CameraOutlined />)}
              {btn('rec', '开始录像', { action: 'recording_start' }, <VideoCameraOutlined />)}
              {btn('rec-stop', '停止录像', { action: 'recording_stop' }, <StopOutlined />)}
              <Select style={{ width: 130 }} placeholder="切换模式" value={null as any} disabled={!idx}
                onChange={(m: string) => send('mode', '切换相机模式', { action: 'mode', mode: m })}
                options={[{ value: 'photo', label: '拍照模式' }, { value: 'video', label: '录像模式' }, { value: 'low_light', label: '智能低光' }, { value: 'panorama', label: '全景' }]} />
            </Space>
            <Typography.Text type="secondary">变焦 / 分屏 / 对准</Typography.Text>
            <Space wrap>
              <InputNumber style={{ width: 150 }} addonBefore="变焦" addonAfter="x" min={2} max={lens === 'ir' ? 20 : 200} value={zoom} onChange={setZoom} />
              <Button loading={busy === 'zoom'} disabled={!idx || !zoom}
                onClick={() => send('zoom', '变焦', { action: 'zoom', zoom_factor: zoom, camera_type: lens === 'ir' ? 'ir' : 'zoom' })}>设置变焦</Button>
              {btn('split-on', '开启分屏', { action: 'split', enable: true }, <ColumnWidthOutlined />)}
              {btn('split-off', '关闭分屏', { action: 'split', enable: false })}
              <Tooltip title="camera_look_at：让镜头对准上方「调试操作」里填写的目标点（地面，高度按机场所在高度）">
                <Button icon={<AimOutlined />} loading={busy === 'look'} disabled={!idx || !target}
                  onClick={() => target && send('look', '对准目标点', { action: 'look_at', latitude: target.latitude, longitude: target.longitude, height: 0 })}>对准目标点</Button>
              </Tooltip>
            </Space>
          </Space>
        </Space>
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          云台和相机指令需要飞行器已起飞并持有负载控制权。拖动画面控制云台（camera_screen_drag）需要进入 DRC 指令飞行模式，暂未支持，可用方向微调代替。
        </Typography.Text>
      </Space>
    </Card>
  )
}
