import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'

import {
  createSupplierToken,
  deleteSupplierAccount,
  deleteSupplierToken,
  getSupplierAccounts,
  getSupplierTokens,
  importSupplierKeys,
} from './api'

export function SupplierAccounts() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [content, setContent] = useState('')
  const [tokenName, setTokenName] = useState('')
  const [newToken, setNewToken] = useState('')
  const [deletingAccount, setDeletingAccount] = useState<number | null>(null)
  const [deletingToken, setDeletingToken] = useState<number | null>(null)

  const accountsQuery = useQuery({
    queryKey: ['supplier', 'accounts'],
    queryFn: () => getSupplierAccounts({ limit: 100 }),
  })
  const tokensQuery = useQuery({
    queryKey: ['supplier', 'tokens'],
    queryFn: getSupplierTokens,
  })

  const importMutation = useMutation({
    mutationFn: importSupplierKeys,
    onSuccess: (data) => {
      toast.success(data.message || t('Supplier accounts imported'))
      setContent('')
      queryClient.invalidateQueries({ queryKey: ['supplier', 'accounts'] })
    },
    onError: (error) => handleServerError(error),
  })
  const createTokenMutation = useMutation({
    mutationFn: createSupplierToken,
    onSuccess: (data) => {
      if (data.success && data.data?.token) {
        setNewToken(data.data.token)
        toast.success(t('Supplier API token created'))
      }
      setTokenName('')
      queryClient.invalidateQueries({ queryKey: ['supplier', 'tokens'] })
    },
    onError: (error) => handleServerError(error),
  })
  const deleteAccountMutation = useMutation({
    mutationFn: deleteSupplierAccount,
    onSuccess: () => {
      toast.success(t('Supplier account deleted'))
      queryClient.invalidateQueries({ queryKey: ['supplier', 'accounts'] })
    },
    onError: (error) => handleServerError(error),
  })
  const deleteTokenMutation = useMutation({
    mutationFn: deleteSupplierToken,
    onSuccess: () => {
      toast.success(t('Supplier API token deleted'))
      queryClient.invalidateQueries({ queryKey: ['supplier', 'tokens'] })
    },
    onError: (error) => handleServerError(error),
  })

  const accounts = accountsQuery.data?.data?.items ?? []
  const tokens = tokensQuery.data?.data ?? []

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Supplier Accounts')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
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
            <h2 className='text-lg font-semibold'>
              {t('Supplier API tokens')}
            </h2>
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
        </div>
      </SectionPageLayout.Content>

      <ConfirmDialog
        open={deletingAccount !== null}
        onOpenChange={(open) => !open && setDeletingAccount(null)}
        title={t('Delete supplier account')}
        desc={t('This action cannot be undone.')}
        destructive
        handleConfirm={() => {
          if (deletingAccount !== null)
            deleteAccountMutation.mutate(deletingAccount)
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
    </SectionPageLayout>
  )
}
