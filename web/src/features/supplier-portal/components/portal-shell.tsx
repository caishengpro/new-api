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
import { Link, useNavigate } from '@tanstack/react-router'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { useSystemConfig } from '@/hooks/use-system-config'
import { ROLE } from '@/lib/roles'

import { portalLogout } from '../api'
import { useSupplierPortalStore } from '../store'

export function PortalShell({
  current,
  children,
}: {
  current: 'accounts' | 'review'
  children: React.ReactNode
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useSupplierPortalStore((state) => state.bundle?.user)
  const clear = useSupplierPortalStore((state) => state.clear)
  const { systemName } = useSystemConfig()
  const logoutMutation = useMutation({
    mutationFn: portalLogout,
    onSuccess: () => {
      clear()
      void navigate({ to: '/supplier-portal/login', replace: true })
    },
    onError: () => {
      clear()
      void navigate({ to: '/supplier-portal/login', replace: true })
    },
  })

  return (
    <div className='bg-background text-foreground min-h-svh'>
      <header className='border-b'>
        <div className='mx-auto flex max-w-6xl flex-wrap items-center gap-3 px-4 py-3'>
          <Link to='/supplier-portal/accounts' className='font-semibold'>
            {systemName} · {t('Supplier Portal')}
          </Link>
          <nav aria-label={t('Supplier Portal navigation')} className='flex gap-1'>
            <Button
              variant={current === 'accounts' ? 'secondary' : 'ghost'}
              size='sm'
              onClick={() => void navigate({ to: '/supplier-portal/accounts' })}
            >
              {t('Supplier Accounts')}
            </Button>
            {user && user.role >= ROLE.ADMIN && (
              <Button
                variant={current === 'review' ? 'secondary' : 'ghost'}
                size='sm'
                onClick={() => void navigate({ to: '/supplier-portal/review' })}
              >
                {t('Supplier account review')}
              </Button>
            )}
          </nav>
          <div className='ml-auto flex items-center gap-2'>
            <span className='text-muted-foreground text-sm'>
              {user?.display_name || user?.username}
            </span>
            <Button
              variant='outline'
              size='sm'
              disabled={logoutMutation.isPending}
              onClick={() => {
                logoutMutation.mutate()
                toast.success(t('Signed out'))
              }}
            >
              {t('Sign out')}
            </Button>
          </div>
        </div>
      </header>
      <main className='mx-auto max-w-6xl px-4 py-6'>{children}</main>
    </div>
  )
}
