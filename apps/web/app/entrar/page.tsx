import type { Metadata } from "next"

import { PageHeader } from "@/components/page-header"
import { SignInForm } from "@/features/auth/sign-in-form"

export const metadata: Metadata = {
  title: "Entrar",
}

export default function SignInPage() {
  return (
    <div className="mx-auto flex w-full max-w-sm flex-col gap-8 pt-4 sm:pt-12">
      <PageHeader
        title="Entrar"
        description="Entre com sua conta do PrintHub."
      />
      <SignInForm />
    </div>
  )
}
