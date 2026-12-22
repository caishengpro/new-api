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
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  createSupplierToken,
  deleteSupplierAccount,
  deleteSupplierToken,
  listSupplierAccounts,
  listSupplierTokens,
  importSupplierKeys,
  type SupplierPortalAccount,
  type SupplierPortalToken,
} from '../api'

export function PortalAccounts() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [content, setContent] = useState('')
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
  const refresh = () =>
    queryClient.invalidateQueries({ queryKey: ['supplier-portal'] })

  const importMutation = useMutation({
    mutationFn: importSupplierKeys,
    onSuccess: (response) => {
      requireServerSuccess(response.data)
      toast.success(t('Supplier accounts imported'))
      setContent('')
      refresh()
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
      refresh()
    },
    onError: (error) => handleServerError(error),
  })
  const deleteAccountMutation = useMutation({
    mutationFn: deleteSupplierAccount,
    onSuccess: () => {
      toast.success(t('Supplier account deleted'))
      refresh()
    },
    onError: (error) => handleServerError(error),
  })
  const deleteTokenMutation = useMutation({
    mutationFn: deleteSupplierToken,
    onSuccess: () => {
      toast.success(t('Supplier API token deleted'))
      refresh()
    },
    onError: (error) => handleServerError(error),
  })

  const accounts = (accountsQuery.data?.data?.data as { items?: SupplierPortalAccount[] } | undefined)?.items ?? []
  const tokens = (tokensQuery.data?.data?.data as SupplierPortalToken[] | undefined) ?? []

  return (
    <div className='space-y-6'>
      <section className='space-y-2'>
        <h2 className='text-lg font-semibold'>{t('Import API keys')}</h2>
        <Textarea
          value={content}
          onChange={(event) => setContent(event.target.value)}
          placeholder={t('One API key per line, or paste a JSON envelope')}
          rows={8}
        />
        <Button
          onClick={() => importMutation.mutate(content)}
          disabled={!content.trim() || importMutation.isPending}
        >
          {t('Import')}
        </Button>
      </section>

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
            <li
              key={token.id}
              className='flex items-center justify-between p-2'
            >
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

      <section className='space-y-2'>
        <h2 className='text-lg font-semibold'>{t('My accounts')}</h2>
        <div className='overflow-x-auto rounded border'>
          <table className='w-full text-sm'>
            <thead>
              <tr>
                <th className='p-2 text-left'>ID</th>
                <th className='p-2 text-left'>{t('Name')}</th>
                <th className='p-2 text-left'>{t('Vendor')}</th>
                <th className='p-2 text-left'>{t('Status')}</th>
                <th className='p-2 text-left'>{t('Review')}</th>
              </tr>
            </thead>
            <tbody>
              {accounts.map((account) => (
                <tr key={account.id}>
                  <td className='p-2'>{account.id}</td>
                  <td className='p-2'>{account.name}</td>
                  <td className='p-2'>{account.vendor}</td>
                  <td className='p-2'>{account.status}</td>
                  <td className='p-2'>
                    <span>{account.review_status}</span>
                    <Button
                      variant='destructive'
                      size='sm'
                      className='ml-2'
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

      <ConfirmDialog
        open={deletingAccount !== null}
        onOpenChange={(open) => !open && setDeletingAccount(null)}
        title={t('Delete supplier account')}
        desc={t('This action cannot be undone.')}
        destructive
        handleConfirm={() => {
          if (deletingAccount !== null) {
            deleteAccountMutation.mutate(deletingAccount)
          }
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
