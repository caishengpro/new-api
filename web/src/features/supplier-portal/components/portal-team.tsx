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
import { useTranslation } from 'react-i18next'

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'

import { useSupplierPortalStore } from '../store'

export function PortalTeam() {
  const { t } = useTranslation()
  const user = useSupplierPortalStore((state) => state.bundle?.user)

  return (
    <div className='space-y-6'>
      <div>
        <h1 className='text-xl font-semibold'>{t('Team Management')}</h1>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t(
            'Supplier portal accounts are currently individual; team roles are managed in the main dashboard'
          )}
        </p>
      </div>
      <Card size='sm'>
        <CardHeader>
          <CardTitle>{t('Current member')}</CardTitle>
          <CardDescription>
            {t('Your supplier portal identity')}
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-1 text-sm'>
          <p>{user?.display_name || user?.username || t('Unknown')}</p>
          <p className='text-muted-foreground'>{user?.username}</p>
        </CardContent>
      </Card>
    </div>
  )
}
