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
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { handleServerError } from '@/lib/handle-server-error'

import {
  bindSupplierAccount,
  listReviewAccounts,
  reviewSupplierAccount,
  unbindSupplierAccount,
  type SupplierReviewAccount,
} from '../api'

export function PortalReview() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [channelIds, setChannelIds] = useState<Record<number, string>>({})
  const [unbinding, setUnbinding] = useState<number | null>(null)
  const accountsQuery = useQuery({
    queryKey: ['supplier-portal', 'review-accounts'],
    queryFn: () => listReviewAccounts({ limit: 100 }),
  })
  const refresh = () =>
    queryClient.invalidateQueries({ queryKey: ['supplier-portal', 'review-accounts'] })

  const reviewMutation = useMutation({
    mutationFn: (values: { id: number; action: 'approve' | 'reject' }) =>
      reviewSupplierAccount(values.id, values.action),
    onSuccess: () => {
      toast.success(t('Supplier account reviewed'))
      refresh()
    },
    onError: (error) => handleServerError(error),
  })
  const bindMutation = useMutation({
    mutationFn: (values: { id: number; channelId: number }) =>
      bindSupplierAccount(values.id, values.channelId),
    onSuccess: () => {
      toast.success(t('Supplier account bound'))
      refresh()
    },
    onError: (error) => handleServerError(error),
  })
  const unbindMutation = useMutation({
    mutationFn: unbindSupplierAccount,
    onSuccess: () => {
      toast.success(t('Supplier account unbound'))
      refresh()
    },
    onError: (error) => handleServerError(error),
  })

  const accounts = (accountsQuery.data?.data?.data as { items?: SupplierReviewAccount[] } | undefined)?.items ?? []

  return (
    <div className='space-y-4'>
      <h2 className='text-lg font-semibold'>{t('Supplier account review')}</h2>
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
              <th className='p-2 text-left'>{t('Owner')}</th>
              <th className='p-2 text-left'>{t('Review')}</th>
              <th className='p-2 text-left'>{t('Bind')}</th>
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
                <td className='p-2'>{account.owner_user_id}</td>
                <td className='p-2'>
                  <span>{account.review_status}</span>
                  <Button
                    size='sm'
                    className='ml-2'
                    disabled={account.review_status === 'approved'}
                    onClick={() =>
                      reviewMutation.mutate({ id: account.id, action: 'approve' })
                    }
                  >
                    {t('Approve')}
                  </Button>
                  <Button
                    size='sm'
                    variant='destructive'
                    className='ml-2'
                    disabled={account.review_status === 'rejected'}
                    onClick={() =>
                      reviewMutation.mutate({ id: account.id, action: 'reject' })
                    }
                  >
                    {t('Reject')}
                  </Button>
                </td>
                <td className='p-2'>
                  <Input
                    className='w-24'
                    type='number'
                    placeholder='Channel ID'
                    value={channelIds[account.id] ?? ''}
                    onChange={(event) =>
                      setChannelIds((current) => ({
                        ...current,
                        [account.id]: event.target.value,
                      }))
                    }
                  />
                  <Button
                    size='sm'
                    className='ml-2'
                    disabled={
                      !channelIds[account.id] ||
                      account.review_status !== 'approved'
                    }
                    onClick={() =>
                      bindMutation.mutate({
                        id: account.id,
                        channelId: Number(channelIds[account.id]),
                      })
                    }
                  >
                    {t('Bind')}
                  </Button>
                  {account.channel_id > 0 && (
                    <>
                      <span className='ml-2'>#{account.channel_id}</span>
                      <Button
                        size='sm'
                        variant='destructive'
                        className='ml-2'
                        onClick={() => setUnbinding(account.id)}
                      >
                        {t('Unbind')}
                      </Button>
                    </>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <ConfirmDialog
        open={unbinding !== null}
        onOpenChange={(open) => !open && setUnbinding(null)}
        title={t('Unbind supplier account')}
        desc={t('This action cannot be undone.')}
        destructive
        handleConfirm={() => {
          if (unbinding !== null) unbindMutation.mutate(unbinding)
          setUnbinding(null)
        }}
      />
    </div>
  )
}
