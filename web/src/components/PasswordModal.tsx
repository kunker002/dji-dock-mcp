import { App, Form, Input, Modal } from 'antd'
import { post } from '../api'

export default function PasswordModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [form] = Form.useForm()
  const { message } = App.useApp()
  const submit = async () => {
    const v = await form.validateFields()
    try {
      await post('/api/password', { old_password: v.old, new_password: v.next })
      message.success('密码已修改，请重新登录')
      localStorage.clear()
      location.href = '/login'
    } catch (e: any) {
      message.error(e.message)
    }
  }
  return (
    <Modal title="修改密码" open={open} onCancel={onClose} onOk={submit} destroyOnHidden>
      <Form form={form} layout="vertical">
        <Form.Item name="old" label="原密码" rules={[{ required: true }]}>
          <Input.Password />
        </Form.Item>
        <Form.Item name="next" label="新密码" rules={[{ required: true, min: 8, message: '至少 8 位' }]}>
          <Input.Password />
        </Form.Item>
      </Form>
    </Modal>
  )
}
