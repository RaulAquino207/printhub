import { AppShell } from "@/app/app-shell"
import { PageHeader } from "@/components/page-header"

export default function NotFound() {
  return (
    <AppShell>
      <PageHeader
        title="Página não encontrada"
        description="Confira o endereço ou use o menu para continuar."
      />
    </AppShell>
  )
}
