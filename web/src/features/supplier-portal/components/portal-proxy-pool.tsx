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
import { formatNumber } from '@/lib/format'

import { listSupplierAccounts, type SupplierPortalAccount } from '../api'

export function PortalProxyPool() {
  const { t } = useTranslation()
  const accountsQuery = useQuery({
    queryKey: ['supplier-portal', 'accounts'],
    queryFn: () => listSupplierAccounts({ limit: 100 }),
  })
  const accounts: SupplierPortalAccount[] =
    accountsQuery.data?.data?.data?.items ?? []
  const withProxy = accounts.filter((account) => account.proxy_configured)
  const withoutProxy = accounts.length - withProxy.length

  return (
    <div className='space-y-6'>
      <div>
        <h1 className='text-xl font-semibold'>{t('IP Proxy Pool')}</h1>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t(
            'Independent outbound proxies are bound per account during onboarding'
          )}
        </p>
      </div>

      <div className='grid gap-4 sm:grid-cols-3'>
        <Card size='sm'>
          <CardHeader>
            <CardDescription>{t('Accounts with proxy')}</CardDescription>
            <CardTitle className='text-2xl'>
              {formatNumber(withProxy.length)}
            </CardTitle>
          </CardHeader>
        </Card>
        <Card size='sm'>
          <CardHeader>
            <CardDescription>{t('Accounts without proxy')}</CardDescription>
            <CardTitle className='text-2xl'>
              {formatNumber(withoutProxy)}
            </CardTitle>
          </CardHeader>
        </Card>
        <Card size='sm'>
          <CardHeader>
            <CardDescription>{t('Proxy credentials')}</CardDescription>
            <CardTitle className='text-sm'>{t('Stored encrypted')}</CardTitle>
          </CardHeader>
        </Card>
      </div>

      <Card size='sm'>
        <CardHeader>
          <CardTitle>{t('Bound accounts')}</CardTitle>
          <CardDescription>
            {t('Proxy values are hidden; only binding status is shown')}
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-2'>
          {withProxy.map((account) => (
            <div
              key={account.id}
              className='border-border flex items-center gap-2 border-b py-2 last:border-0'
            >
              <span className='min-w-0 flex-1 truncate text-sm'>
                {account.name}
              </span>
              <span className='text-muted-foreground text-xs'>
                {account.vendor}
              </span>
              <Badge variant='secondary'>{t('Configured')}</Badge>
            </div>
          ))}
          {withProxy.length === 0 && (
            <p className='text-muted-foreground text-sm'>
              {t('No accounts have an independent proxy configured')}
            </p>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
