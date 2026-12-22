/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import axios, { type AxiosRequestConfig } from 'axios'

import type { LoginChallenge } from '@/features/auth/secure-verification/types'

import {
  currentPortalBundle,
  useSupplierPortalStore,
  type SupplierPortalBundle,
} from './store'

export type PortalResponse<T> = {
  success: boolean
  message?: string
  code?: string
  data: T
}

type PortalAxiosConfig = AxiosRequestConfig & {
  supplierPortalRetry?: boolean
  skipAuthRefresh?: boolean
}

const portalAuthPathPrefix = '/api/supplier-portal/auth/'
const portalApi = axios.create({
  baseURL: '',
  withCredentials: true,
  headers: {
    'Cache-Control': 'no-cache, no-store',
    'Content-Type': 'application/json',
  },
})

let refreshInFlight: Promise<SupplierPortalBundle> | null = null

export function isPortalBundle(value: unknown): value is SupplierPortalBundle {
  if (!value || typeof value !== 'object') return false
  const bundle = value as Partial<SupplierPortalBundle>
  return (
    typeof bundle.access_token === 'string' &&
    bundle.access_token.length > 0 &&
    typeof bundle.access_expires_at === 'number' &&
    Number.isFinite(bundle.access_expires_at) &&
    bundle.access_expires_at > Math.floor(Date.now() / 1000) &&
    typeof bundle.session?.sid === 'string' &&
    bundle.session.sid.length > 0 &&
    Boolean(
      bundle.user && typeof bundle.user.id === 'number' && bundle.user.id > 0
    )
  )
}

async function refreshPortalSession(): Promise<SupplierPortalBundle> {
  const current = currentPortalBundle()
  if (current) return current
  const expectedSID = useSupplierPortalStore.getState().bundle?.session.sid
  if (!refreshInFlight) {
    refreshInFlight = (async () => {
      const response = await portalApi.post<
        PortalResponse<SupplierPortalBundle>
      >(
        '/api/supplier-portal/auth/refresh',
        {},
        {
          headers: expectedSID
            ? { 'X-Supplier-Session': expectedSID }
            : undefined,
          skipAuthRefresh: true,
        }
      )
      const bundle = response.data.data
      if (!response.data.success || !isPortalBundle(bundle)) {
        throw new Error('Session expired!')
      }
      useSupplierPortalStore.getState().setBundle(bundle)
      return bundle
    })().finally(() => {
      refreshInFlight = null
    })
  }
  return refreshInFlight
}

portalApi.interceptors.request.use(async (config) => {
  if (config.skipAuthRefresh || config.url?.startsWith(portalAuthPathPrefix)) {
    return config
  }
  let bundle = currentPortalBundle()
  if (!bundle) {
    bundle = await refreshPortalSession()
  }
  config.headers.Authorization = `Bearer ${bundle.access_token}`
  if (!config.headers.get('X-Supplier-Session')) {
    config.headers['X-Supplier-Session'] = bundle.session.sid
  }
  return config
})

portalApi.interceptors.response.use(
  (response) => response,
  async (error) => {
    const config = error?.config as PortalAxiosConfig | undefined
    if (
      error?.response?.status === 401 &&
      config &&
      !config.supplierPortalRetry &&
      !config.url?.startsWith('/api/supplier-portal/auth/')
    ) {
      useSupplierPortalStore.getState().clear()
      config.supplierPortalRetry = true
      const bundle = await refreshPortalSession()
      config.headers = config.headers ?? {}
      config.headers.Authorization = `Bearer ${bundle.access_token}`
      config.headers['X-Supplier-Session'] = bundle.session.sid
      return portalApi.request(config)
    }
    throw error
  }
)

export type PortalLoginResult = SupplierPortalBundle | LoginChallenge

export async function portalLogin(payload: {
  username: string
  password: string
  turnstile?: string
  passwordEncryptionEnabled?: boolean
}): Promise<PortalResponse<PortalLoginResult>> {
  const body: Record<string, string> = { username: payload.username }
  if (payload.passwordEncryptionEnabled) {
    const { encryptPassword } =
      await import('@/features/auth/lib/password-encryption')
    Object.assign(body, await encryptPassword(payload.password))
  } else {
    body.password = payload.password
  }
  const response = await portalApi.post<PortalResponse<PortalLoginResult>>(
    `/api/supplier-portal/auth/login?turnstile=${payload.turnstile ?? ''}`,
    body,
    { skipAuthRefresh: true }
  )
  const bundle = response.data.data
  if (response.data.success && bundle && 'access_token' in bundle) {
    useSupplierPortalStore.getState().setBundle(bundle)
  }
  return response.data
}

