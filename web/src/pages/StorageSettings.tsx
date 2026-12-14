import { useState } from 'react'
import { Alert, App, Button, Card, Col, Form, Input, InputNumber, Radio, Row, Space } from 'antd'
import { useSection } from '../components/useSection'
import { post } from '../api'
import JsonView from '../components/JsonView'

export default function StorageSettings() {
  const { form, save, saving } = useSection('oss')
  const { message } = App.useApp()
  const provider = Form.useWatch('provider', form)
  const mode = Form.useWatch('credential_mode', form)
  const [test, setTest] = useState<unknown>()
  const doTest = async () => {
    await save()
    try {
      setTest(await post('/api/oss/test'))
      message.success('获取凭证成功')
    } catch (e: any) {
      setTest(undefined)
      message.error(e.message)
    }
  }
  return (
    <>
      <div className="page-header">
        <h2>OSS 对象存储配置</h2>
        <Space><Button onClick={doTest}>保存并测试</Button><Button type="primary" loading={saving} onClick={save}>保存</Button></Space>
      </div>
      <Row gutter={16}>
        <Col xs={24} xl={15}>
          <Card>
            <Form form={form} layout="vertical">
              <Form.Item name="provider" label="存储类型">
                <Radio.Group optionType="button" options={[{ value: 'ali', label: '阿里云 OSS' }, { value: 'aws', label: 'AWS S3' }, { value: 'minio', label: 'MinIO' }]} />
              </Form.Item>
              <Row gutter={12}>
                <Col span={16}>
                  <Form.Item name="endpoint" label="Endpoint" rules={[{ required: true }]}
                    extra={provider === 'ali' ? '如 https://oss-cn-hangzhou.aliyuncs.com' : provider === 'aws' ? '如 https://s3.us-east-1.amazonaws.com' : '如 http://minio.example.com:9000（需设备可访问）'}>
                    <Input className="mono" />
                  </Form.Item>
                </Col>
                <Col span={8}><Form.Item name="region" label="Region"><Input /></Form.Item></Col>
                <Col span={12}><Form.Item name="bucket" label="Bucket" rules={[{ required: true }]}><Input /></Form.Item></Col>
                <Col span={12}><Form.Item name="object_key_prefix" label="对象前缀 (object_key_prefix)"><Input /></Form.Item></Col>
                <Col span={12}><Form.Item name="access_key" label="AccessKey ID"><Input /></Form.Item></Col>
                <Col span={12}><Form.Item name="secret_key" label="AccessKey Secret"><Input.Password /></Form.Item></Col>
              </Row>
              <Form.Item name="credential_mode" label="下发给设备的凭证">
                <Radio.Group options={[{ value: 'sts', label: 'STS 临时凭证（推荐）' }, { value: 'static', label: '直接下发长期 AK/SK' }]} />
              </Form.Item>
              {mode === 'sts' && (
                <Row gutter={12}>
                  <Col span={24}>
                    <Form.Item name="role_arn" label="RoleArn"
                      extra={provider === 'ali' ? '阿里云 RAM 角色 ARN，如 acs:ram::123456:role/dji-upload' : provider === 'minio' ? 'MinIO 可留空' : 'AWS IAM Role ARN'}>
                      <Input className="mono" />
                    </Form.Item>
                  </Col>
                  <Col span={12}><Form.Item name="sts_endpoint" label="STS Endpoint（可选）" extra={provider === 'ali' ? '默认 https://sts.aliyuncs.com' : 'MinIO 默认使用上面的 Endpoint'}><Input className="mono" /></Form.Item></Col>
                  <Col span={6}><Form.Item name="role_session_name" label="Session 名"><Input /></Form.Item></Col>
                  <Col span={6}><Form.Item name="expire_sec" label="有效期(秒)"><InputNumber min={900} max={43200} style={{ width: '100%' }} /></Form.Item></Col>
                </Row>
              )}
              <Form.Item name="public_url" label="媒体访问地址前缀（可选）" extra="用于生成媒体文件的访问链接，如 https://bucket.oss-cn-hangzhou.aliyuncs.com 或 CDN 域名">
                <Input className="mono" />
              </Form.Item>
            </Form>
          </Card>
        </Col>
        <Col xs={24} xl={9}>
          <Card title="说明">
            <Alert type="info" showIcon message="机场通过 storage_config_get 向平台请求上传凭证，然后直接把照片/视频上传到该存储，上传完成后通过 file_upload_callback 通知平台。" />
            {test !== undefined && <div style={{ marginTop: 16 }}><JsonView value={test} /></div>}
          </Card>
        </Col>
      </Row>
    </>
  )
}
