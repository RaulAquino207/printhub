"use client"

import { useState } from "react"
import { ArrowRight, CircleAlert } from "lucide-react"

import { useSession } from "@/features/auth/session-provider"
import { Alert, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { login } from "@/features/auth/auth"
import { PasswordInput } from "@/features/auth/password-input"
import { signInErrorMessage } from "@/features/auth/sign-in"

export function SignInForm() {
  const session = useSession()
  const [username, setUsername] = useState("")
  const [password, setPassword] = useState("")
  const [passwordVisible, setPasswordVisible] = useState(false)
  const [error, setError] = useState<string>()
  const [submitting, setSubmitting] = useState(false)

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setError(undefined)
    if (!username || !password) {
      setError("Informe o usuário e a senha.")
      return
    }
    setSubmitting(true)
    try {
      session.signIn(await login(username.trim().toLowerCase(), password))
    } catch (err) {
      setError(signInErrorMessage(err))
      setPassword("")
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate className="flex flex-col gap-5">
      <FieldGroup className="gap-5">
        <Field>
          <FieldLabel htmlFor="username">Usuário</FieldLabel>
          <Input
            id="username"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            className="h-12 bg-card dark:bg-card"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            disabled={submitting}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="password">Senha</FieldLabel>
          <PasswordInput
            id="password"
            label="senha"
            visible={passwordVisible}
            onVisibleChange={setPasswordVisible}
            autoComplete="current-password"
            className="h-12 bg-card dark:bg-card"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            disabled={submitting}
          />
        </Field>
      </FieldGroup>

      {error && (
        <Alert variant="destructive">
          <CircleAlert aria-hidden />
          <AlertTitle>{error}</AlertTitle>
        </Alert>
      )}

      <Button
        type="submit"
        size="lg"
        className="h-12 w-full"
        disabled={submitting}
      >
        {submitting ? "Entrando…" : "Entrar"}
        {!submitting && <ArrowRight aria-hidden />}
      </Button>
    </form>
  )
}
