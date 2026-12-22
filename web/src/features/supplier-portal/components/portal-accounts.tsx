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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  completeSupplierOAuth,
  createSupplierAccount,
  createSupplierToken,
  deleteSupplierAccount,
  deleteSupplierToken,
  importSupplierBatch,
  importSupplierKeys,
  listSupplierAccounts,
  listSupplierBatches,
  listSupplierTokens,
  startSupplierOAuth,
  updateSupplierAccount,
  type SupplierOAuthStart,
  type SupplierBatch,
  type SupplierPortalAccount,
  type SupplierPortalToken,
} from '../api'

type ManualForm = {
  vendor: string
  credential_type: string
  name: string
  credential: string
  email: string
  proxy_url: string
  group: string
  models: string
  tier: string
}

const emptyManualForm: ManualForm = {
  vendor: 'openai',
  credential_type: 'api_key',
  name: '',
  credential: '',
  email: '',
  proxy_url: '',
  group: 'default',
  models: '',
  tier: '',
}

function splitList(value: string) {
  return value
    .split(/[\s,]+/)
    .map((item) => item.trim())
    .filter(Boolean)
}

export function PortalAccounts() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [manual, setManual] = useState<ManualForm>(emptyManualForm)
  const [batchContent, setBatchContent] = useState('')
  const [oauth, setOauth] = useState({
    proxy_url: '',
    name: '',
    models: 'claude-opus-4-6',
  })
  const [oauthSession, setOauthSession] = useState<SupplierOAuthStart | null>(null)
  const [oauthCallback, setOauthCallback] = useState('')
  const [editing, setEditing] = useState<SupplierPortalAccount | null>(null)
  const [editProxy, setEditProxy] = useState('')
  const [tokenName, setTokenName] = useState('')
  const [newToken, setNewToken] = useState('')
  const [deletingAccount, setDeletingAccount] = useState<number | null>(null)
  const [deletingToken, setDeletingToken] = useState<number | null>(null)

  const accountsQuery = useQuery({
    queryKey: ['supplier-portal', 'accounts'],
    queryFn: () => listSupplierAccounts({ limit: 100 }),
  })
  const tokensQuery = useQuery({
    queryKey: ['supplier-portal', 'tokens'],
    queryFn: listSupplierTokens,
  })
  const batchesQuery = useQuery({
    queryKey: ['supplier-portal', 'batches'],
    queryFn: listSupplierBatches,
  })
  const refresh = () =>
    queryClient.invalidateQueries({ queryKey: ['supplier-portal'] })

  function applyImportResult(response: { data?: unknown } | undefined, reset: () => void) {
    if (!response) return
    const payload = requireServerSuccess(response.data) as {
      data?: { success_count?: number; failed_count?: number }
    }
    const counts = payload.data ?? {}
    toast.success(
      t('Imported {{success}} accounts, {{failed}} failed', {
        success: counts.success_count ?? 0,
        failed: counts.failed_count ?? 0,
      }),
    )
    reset()
    void refresh()
  }

  let credentialPayload: {
    api_key?: string
    refresh_token?: string
    session_key?: string
  }
  if (manual.credential_type === 'api_key') {
    credentialPayload = { api_key: manual.credential }
  } else if (manual.credential_type === 'oauth') {
    credentialPayload = { refresh_token: manual.credential }
  } else {
    credentialPayload = { session_key: manual.credential }
  }

  const manualMutation = useMutation({
    mutationFn: () =>
      createSupplierAccount({
        vendor: manual.vendor,
        credential_type: manual.credential_type,
        name: manual.name,
        email: manual.email,
        proxy_url: manual.proxy_url,
        group: manual.group,
        models: splitList(manual.models),
        subscription_tier: manual.tier,
        ...credentialPayload,
      }),
    onSuccess: (response) => {
      requireServerSuccess(response.data)
      toast.success(t('Supplier account created'))
      setManual(emptyManualForm)
      void refresh()
    },
    onError: (error) => handleServerError(error),
  })

  const batchMutation = useMutation({
    mutationFn: importSupplierBatch,
    onSuccess: (response) => applyImportResult(response, () => setBatchContent('')),
    onError: (error) => handleServerError(error),
  })

  const keysMutation = useMutation({
    mutationFn: importSupplierKeys,
    onSuccess: (response) => applyImportResult(response, () => setBatchContent('')),
    onError: (error) => handleServerError(error),
  })

  const oauthStartMutation = useMutation({
    mutationFn: () =>
      startSupplierOAuth({
        proxy_url: oauth.proxy_url,
        name: oauth.name,
        models: splitList(oauth.models),
      }),
    onSuccess: (response) => {
      const data = requireServerSuccess(response.data).data
      setOauthSession(data)
      toast.success(t('Claude authorization started'))
    },
    onError: (error) => handleServerError(error),
  })

  const oauthCompleteMutation = useMutation({
    mutationFn: () =>
      completeSupplierOAuth({
        state: oauthSession?.state ?? '',
        callback: oauthCallback,
        proxy_url: oauth.proxy_url,
        name: oauth.name,
        models: splitList(oauth.models),
      }),
    onSuccess: (response) => {
      const data = requireServerSuccess(response.data).data as { tier?: string } | undefined
      toast.success(
        t('Claude account added, detected plan: {{tier}}', {
          tier: data?.tier || t('Unknown'),
        }),
      )
      setOauthSession(null)
      setOauthCallback('')
      void refresh()
    },
    onError: (error) => handleServerError(error),
  })

  const editMutation = useMutation({
    mutationFn: () =>
      updateSupplierAccount(editing?.id ?? 0, {
        name: editing?.name,
        proxy_url: editProxy,
        group: editing?.group,
        models: splitList(editing?.models ?? ''),
        subscription_tier: editing?.subscription_tier,
      }),
    onSuccess: () => {
      toast.success(t('Supplier account updated'))
      setEditing(null)
      void refresh()
    },
    onError: (error) => handleServerError(error),
  })

  const createTokenMutation = useMutation({
    mutationFn: createSupplierToken,
    onSuccess: (response) => {
      const data = requireServerSuccess(response.data).data as { token?: string } | undefined
      if (!data?.token) throw new Error(t('Login failed'))
      setNewToken(data.token)
      toast.success(t('Supplier API token created'))
      setTokenName('')
      void refresh()
    },
    onError: (error) => handleServerError(error),
  })

  const deleteAccountMutation = useMutation({
    mutationFn: deleteSupplierAccount,
    onSuccess: () => {
      toast.success(t('Supplier account deleted'))
      void refresh()
    },
    onError: (error) => handleServerError(error),
  })

  const deleteTokenMutation = useMutation({
    mutationFn: deleteSupplierToken,
    onSuccess: () => {
      toast.success(t('Supplier API token deleted'))
      void refresh()
    },
    onError: (error) => handleServerError(error),
  })

  const accounts =
    (accountsQuery.data?.data?.data as { items?: SupplierPortalAccount[] } | undefined)
      ?.items ?? []
  const tokens =
    (tokensQuery.data?.data?.data as SupplierPortalToken[] | undefined) ?? []
  const batches =
    (batchesQuery.data?.data?.data as SupplierBatch[] | undefined) ?? []

  return (
    <div className='space-y-6'>
      <section className='space-y-3'>
        <div>
          <h2 className='text-lg font-semibold'>{t('Add supplier accounts')}</h2>
          <p className='text-muted-foreground text-sm'>
            {t('Choose an onboarding method. Every submitted account stays pending until an admin reviews it.')}
          </p>
        </div>
        <Tabs defaultValue='manual'>
          <TabsList>
            <TabsTrigger value='manual'>{t('Single account')}</TabsTrigger>
            <TabsTrigger value='oauth'>{t('Claude OAuth')}</TabsTrigger>
            <TabsTrigger value='json'>{t('JSON / file import')}</TabsTrigger>
          </TabsList>

          <TabsContent value='manual' className='space-y-3 rounded border p-4'>
            <div className='grid gap-3 md:grid-cols-2'>
              <label className='space-y-1 text-sm'>
                <span>{t('Vendor')}</span>
                <NativeSelect
                  className='w-full'
                  value={manual.vendor}
                  onChange={(event) =>
                    setManual({ ...manual, vendor: event.target.value })
                  }
                >
                  {['openai', 'anthropic', 'gemini', 'openrouter', 'bedrock', 'azure'].map(
                    (vendor) => (
                      <NativeSelectOption key={vendor} value={vendor}>
                        {vendor}
                      </NativeSelectOption>
                    ),
                  )}
                </NativeSelect>
              </label>
              <label className='space-y-1 text-sm'>
                <span>{t('Credential type')}</span>
                <NativeSelect
                  className='w-full'
                  value={manual.credential_type}
                  onChange={(event) =>
                    setManual({ ...manual, credential_type: event.target.value })
                  }
                >
                  <NativeSelectOption value='api_key'>API Key</NativeSelectOption>
                  <NativeSelectOption value='oauth'>OAuth / Refresh Token</NativeSelectOption>
                  <NativeSelectOption value='session'>Session Key</NativeSelectOption>
                </NativeSelect>
              </label>
              <Input
                aria-label={t('Name')}
                placeholder={t('Account name')}
                value={manual.name}
                onChange={(event) => setManual({ ...manual, name: event.target.value })}
              />
              <Input
                aria-label={t('Email')}
                placeholder={t('Email (optional)')}
                value={manual.email}
                onChange={(event) => setManual({ ...manual, email: event.target.value })}
              />
              <Input
                aria-label={t('Credential')}
                type='password'
                placeholder={t('API key, refresh token or session key')}
                value={manual.credential}
                onChange={(event) =>
                  setManual({ ...manual, credential: event.target.value })
                }
              />
              <Input
                aria-label={t('Proxy URL')}
                placeholder={t('Per-account HTTP or SOCKS5 proxy URL')}
                value={manual.proxy_url}
                onChange={(event) =>
                  setManual({ ...manual, proxy_url: event.target.value })
                }
              />
              <Input
                aria-label={t('Group')}
                placeholder={t('Group')}
                value={manual.group}
                onChange={(event) => setManual({ ...manual, group: event.target.value })}
              />
              <Input
                aria-label={t('Models')}
                placeholder={t('Models (comma separated)')}
                value={manual.models}
                onChange={(event) => setManual({ ...manual, models: event.target.value })}
              />
              <Input
                aria-label={t('Plan')}
                placeholder={t('Plan (optional)')}
                value={manual.tier}
                onChange={(event) => setManual({ ...manual, tier: event.target.value })}
              />
            </div>
            <Button
              onClick={() => manualMutation.mutate()}
              disabled={!manual.credential.trim() || manualMutation.isPending}
            >
              {t('Add account')}
            </Button>
          </TabsContent>

          <TabsContent value='oauth' className='space-y-3 rounded border p-4'>
            <p className='text-muted-foreground text-sm'>
              {t('Open the authorization URL, approve Claude Code, then paste the full callback URL. State and PKCE are checked server-side.')}
            </p>
            <div className='grid gap-3 md:grid-cols-2'>
              <Input
                aria-label={t('Proxy URL')}
                placeholder={t('Per-account HTTP or SOCKS5 proxy URL')}
                value={oauth.proxy_url}
                onChange={(event) => setOauth({ ...oauth, proxy_url: event.target.value })}
              />
              <Input
                aria-label={t('Account name')}
                placeholder={t('Account name (optional)')}
                value={oauth.name}
                onChange={(event) => setOauth({ ...oauth, name: event.target.value })}
              />
              <Input
                aria-label={t('Models')}
                placeholder={t('Models (comma separated)')}
                value={oauth.models}
                onChange={(event) => setOauth({ ...oauth, models: event.target.value })}
              />
            </div>
            <Button
              onClick={() => oauthStartMutation.mutate()}
              disabled={oauthStartMutation.isPending}
            >
              {t('Start Claude OAuth')}
            </Button>
            {oauthSession && (
              <div className='space-y-2 rounded bg-muted p-3 text-sm'>
                <a
                  className='text-primary break-all underline'
                  href={oauthSession.auth_url}
                  target='_blank'
                  rel='noreferrer'
                >
                  {t('Open Claude authorization page')}
                </a>
                <p className='text-muted-foreground break-all'>
                  {t('Redirect URI')}: {oauthSession.redirect_uri}
                </p>
                <Textarea
                  aria-label={t('Callback URL')}
                  placeholder={t('Paste the full callback URL or code#state')}
                  value={oauthCallback}
                  onChange={(event) => setOauthCallback(event.target.value)}
                  rows={3}
                />
                <Button
                  onClick={() => oauthCompleteMutation.mutate()}
                  disabled={!oauthCallback.trim() || oauthCompleteMutation.isPending}
                >
                  {t('Complete Claude OAuth')}
                </Button>
              </div>
            )}
          </TabsContent>

          <TabsContent value='json' className='space-y-3 rounded border p-4'>
            <p className='text-muted-foreground text-sm'>
              {t('Supports a unified JSON envelope, AGY arrays, lk999 provider JSON, plain keys, and !BUNDLE! base64 entries.')}
            </p>
            <Textarea
              aria-label={t('JSON or key list')}
              placeholder={t('Paste JSON or one API key per line')}
              value={batchContent}
              onChange={(event) => setBatchContent(event.target.value)}
              rows={8}
            />
            <div className='flex flex-wrap gap-2'>
              <Button
                onClick={() => batchMutation.mutate(batchContent)}
                disabled={!batchContent.trim() || batchMutation.isPending}
              >
                {t('Import JSON batch')}
              </Button>
              <Button
                variant='outline'
                onClick={() => keysMutation.mutate(batchContent)}
                disabled={!batchContent.trim() || keysMutation.isPending}
              >
                {t('Import plain keys')}
              </Button>
              <label className='inline-flex cursor-pointer items-center rounded-md border px-3 py-2 text-sm'>
                {t('Upload JSON file')}
                <input
                  className='hidden'
                  type='file'
                  accept='.json,.txt,application/json,text/plain'
                  onChange={async (event) => {
                    const file = event.target.files?.[0]
                    if (!file) return
                    setBatchContent(await file.text())
                    event.target.value = ''
                  }}
                />
              </label>
            </div>
          </TabsContent>
        </Tabs>
      </section>

      <section className='space-y-2'>
        <h2 className='text-lg font-semibold'>{t('My accounts')}</h2>
        <div className='overflow-x-auto rounded border'>
          <table className='w-full text-sm'>
            <thead>
              <tr>
                <th className='p-2 text-left'>ID</th>
                <th className='p-2 text-left'>{t('Name')}</th>
                <th className='p-2 text-left'>{t('Vendor')}</th>
                <th className='p-2 text-left'>{t('Credential type')}</th>
                <th className='p-2 text-left'>{t('Plan')}</th>
                <th className='p-2 text-left'>{t('Proxy')}</th>
                <th className='p-2 text-left'>{t('Status')}</th>
                <th className='p-2 text-left'>{t('Review')}</th>
                <th className='p-2 text-left'>{t('Actions')}</th>
              </tr>
            </thead>
            <tbody>
              {accounts.map((account) => (
                <tr key={account.id}>
                  <td className='p-2'>{account.id}</td>
                  <td className='p-2'>{account.name}</td>
                  <td className='p-2'>{account.vendor}</td>
                  <td className='p-2'>{account.credential_type}</td>
                  <td className='p-2'>{account.subscription_tier || '-'}</td>
                  <td className='p-2'>
                    <Badge variant={account.proxy_configured ? 'secondary' : 'outline'}>
                      {account.proxy_configured ? t('Configured') : t('None')}
                    </Badge>
                  </td>
                  <td className='p-2'>
                    <Badge variant={account.status === 'active' ? 'default' : 'outline'}>
                      {account.status}
                    </Badge>
                    {account.last_error && (
                      <span className='text-muted-foreground block text-xs'>
                        {account.last_error}
                      </span>
                    )}
                  </td>
                  <td className='p-2'>{account.review_status}</td>
                  <td className='p-2'>
                    <Button
                      variant='outline'
                      size='sm'
                      className='mr-1'
                      onClick={() => {
                        setEditing(account)
                        setEditProxy('')
                      }}
                    >
                      {t('Edit')}
                    </Button>
                    <Button
                      variant='destructive'
                      size='sm'
                      onClick={() => setDeletingAccount(account.id)}
                    >
                      {t('Delete')}
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      {editing && (
        <section className='space-y-3 rounded border p-4'>
          <h2 className='text-lg font-semibold'>
            {t('Edit account')} #{editing.id}
          </h2>
          <div className='grid gap-3 md:grid-cols-2'>
            <Input
              aria-label={t('Name')}
              value={editing.name}
              onChange={(event) => setEditing({ ...editing, name: event.target.value })}
            />
            <Input
              aria-label={t('Proxy URL')}
              placeholder={t('Leave empty to keep current proxy')}
              value={editProxy}
              onChange={(event) => setEditProxy(event.target.value)}
            />
            <Input
              aria-label={t('Group')}
              value={editing.group}
              onChange={(event) => setEditing({ ...editing, group: event.target.value })}
            />
            <Input
              aria-label={t('Models')}
              value={editing.models}
              onChange={(event) => setEditing({ ...editing, models: event.target.value })}
            />
            <Input
              aria-label={t('Plan')}
              value={editing.subscription_tier}
              onChange={(event) =>
                setEditing({ ...editing, subscription_tier: event.target.value })
              }
            />
          </div>
          <div className='flex gap-2'>
            <Button onClick={() => editMutation.mutate()} disabled={editMutation.isPending}>
              {t('Save')}
            </Button>
            <Button variant='ghost' onClick={() => setEditing(null)}>
              {t('Cancel')}
            </Button>
          </div>
        </section>
      )}

      {batches.length > 0 && (
        <section className='space-y-2'>
          <h2 className='text-lg font-semibold'>{t('Import batches')}</h2>
          <ul className='divide-y rounded border'>
            {batches.map((batch) => (
              <li key={batch.id} className='flex justify-between p-2 text-sm'>
                <span>
                  #{batch.id} · {batch.vendor} · {batch.source_type}
                </span>
                <span>
                  {batch.success} / {batch.total}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}

      <section className='space-y-2'>
        <h2 className='text-lg font-semibold'>{t('Supplier API tokens')}</h2>
        <div className='flex gap-2'>
          <Input
            value={tokenName}
            onChange={(event) => setTokenName(event.target.value)}
            placeholder={t('Token name')}
          />
          <Button
            onClick={() => createTokenMutation.mutate({ name: tokenName })}
            disabled={!tokenName.trim() || createTokenMutation.isPending}
          >
            {t('Create token')}
          </Button>
        </div>
        {newToken && (
          <div className='flex items-center gap-2 rounded border p-2'>
            <code className='text-sm break-all'>{newToken}</code>
            <CopyButton value={newToken} />
          </div>
        )}
        <ul className='divide-y rounded border'>
          {tokens.map((token) => (
            <li key={token.id} className='flex items-center justify-between p-2'>
              <span>
                {token.name} ({token.token_hint})
              </span>
              <Button
                variant='destructive'
                size='sm'
                onClick={() => setDeletingToken(token.id)}
              >
                {t('Delete')}
              </Button>
            </li>
          ))}
        </ul>
      </section>

      <ConfirmDialog
        open={deletingAccount !== null}
        onOpenChange={(open) => !open && setDeletingAccount(null)}
        title={t('Delete supplier account')}
        desc={t('This action cannot be undone.')}
        destructive
        handleConfirm={() => {
          if (deletingAccount !== null) deleteAccountMutation.mutate(deletingAccount)
          setDeletingAccount(null)
        }}
      />
      <ConfirmDialog
        open={deletingToken !== null}
        onOpenChange={(open) => !open && setDeletingToken(null)}
        title={t('Delete supplier API token')}
        desc={t('This action cannot be undone.')}
        destructive
        handleConfirm={() => {
          if (deletingToken !== null) deleteTokenMutation.mutate(deletingToken)
          setDeletingToken(null)
        }}
      />
    </div>
  )
}
