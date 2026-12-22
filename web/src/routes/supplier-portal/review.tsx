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

import { PortalReview } from '@/features/supplier-portal/components/portal-review'
import { PortalShell } from '@/features/supplier-portal/components/portal-shell'
import { currentPortalBundle } from '@/features/supplier-portal/store'
import { ROLE } from '@/lib/roles'

export const Route = createFileRoute('/supplier-portal/review')({
  component: SupplierPortalReview,
  beforeLoad: () => {
    const bundle = currentPortalBundle()
    if (!bundle) {
      throw redirect({ to: '/supplier-portal/login', replace: true })
    }
    if (bundle.user.role < ROLE.ADMIN) {
      throw redirect({ to: '/supplier-portal/accounts', replace: true })
    }
  },
})

function SupplierPortalReview() {
  return (
    <PortalShell current='review'>
      <PortalReview />
    </PortalShell>
  )
}
