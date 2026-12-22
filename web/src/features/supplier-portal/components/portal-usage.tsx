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
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { formatNumber } from '@/lib/format'

import {
  listSupplierAccounts,
  listSupplierBatches,
  type SupplierBatch,
  type SupplierPortalAccount,
} from '../api'

export function PortalUsage() {
  const { t } = useTranslation()
  const accountsQuery = useQuery({
    queryKey: ['supplier-portal', 'accounts'],
    queryFn: () => listSupplierAccounts({ limit: 100 }),
  })
  const batchesQuery = useQuery({
    queryKey: ['supplier-portal', 'batches'],
    queryFn: listSupplierBatches,
  })

  const accounts: SupplierPortalAccount[] =
    accountsQuery.data?.data?.data?.items ?? []
  const active = accounts.filter(
    (account) => account.status === 'active'
  ).length
  const bound = accounts.filter((account) => account.channel_id > 0).length
  const batches: SupplierBatch[] = batchesQuery.data?.data?.data ?? []

  return (
    <div className='space-y-6'>
      <div>
        <h1 className='text-xl font-semibold'>{t('Usage Analysis')}</h1>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t(
            'Pool onboarding and channel binding overview; gateway token usage is billed separately'
          )}
        </p>
      </div>

      <Tabs defaultValue='summary'>
        <TabsList>
          <TabsTrigger value='summary'>{t('Summary')}</TabsTrigger>
          <TabsTrigger value='details'>{t('Details')}</TabsTrigger>
        </TabsList>
        <TabsContent
          value='summary'
          className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'
        >
          <Card size='sm'>
            <CardHeader>
              <CardDescription>{t('Available accounts')}</CardDescription>
              <CardTitle className='text-2xl'>{formatNumber(active)}</CardTitle>
            </CardHeader>
          </Card>
          <Card size='sm'>
            <CardHeader>
              <CardDescription>{t('Bound channels')}</CardDescription>
              <CardTitle className='text-2xl'>{formatNumber(bound)}</CardTitle>
            </CardHeader>
          </Card>
          <Card size='sm'>
            <CardHeader>
              <CardDescription>{t('Import batches')}</CardDescription>
              <CardTitle className='text-2xl'>
                {formatNumber(batches.length)}
              </CardTitle>
            </CardHeader>
          </Card>
          <Card size='sm'>
            <CardHeader>
              <CardDescription>{t('Gateway billing')}</CardDescription>
              <CardTitle className='text-sm'>
                {t('Handled by the main dashboard')}
              </CardTitle>
            </CardHeader>
          </Card>
        </TabsContent>
        <TabsContent value='details'>
          <Card size='sm'>
            <CardHeader>
              <CardTitle>{t('Import history')}</CardTitle>
              <CardDescription>
                {t('Batch import results for this supplier')}
              </CardDescription>
            </CardHeader>
            <CardContent className='space-y-2'>
              {batches.map((batch) => (
                <div
                  key={batch.id}
                  className='border-border flex items-center gap-2 border-b py-2 last:border-0'
                >
                  <span className='min-w-0 flex-1 truncate text-sm'>
                    {batch.vendor || t('Unknown')}
                  </span>
                  <Badge variant='outline'>
                    {formatNumber(batch.total)} {t('Total')}
                  </Badge>
                  <Badge variant='secondary'>
                    {formatNumber(batch.success)} {t('Success')}
                  </Badge>
                  <Badge variant='destructive'>
                    {formatNumber(batch.failed)} {t('Failed')}
                  </Badge>
                </div>
              ))}
              {batches.length === 0 && (
                <p className='text-muted-foreground text-sm'>
                  {t('No import batches yet')}
                </p>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>
    </div>
  )
}