export async function portalVerifyLogin(
  flowToken: string,
  code: string
): Promise<PortalResponse<SupplierPortalBundle>> {
  const response = await portalApi.post<PortalResponse<SupplierPortalBundle>>(
    '/api/supplier-portal/auth/login/verify',
    { flow_token: flowToken, code },
    { skipAuthRefresh: true }
  )
  if (response.data.success && response.data.data?.access_token) {
    useSupplierPortalStore.getState().setBundle(response.data.data)
  }
  return response.data
}

export async function portalRefresh(): Promise<SupplierPortalBundle> {
  return refreshPortalSession()
}

export async function portalLogout(): Promise<void> {
  const bundle = currentPortalBundle()
  try {
    await portalApi.post(
      '/api/supplier-portal/auth/logout',
      {},
      {
        headers: bundle
          ? {
              Authorization: `Bearer ${bundle.access_token}`,
              'X-Supplier-Session': bundle.session.sid,
            }
          : undefined,
        skipAuthRefresh: true,
      }
    )
  } finally {
    useSupplierPortalStore.getState().clear()
  }
}

export type SupplierStatsRange = '1h' | '6h' | '24h' | '7d' | '30d'

export function getSupplierStats(
  range: SupplierStatsRange = '1h',
  vendor = ''
) {
  return portalApi.get('/api/supplier/stats', {
    params: { range, ...(vendor ? { vendor } : {}) },
  })
}

export function getSupplierConfig() {
  return portalApi.get('/api/supplier/config')
}

export function listSupplierAccounts(params: {
  limit?: number
  offset?: number
  vendor?: string
}) {
  return portalApi.get('/api/supplier/accounts', { params })
}

export function deleteSupplierAccount(id: number) {
  return portalApi.delete(`/api/supplier/accounts/${id}`)
}

export function importSupplierKeys(content: string) {
  return portalApi.post('/api/supplier/import/api-keys', { content })
}

export function importSupplierBatch(content: string) {
  return portalApi.post('/api/supplier/import/batches', { content })
}

export function listSupplierBatches() {
  return portalApi.get('/api/supplier/import/batches')
}

export function createSupplierAccount(data: {
  vendor: string
  credential_type: string
  name?: string
  api_key?: string
  refresh_token?: string
  session_key?: string
  email?: string
  proxy_url?: string
  group?: string
  models?: string[]
  subscription_tier?: string
}) {
  return portalApi.post('/api/supplier/accounts', data)
}

export function updateSupplierAccount(
  id: number,
  data: {
    name?: string
    proxy_url?: string
    group?: string
    models?: string[]
    subscription_tier?: string
  }
) {
  return portalApi.patch(`/api/supplier/accounts/${id}`, data)
}

export function startSupplierOAuth(data: {
  proxy_url?: string
  name?: string
  group?: string
  models?: string[]
}) {
  return portalApi.post<PortalResponse<SupplierOAuthStart>>(
    '/api/supplier/oauth/start',
    data
  )
}

export function completeSupplierOAuth(data: {
  state: string
  callback: string
  proxy_url?: string
  name?: string
  group?: string
  models?: string[]
}) {
  return portalApi.post('/api/supplier/oauth/complete', data)
}

export type SupplierOAuthStart = {
  state: string
  redirect_uri: string
  auth_url: string
  expires_at: number
}

export function listSupplierTokens() {
  return portalApi.get('/api/supplier/tokens')
}

export function createSupplierToken(data: {
  name: string
  allow_ips?: string
  days?: number
}) {
  return portalApi.post('/api/supplier/tokens', data)
}

export function deleteSupplierToken(id: number) {
  return portalApi.delete(`/api/supplier/tokens/${id}`)
}

export function listReviewAccounts(params: {
  limit?: number
  offset?: number
}) {
  return portalApi.get('/api/admin/supplier/accounts', { params })
}

export function reviewSupplierAccount(
  id: number,
  action: 'approve' | 'reject'
) {
  return portalApi.post(`/api/admin/supplier/accounts/${id}/review`, { action })
}

export function bindSupplierAccount(id: number, channelId: number) {
  return portalApi.post(`/api/admin/supplier/accounts/${id}/bind`, {
    channel_id: channelId,
  })
}

export function unbindSupplierAccount(id: number) {
  return portalApi.delete(`/api/admin/supplier/accounts/${id}/bind`)
}

export type SupplierPortalToken = {
  id: number
  name: string
  token_hint: string
  status: string
}

export type SupplierPortalAccount = {
  id: number
  name: string
  vendor: string
  credential_type: string
  subscription_tier: string
  status: string
  review_status: string
  review_note: string
  channel_id: number
  cooldown_until: number
  models: string
  group: string
  proxy_configured: boolean
  last_error: string
  last_checked_at: number
  created_at: number
}

export type SupplierBatch = {
  id: number
  source_type: string
  vendor: string
  total: number
  success: number
  failed: number
  created_at: number
}

export type SupplierReviewAccount = SupplierPortalAccount & {
  owner_user_id: number
}
