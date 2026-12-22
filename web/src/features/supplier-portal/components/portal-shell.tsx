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
import { Link } from '@tanstack/react-router'
import {
  ChartNoAxesCombined,
  ClipboardList,
  DatabaseZap,
  Gauge,
  Globe2,
  ListChecks,
  ScrollText,
  Settings2,
  Users,
  Wallet,
} from 'lucide-react'
import type { ComponentType } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
  useSidebar,
} from '@/components/ui/sidebar'
import { useSystemConfig } from '@/hooks/use-system-config'
import { ROLE } from '@/lib/roles'
import { cn } from '@/lib/utils'

import { portalLogout } from '../api'
import { useSupplierPortalStore } from '../store'

type PortalSection =
  | 'overview'
  | 'accounts'
  | 'review'
  | 'proxy-pool'
  | 'usage'
  | 'team'
  | 'settlement'
  | 'logs'
  | 'settings'

type PortalNavItem = {
  key: PortalSection
  title: string
  icon: ComponentType<{ className?: string }>
  to: string
  adminOnly?: boolean
}

type PortalNavGroup = {
  label: string
  items: PortalNavItem[]
}

function portalNavGroups(
  t: (key: string) => string,
  isAdmin: boolean
): PortalNavGroup[] {
  const groups: PortalNavGroup[] = [
    {
      label: t('Overview'),
      items: [
        {
          key: 'overview',
          title: t('Overview'),
          icon: Gauge,
          to: '/supplier-portal/overview',
        },
        {
          key: 'usage',
          title: t('Usage Analysis'),
          icon: ChartNoAxesCombined,
          to: '/supplier-portal/usage',
        },
      ],
    },
    {
      label: t('Pool Management'),
      items: [
        {
          key: 'accounts',
          title: t('Account Pool'),
          icon: DatabaseZap,
          to: '/supplier-portal/accounts',
        },
        {
          key: 'proxy-pool',
          title: t('IP Proxy Pool'),
          icon: Globe2,
          to: '/supplier-portal/proxy-pool',
        },
      ],
    },
    {
      label: t('Team Management'),
      items: [
        {
          key: 'team',
          title: t('Team Management'),
          icon: Users,
          to: '/supplier-portal/team',
        },
      ],
    },
    {
      label: t('Settlement Management'),
      items: [
        {
          key: 'settlement',
          title: t('Settlement & Billing'),
          icon: Wallet,
          to: '/supplier-portal/settlement',
        },
      ],
    },
    {
      label: t('System'),
      items: [
        {
          key: 'logs',
          title: t('Operation Logs'),
          icon: ScrollText,
          to: '/supplier-portal/logs',
        },
        {
          key: 'review',
          title: t('Supplier account review'),
          icon: ClipboardList,
          to: '/supplier-portal/review',
          adminOnly: true,
        },
      ],
    },
  ]

  if (isAdmin) return groups
  return groups.map((group) => ({
    ...group,
    items: group.items.filter((item) => !item.adminOnly),
  }))
}

function PortalNavGroups({
  current,
  isAdmin,
}: {
  current: PortalSection
  isAdmin: boolean
}) {
  const { t } = useTranslation()
  const { isMobile, setOpenMobile } = useSidebar()

  return (
    <>
      {portalNavGroups(t, isAdmin).map((group) => (
        <SidebarGroup key={group.label} className='px-2 py-1'>
          <SidebarGroupLabel className='text-muted-foreground/70 px-2 text-[11px] font-medium tracking-wider uppercase'>
            {group.label}
          </SidebarGroupLabel>
          <SidebarMenu>
            {group.items.map((item) => (
              <SidebarMenuItem key={item.key}>
                <SidebarMenuButton
                  isActive={current === item.key}
                  tooltip={item.title}
                  render={
                    <Link
                      to={item.to}
                      preload={isMobile ? false : undefined}
                      onClick={() => setOpenMobile(false)}
                    />
                  }
                >
                  <item.icon className='shrink-0' />
                  <span className='min-w-0 flex-1 truncate'>{item.title}</span>
                </SidebarMenuButton>
              </SidebarMenuItem>
            ))}
          </SidebarMenu>
        </SidebarGroup>
      ))}
    </>
  )
}

