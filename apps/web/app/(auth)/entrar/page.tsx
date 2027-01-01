import type { Metadata } from "next"

import { PageHeader } from "@/components/page-header"
import { SignInForm } from "@/features/auth/sign-in-form"

export const metadata: Metadata = {
  title: "Entrar",
}

export default function SignInPage() {
  return (
    <>
      <PageHeader
        title="Entrar"
        description="Entre com sua conta do PrintHub."
      />
      <SignInForm />
    </>
  )
}
