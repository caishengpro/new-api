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

export function PortalSettings() {
  const { t } = useTranslation()

  return (
    <div className='space-y-6'>
      <div>
        <h1 className='text-xl font-semibold'>{t('Settings')}</h1>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t(
            'Supplier portal preferences and API token management are available in the account pool'
          )}
        </p>
      </div>
      <Card size='sm'>
        <CardHeader>
          <CardTitle>{t('Supplier API token')}</CardTitle>
          <CardDescription>
            {t('Machine credentials for automated onboarding scripts')}
          </CardDescription>
        </CardHeader>
        <CardContent className='text-sm'>
          {t(
            'Create, inspect and revoke tokens in the Account Pool page. Browser sessions do not need an API token.'
          )}
        </CardContent>
      </Card>
    </div>
  )
}
