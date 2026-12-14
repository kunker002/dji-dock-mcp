import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { App, Button, Card, Form, Input, Typography } from 'antd'
import { LockOutlined, UserOutlined } from '@ant-design/icons'
import { TOKEN_KEY, post } from '../api'

export default function Login() {
  const nav = useNavigate()
  const { message } = App.useApp()
  const [loading, setLoading] = useState(false)
  const onFinish = async (v: { username: string; password: string }) => {
    setLoading(true)
    try {
      const r = await post<{ token: string }>('/api/login', v)
      localStorage.setItem(TOKEN_KEY, r.token)
      nav('/')
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setLoading(false)
    }
  }
  return (
    <div className="login-wrap">
      <Card style={{ width: 380 }}>
        <div style={{ textAlign: 'center', marginBottom: 24 }}>
          <img src="/favicon.svg" width={48} alt="" />
          <Typography.Title level={3} style={{ marginTop: 8, marginBottom: 0 }}>DJI Dock MCP</Typography.Title>
          <Typography.Text type="secondary">大疆上云 API 平台 · 管理后台</Typography.Text>
        </div>
        <Form onFinish={onFinish} size="large">
          <Form.Item name="username" rules={[{ required: true, message: '请输入用户名' }]}>
            <Input prefix={<UserOutlined />} placeholder="用户名" />
          </Form.Item>
          <Form.Item name="password" rules={[{ required: true, message: '请输入密码' }]}>
            <Input.Password prefix={<LockOutlined />} placeholder="密码" />
          </Form.Item>
          <Button type="primary" htmlType="submit" block loading={loading}>登录</Button>
        </Form>
      </Card>
    </div>
  )
}
