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
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

type AuditItem = {
  id: number
  created_at: number
  action: string
  category: string
  success: boolean
  ip: string
  route: string
  content: string
}

type AuditPage = {
  items: AuditItem[]
  total: number
}

function listOwnAuditLogs(): Promise<AuditPage> {
  return fetch('/api/audit/self?page=1&page_size=50', {
    credentials: 'include',
  }).then(async (response) => {
    const payload = requireServerSuccess(await response.json()) as {
      data?: AuditPage
    }
    if (!payload.data) throw new Error('Missing audit page')
    return payload.data
  })
}

export function PortalLogs() {
  const { t } = useTranslation()
  const logsQuery = useQuery({
    queryKey: ['supplier-portal', 'audit-logs'],
    queryFn: listOwnAuditLogs,
  })

  if (logsQuery.isError) handleServerError(logsQuery.error)

  const logs = logsQuery.data?.items ?? []

  return (
    <div className='space-y-6'>
      <div>
        <h1 className='text-xl font-semibold'>{t('Operation Logs')}</h1>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t('Security and account events recorded for your main account')}
        </p>
      </div>

      <Card size='sm'>
        <CardHeader>
          <CardTitle>{t('Recent activity')}</CardTitle>
          <CardDescription>
            {t('Latest 50 events from the shared audit log')}
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-2'>
          {logs.map((entry) => (
            <div
              key={entry.id}
              className='border-border flex flex-wrap items-center gap-2 border-b py-2 last:border-0'
            >
              <span className='min-w-0 flex-1 truncate text-sm'>
                {entry.action}
              </span>
              <span className='text-muted-foreground text-xs'>
                {new Date(entry.created_at * 1000).toLocaleString()}
              </span>
              <Badge variant={entry.success ? 'secondary' : 'destructive'}>
                {entry.success ? t('Success') : t('Failed')}
              </Badge>
            </div>
          ))}
          {logs.length === 0 && (
            <p className='text-muted-foreground text-sm'>
              {t('No operation logs yet')}
            </p>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
