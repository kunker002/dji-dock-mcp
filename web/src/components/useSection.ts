import { useEffect, useState } from 'react'
import { App, Form } from 'antd'
import { get, put } from '../api'

// useSection loads one settings section into a form and saves it back.
export function useSection<T extends object>(section: string) {
  const [form] = Form.useForm<T>()
  const [saving, setSaving] = useState(false)
  const [all, setAll] = useState<any>()
  const { message } = App.useApp()
  useEffect(() => {
    get('/api/settings').then((s) => {
      setAll(s)
      form.setFieldsValue(s[section])
    })
  }, [section, form])
  const save = async () => {
    const v = await form.validateFields()
    setSaving(true)
    try {
      const s = await put(`/api/settings/${section}`, { ...(all?.[section] || {}), ...v })
      setAll(s)
      form.setFieldsValue(s[section])
      message.success('已保存，立即生效')
    } catch (e: any) {
      message.error(e.message)
    } finally {
      setSaving(false)
    }
  }
  return { form, save, saving, all }
}
