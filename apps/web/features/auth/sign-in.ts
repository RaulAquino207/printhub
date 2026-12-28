import { ApiError } from "@/lib/api"

/** What to tell the visitor when signing in fails. */
export function signInErrorMessage(err: unknown): string {
  if (err instanceof ApiError && err.code === "invalid_credentials") {
    return "Usuário ou senha incorretos."
  }
  if (err instanceof ApiError && err.code === "too_many_attempts") {
    const seconds = err.retryAfter ?? 60
    return `Muitas senhas erradas. Tente de novo em ${seconds} ${seconds === 1 ? "segundo" : "segundos"}.`
  }
  return "Não foi possível entrar. Verifique a conexão com a API e tente novamente."
}