function PortalUserMenu({
  current,
  onSignOut,
}: {
  current: PortalSection
  onSignOut: () => void
}) {
  const { t } = useTranslation()
  const user = useSupplierPortalStore((state) => state.bundle?.user)
  const displayName = user?.display_name || user?.username || ''
  const initial = displayName.slice(0, 1).toUpperCase()

  return (
    <SidebarGroup className='px-2 py-2'>
      <div className='border-border flex items-center gap-2 border-t px-2 pt-3'>
        <div className='bg-muted flex size-8 shrink-0 items-center justify-center rounded-full text-xs font-semibold'>
          {initial}
        </div>
        <div className='min-w-0 flex-1'>
          <p className='truncate text-sm font-medium'>{displayName}</p>
          <p className='text-muted-foreground truncate text-xs'>
            {user?.role === ROLE.ADMIN ? t('Administrator') : t('Supplier')}
          </p>
        </div>
        <Button
          variant='ghost'
          size='icon-sm'
          aria-label={t('Sign out')}
          title={t('Sign out')}
          onClick={onSignOut}
        >
          <ListChecks className='size-4' />
        </Button>
      </div>
      {current !== 'settings' && (
        <SidebarMenu className='mt-1'>
          <SidebarMenuItem>
            <SidebarMenuButton
              tooltip={t('Settings')}
              render={<Link to='/supplier-portal/settings' />}
            >
              <Settings2 className='shrink-0' />
              <span>{t('Settings')}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      )}
    </SidebarGroup>
  )
}

export function PortalShell({
  current,
  children,
}: {
  current: PortalSection
  children: React.ReactNode
}) {
  const { t } = useTranslation()
  const { systemName } = useSystemConfig()
  const user = useSupplierPortalStore((state) => state.bundle?.user)
  const clear = useSupplierPortalStore((state) => state.clear)
  const isAdmin = Boolean(user && user.role >= ROLE.ADMIN)

  const signOut = () => {
    void portalLogout().finally(() => {
      clear()
      window.location.assign('/supplier-portal/login')
    })
  }

  return (
    <SidebarProvider className='min-h-svh'>
      <Sidebar collapsible='icon' variant='inset' className={cn('border-r')}>
        <SidebarHeader className='border-b px-4 py-3'>
          <div className='flex min-w-0 items-center gap-2'>
            <SidebarTrigger className='shrink-0' />
            <Link
              to='/supplier-portal/overview'
              className='truncate font-semibold'
            >
              {systemName} · {t('Supplier Portal')}
            </Link>
          </div>
        </SidebarHeader>
        <SidebarContent className='py-2'>
          <PortalNavGroups current={current} isAdmin={isAdmin} />
        </SidebarContent>
        <SidebarFooter className='mt-auto'>
          <PortalUserMenu current={current} onSignOut={signOut} />
        </SidebarFooter>
        <SidebarRail />
      </Sidebar>
      <div className='flex min-w-0 flex-1 flex-col'>
        <header className='bg-background/80 sticky top-0 z-30 flex h-12 items-center gap-2 border-b px-4 backdrop-blur'>
          <span className='text-muted-foreground text-sm'>
            {systemName} · {t('Supplier Portal')}
          </span>
          <span className='ml-auto text-sm font-medium'>
            {
              portalNavGroups(t, isAdmin)
                .flatMap((group) => group.items)
                .find((item) => item.key === current)?.title
            }
          </span>
        </header>
        <main className='min-h-0 flex-1 overflow-y-auto p-4 sm:p-6'>
          <div className='mx-auto w-full max-w-6xl'>{children}</div>
        </main>
      </div>
    </SidebarProvider>
  )
}
