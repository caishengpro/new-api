import { createFileRoute } from '@tanstack/react-router'

import { SupplierAccounts } from '@/features/supplier-accounts'

export const Route = createFileRoute('/_authenticated/supplier/accounts/')({
  component: SupplierAccounts,
})
