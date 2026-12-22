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
import { createFileRoute, redirect } from '@tanstack/react-router'
import { z } from 'zod'

import { PortalOverview } from '@/features/supplier-portal/components/portal-overview'
import { PortalShell } from '@/features/supplier-portal/components/portal-shell'
import { currentPortalBundle } from '@/features/supplier-portal/store'

const supplierOverviewSearchSchema = z.object({
  range: z
    .enum(['1h', '6h', '24h', '7d', '30d'])
    .optional()
    .catch('1h'),
  vendor: z.string().max(64).optional().catch(''),
})

export const Route = createFileRoute('/supplier-portal/overview')({
  validateSearch: supplierOverviewSearchSchema,
  component: SupplierPortalOverview,
  beforeLoad: () => {
    if (!currentPortalBundle()) {
      throw redirect({ to: '/supplier-portal/login', replace: true })
    }
  },
})

function SupplierPortalOverview() {
  return (
    <PortalShell current='overview'>
      <PortalOverview />
    </PortalShell>
  )
}
