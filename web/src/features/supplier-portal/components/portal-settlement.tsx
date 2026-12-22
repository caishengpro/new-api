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

export function PortalSettlement() {
  const { t } = useTranslation()

  return (
    <div className='space-y-6'>
      <div>
        <h1 className='text-xl font-semibold'>{t('Settlement & Billing')}</h1>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t(
            'Supplier portal handles account onboarding only; consumption is billed in the main dashboard'
          )}
        </p>
      </div>
      <Card size='sm'>
        <CardHeader>
          <CardTitle>{t('Billing boundary')}</CardTitle>
          <CardDescription>
            {t('Why there are no settlement rows here yet')}
          </CardDescription>
        </CardHeader>
        <CardContent className='space-y-2 text-sm'>
          <p>
            {t(
              'Suppliers submit upstream accounts; they do not consume gateway tokens.'
            )}
          </p>
          <p className='text-muted-foreground'>
            {t(
              'Token usage and settlement belong to gateway users and are handled by the main system.'
            )}
          </p>
        </CardContent>
      </Card>
    </div>
  )
}
