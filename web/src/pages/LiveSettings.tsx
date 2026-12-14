import { Alert, Button, Card, Col, Form, Input, Row, Select, Space, Table, Typography } from 'antd'
import { useSection } from '../components/useSection'
import { qualityOptions } from '../util'
import { usePoll } from '../hooks'
import type { LiveStream } from '../api'
import { fmtTime } from '../util'

const placeholders = [
  ['{sn}', '推流设备 SN（飞行器或机场）'],
  ['{gateway}', '网关（机场）SN'],
  ['{camera}', '相机索引，如 81-0-0'],
  ['{video}', '码流索引，如 normal-0'],
  ['{stream}', '默认流名 = {sn}_{camera}（已替换特殊字符）'],
]

export default function LiveSettings() {
  const { form, save, saving } = useSection('live')
  const urlType = Form.useWatch('url_type', form)
  const { data: lives } = usePoll<LiveStream[]>('/api/live', 5000)
  return (
    <>
      <div className="page-header"><h2>直播推流配置</h2><Button type="primary" loading={saving} onClick={save}>保存</Button></div>
      <Row gutter={16}>
        <Col xs={24} xl={15}>
          <Card>
            <Form form={form} layout="vertical">
              <Form.Item name="url_type" label="推流协议 (url_type)">
                <Select options={[
                  { value: 1, label: 'RTMP（推荐，SRS / ZLMediaKit / Nginx-RTMP）' },
                  { value: 4, label: 'WHIP（WebRTC 推流，需设备固件支持）' },
                  { value: 3, label: 'GB28181' },
                  { value: 0, label: '声网 Agora' },
                ]} />
              </Form.Item>
              {urlType !== 3 && (
                <Form.Item name="push_template" label="推流地址模板" rules={[{ required: true }]}
                  extra={urlType === 0 ? 'Agora 需填写 channel=...&sn=...&token=...&uid=... 形式' : '设备将推流到此地址，例如 rtmp://srs.example.com:1935/live/{stream}'}>
                  <Input className="mono" />
                </Form.Item>
              )}
              {urlType === 3 && (
                <Row gutter={12}>
                  <Col span={12}><Form.Item name="gb_server_ip" label="SIP 服务器 IP"><Input /></Form.Item></Col>
                  <Col span={12}><Form.Item name="gb_server_port" label="SIP 服务器端口"><Input /></Form.Item></Col>
                  <Col span={12}><Form.Item name="gb_server_id" label="SIP 服务器 ID"><Input /></Form.Item></Col>
                  <Col span={12}><Form.Item name="gb_agent_id" label="设备 ID (agentID)"><Input /></Form.Item></Col>
                  <Col span={12}><Form.Item name="gb_agent_password" label="设备密码"><Input.Password /></Form.Item></Col>
                  <Col span={6}><Form.Item name="gb_local_port" label="本地端口"><Input /></Form.Item></Col>
                  <Col span={6}><Form.Item name="gb_channel" label="通道 ID"><Input /></Form.Item></Col>
                </Row>
              )}
              <Typography.Title level={5}>播放地址模板</Typography.Title>
              <Form.Item name="play_flv" label="HTTP-FLV"><Input className="mono" placeholder="http://srs.example.com:8080/live/{stream}.flv" /></Form.Item>
              <Form.Item name="play_hls" label="HLS"><Input className="mono" placeholder="http://srs.example.com:8080/live/{stream}.m3u8" /></Form.Item>
              <Form.Item name="play_webrtc" label="WebRTC"><Input className="mono" placeholder="webrtc://srs.example.com/live/{stream}" /></Form.Item>
              <Form.Item name="play_rtmp" label="RTMP"><Input className="mono" placeholder="rtmp://srs.example.com/live/{stream}" /></Form.Item>
              <Form.Item name="video_quality" label="默认清晰度"><Select options={qualityOptions} style={{ width: 200 }} /></Form.Item>
            </Form>
          </Card>
        </Col>
        <Col xs={24} xl={9}>
          <Card title="模板变量">
            <Space direction="vertical">
              {placeholders.map(([k, v]) => <div key={k}><Typography.Text code>{k}</Typography.Text> {v}</div>)}
            </Space>
            <Alert style={{ marginTop: 16 }} type="info" showIcon
              message="播放地址会通过 MCP 工具 start_live / list_cameras / get_live_streams 返回给调用方，请填写调用方可访问的地址。" />
          </Card>
        </Col>
      </Row>
      <Card title="当前直播" style={{ marginTop: 16 }}>
        <Table<LiveStream> size="small" rowKey="video_id" dataSource={lives || []} pagination={false}
          columns={[
            { title: 'video_id', dataIndex: 'video_id', render: (v) => <span className="mono">{v}</span> },
            { title: '推流地址', dataIndex: 'push_url', render: (v) => <Typography.Text copyable className="mono">{v}</Typography.Text> },
            { title: 'FLV', render: (_, l) => l.play_urls.flv && <Typography.Text copyable className="mono">{l.play_urls.flv}</Typography.Text> },
            { title: '开始时间', dataIndex: 'started_at', render: fmtTime },
          ]} />
      </Card>
    </>
  )
}
