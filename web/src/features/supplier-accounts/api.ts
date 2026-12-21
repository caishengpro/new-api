import { api } from '@/lib/api'

export type SupplierAccount = {
  id: number
  owner_user_id: number
  credential_type: string
  vendor: string
  name: string
  status: string
  review_status: string
  reviewed_by: number
  reviewed_at: number
  review_note: string
  channel_id: number
  cooldown_until: number
  consecutive_failures: number
  models: string
  group: string
  last_error: string
  last_checked_at: number
  batch_id: number
  created_at: number
  updated_at: number
}

export type SupplierToken = {
  id: number
  owner_user_id: number
  name: string
  token_hint: string
  allow_ips: string
  status: string
  expires_at: number
  last_used_at: number
  created_at: number
}

export type SupplierListResponse = { items: SupplierAccount[]; total: number }

export async function getSupplierAccounts(
  params: { limit?: number; offset?: number } = {}
) {
  const res = await api.get('/api/supplier/accounts', { params })
  return res.data as { success: boolean; data: SupplierListResponse }
}

export async function deleteSupplierAccount(id: number) {
  const res = await api.delete(`/api/supplier/accounts/${id}`)
  return res.data as { success: boolean }
}

export async function importSupplierKeys(content: string) {
  const res = await api.post('/api/supplier/import/api-keys', { content })
  return res.data as { success: boolean; message?: string }
}

export async function getSupplierTokens() {
  const res = await api.get('/api/supplier/tokens')
  return res.data as { success: boolean; data: SupplierToken[] }
}

export async function createSupplierToken(data: {
  name: string
  allow_ips?: string
  days?: number
}) {
  const res = await api.post('/api/supplier/tokens', data)
  return res.data as { success: boolean; data: { token: string; id: number } }
}

export async function deleteSupplierToken(id: number) {
  const res = await api.delete(`/api/supplier/tokens/${id}`)
  return res.data as { success: boolean }
}

export async function getAdminSupplierAccounts(
  params: { limit?: number; offset?: number } = {}
) {
  const res = await api.get('/api/admin/supplier/accounts', { params })
  return res.data as { success: boolean; data: SupplierListResponse }
}

export async function reviewSupplierAccount(
  id: number,
  action: 'approve' | 'reject'
) {
  const res = await api.post(`/api/admin/supplier/accounts/${id}/review`, {
    action,
  })
  return res.data as { success: boolean }
}

export async function bindSupplierAccount(id: number, channelId: number) {
  const res = await api.post(`/api/admin/supplier/accounts/${id}/bind`, {
    channel_id: channelId,
  })
  return res.data as { success: boolean }
}

export async function unbindSupplierAccount(id: number) {
  const res = await api.delete(`/api/admin/supplier/accounts/${id}/bind`)
  return res.data as { success: boolean }
}
