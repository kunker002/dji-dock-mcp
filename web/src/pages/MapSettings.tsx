import { Alert, Button, Card, Form, Input } from 'antd'
import { useSection } from '../components/useSection'

export default function MapSettings() {
  const { form, save, saving } = useSection('map')
  return (
    <>
      <div className="page-header"><h2>高德地图配置</h2><Button type="primary" loading={saving} onClick={save}>保存</Button></div>
      <Card style={{ maxWidth: 760 }}>
        <Alert style={{ marginBottom: 16 }} type="info" showIcon
          message="在高德开放平台（lbs.amap.com）创建应用，添加「Web 服务」类型的 Key。地名搜索、地名转经纬度、逆地理编码均由后端调用，Key 不会暴露给浏览器。高德返回的 GCJ-02 坐标会自动转换为无人机使用的 WGS-84。" />
        <Form form={form} layout="vertical">
          <Form.Item name="amap_key" label="Web 服务 Key"><Input.Password /></Form.Item>
          <Form.Item name="amap_secret" label="数字签名私钥（可选）" extra="Key 开启了数字签名时填写"><Input.Password /></Form.Item>
          <Form.Item name="default_city" label="默认城市（可选）" extra="搜索时未指定城市则在此城市内优先搜索，如 深圳 或 440300"><Input /></Form.Item>
        </Form>
      </Card>
    </>
  )
}
