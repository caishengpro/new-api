import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { handleServerError } from '@/lib/handle-server-error'

import {
  bindSupplierAccount,
  getAdminSupplierAccounts,
  reviewSupplierAccount,
  unbindSupplierAccount,
} from '../supplier-accounts/api'

export function AdminSupplierAccounts() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [channelIds, setChannelIds] = useState<Record<number, string>>({})
  const [unbinding, setUnbinding] = useState<number | null>(null)
  const accountsQuery = useQuery({
    queryKey: ['supplier', 'admin-accounts'],
    queryFn: () => getAdminSupplierAccounts({ limit: 100 }),
  })
  const refresh = () =>
    queryClient.invalidateQueries({ queryKey: ['supplier', 'admin-accounts'] })
  const reviewMutation = useMutation({
    mutationFn: ({
      id,
      action,
    }: {
      id: number
      action: 'approve' | 'reject'
    }) => reviewSupplierAccount(id, action),
    onSuccess: () => {
      toast.success(t('Supplier account reviewed'))
      refresh()
    },
    onError: (error) => handleServerError(error),
  })
  const bindMutation = useMutation({
    mutationFn: ({ id, channelId }: { id: number; channelId: number }) =>
      bindSupplierAccount(id, channelId),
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
  const accounts = accountsQuery.data?.data?.items ?? []

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Supplier account review')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='overflow-x-auto rounded border'>
          <table className='w-full text-sm'>
            <thead>
              <tr>
                <th className='p-2 text-left'>ID</th>
                <th className='p-2 text-left'>{t('Name')}</th>
                <th className='p-2 text-left'>{t('Vendor')}</th>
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
                  <td className='p-2'>{account.owner_user_id}</td>
                  <td className='p-2'>
                    <span>{account.review_status}</span>
                    <Button
                      size='sm'
                      className='ml-2'
                      disabled={account.review_status === 'approved'}
                      onClick={() =>
                        reviewMutation.mutate({
                          id: account.id,
                          action: 'approve',
                        })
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
                        reviewMutation.mutate({
                          id: account.id,
                          action: 'reject',
                        })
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
      </SectionPageLayout.Content>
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
    </SectionPageLayout>
  )
}
