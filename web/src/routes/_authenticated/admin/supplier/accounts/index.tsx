import { createFileRoute, redirect } from '@tanstack/react-router'

import { AdminSupplierAccounts } from '@/features/admin-supplier-accounts'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute(
  '/_authenticated/admin/supplier/accounts/'
)({
  beforeLoad: () => {
    const { auth } = useAuthStore.getState()
    if (!auth.user || auth.user.role < ROLE.ADMIN) {
      throw redirect({ to: '/403' })
    }
  },
  component: AdminSupplierAccounts,
})
