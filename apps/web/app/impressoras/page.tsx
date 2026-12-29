import type { Metadata } from "next"

import { PageHeader } from "@/components/page-header"
import { PrintersScreen } from "@/features/printers/printers-screen"

export const metadata: Metadata = {
  title: "Impressoras",
}

export default function PrintersPage() {
  return (
    <div className="flex flex-col gap-8">
      <PageHeader
        id="impressoras"
        title="Impressoras"
        description="Conecte o servidor de impressão e cadastre as impressoras."
      />
      <PrintersScreen />
    </div>
  )
}
