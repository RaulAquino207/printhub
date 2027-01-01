"use client"

import { useEffect, useRef, useState } from "react"
import { CircleAlert } from "lucide-react"

import { useSession } from "@/features/auth/session-provider"
import { PageHeader } from "@/components/page-header"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { ApiError } from "@/lib/api"
import { createFirstAccount } from "@/features/auth/auth"
import { PasswordInput } from "@/features/auth/password-input"
import { checkSession } from "@/features/auth/session"
import {
  errorsFromApi,
  INVALID_CODE,
  normalize,
  validateFirstAccess,
  type FirstAccessErrors,
  type FirstAccessField,
} from "@/features/auth/first-access"

const fields: {
  name: FirstAccessField
  label: string
  help: string
  type?: "password"
  autoComplete: string
}[] = [
  {
    name: "code",
    label: "Código de primeiro acesso",
    help: "Copie o código que aparece no log da API.",
    autoComplete: "off",
  },
  {
    name: "username",
    label: "Usuário",
    help: "Use de 3 a 32 caracteres. São aceitos a–z, 0–9, ponto (.), sublinhado (_) e hífen (-).",
    autoComplete: "username",
  },
  {
    name: "password",
    label: "Senha",
    help: "Use de 8 a 72 caracteres. Acentos e emojis contam como mais de um.",
    type: "password",
    autoComplete: "new-password",
  },
  {
    name: "confirmation",
    label: "Confirmar senha",
    help: "Digite a mesma senha de novo.",
    type: "password",
    autoComplete: "new-password",
  },
]

/** Creates the only account, with the code from the API log, and signs in. */
export function FirstAccessForm() {
  const session = useSession()
  const [values, setValues] = useState({
    code: "",
    username: "",
    password: "",
    confirmation: "",
  })
  const [passwordsVisible, setPasswordsVisible] = useState(false)
  const [errors, setErrors] = useState<FirstAccessErrors>({})
  const [status, setStatus] = useState<
    "editing" | "submitting" | "failed" | "closed"
  >("editing")
  const formRef = useRef<HTMLFormElement>(null)
  const alertRef = useRef<HTMLDivElement>(null)
  const submitting = status === "submitting"

  useEffect(() => {
    if (status === "failed") alertRef.current?.focus()
  }, [status])

  function showErrors(errors: FirstAccessErrors) {
    setErrors(errors)
    setStatus("editing")
    const first = fields.find(({ name }) => errors[name])
    if (first)
      formRef.current?.querySelector<HTMLElement>(`#${first.name}`)?.focus()
  }

  function change(name: FirstAccessField, value: string) {
    setValues({ ...values, [name]: value })
    setErrors({
      ...errors,
      [name]: undefined,
      // "Not the same" may no longer be true when either password changes.
      ...(name === "password" && { confirmation: undefined }),
    })
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (submitting) return
    const account = normalize(values)
    const invalid = validateFirstAccess(account)
    if (Object.keys(invalid).length > 0) {
      showErrors(invalid)
      return
    }

    setErrors({})
    setStatus("submitting")
    // The account may exist already: created in another tab, or by a request
    // whose answer was lost.
    const found = await checkSession()
    if (found.status === "authenticated") return session.signIn(found.user)
    if (found.status !== "setup")
      return setStatus(found.status === "anonymous" ? "closed" : "failed")

    try {
      session.signIn(await createFirstAccount(account))
    } catch (err) {
      const code = err instanceof ApiError ? err.code : undefined
      if (code === "setup_closed") setStatus("closed")
      else if (code === "invalid_setup_code") showErrors(INVALID_CODE)
      else if (code === "validation_failed")
        showErrors(errorsFromApi((err as ApiError).fields))
      else setStatus("failed")
    }
  }

  if (status === "closed") return <FirstAccessClosed />

  return (
    <>
      <PageHeader
        title="Criar a primeira conta"
        description="Crie a conta que você vai usar para entrar no PrintHub."
      />
      <form
        ref={formRef}
        onSubmit={submit}
        noValidate
        aria-busy={submitting}
        data-auth-view="first-access"
        className="flex flex-col gap-5"
      >
        <FieldGroup className="gap-3.5">
          {fields.map(({ name, label, help, type, autoComplete }) => {
            const error = errors[name]
            const input = {
              id: name,
              autoComplete,
              autoCapitalize: "none",
              spellCheck: false,
              required: true,
              "aria-invalid": !!error,
              "aria-describedby": error
                ? `${name}-help ${name}-error`
                : `${name}-help`,
              readOnly: submitting,
              className:
                "h-12 bg-card read-only:bg-muted dark:bg-card dark:read-only:bg-muted",
              value: values[name],
              onChange: (e: React.ChangeEvent<HTMLInputElement>) =>
                change(name, e.target.value),
            }
            return (
              <Field key={name} data-invalid={!!error}>
                <FieldLabel htmlFor={name}>{label}</FieldLabel>
                {type === "password" ? (
                  <PasswordInput
                    {...input}
                    label="senhas"
                    visible={passwordsVisible}
                    onVisibleChange={setPasswordsVisible}
                  />
                ) : (
                  <Input {...input} />
                )}
                <div className="flex flex-col gap-1">
                  <FieldDescription id={`${name}-help`}>
                    {help}
                  </FieldDescription>
                  {error && (
                    <FieldError
                      id={`${name}-error`}
                      className="flex items-start gap-1.5"
                    >
                      <CircleAlert
                        aria-hidden
                        className="mt-0.5 size-4 shrink-0"
                      />
                      {error}
                    </FieldError>
                  )}
                </div>
              </Field>
            )
          })}
        </FieldGroup>

        {status === "failed" && (
          <Alert ref={alertRef} tabIndex={-1} variant="destructive">
            <CircleAlert aria-hidden />
            <AlertTitle>
              Não foi possível confirmar a criação da conta.
            </AlertTitle>
            <AlertDescription>
              Verifique se a API está em execução e tente novamente.
            </AlertDescription>
          </Alert>
        )}

        {/* aria-disabled instead of disabled: the button keeps the focus. */}
        <Button
          type="submit"
          size="lg"
          variant={submitting ? "outline" : "default"}
          className="h-12 w-full aria-disabled:cursor-wait"
          aria-disabled={submitting}
        >
          {submitting ? "Criando conta…" : "Criar conta"}
        </Button>
      </form>
      {/* Outside the form: aria-busy silences what is inside it. */}
      <p role="status" className="sr-only">
        {submitting && "Criando conta…"}
      </p>
    </>
  )
}

/** Someone created the account first, e.g. in another tab. */
function FirstAccessClosed() {
  const session = useSession()
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => ref.current?.focus(), [])

  return (
    <>
      <div
        ref={ref}
        tabIndex={-1}
        className="rounded-md outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <PageHeader
          title="Primeiro acesso encerrado"
          description="A primeira conta já foi criada."
        />
      </div>
      {/* Checking the session again leads to the sign-in page. */}
      <Button size="lg" className="h-12 w-full" onClick={session.retry}>
        Ir para o login
      </Button>
    </>
  )
}
