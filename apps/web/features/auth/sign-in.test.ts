import { afterEach, expect, it, vi } from "vitest"

import { login } from "@/features/auth/auth"
import { signInErrorMessage } from "@/features/auth/sign-in"

afterEach(() => vi.restoreAllMocks())

async function messageFor(response: Response) {
  vi.spyOn(globalThis, "fetch").mockResolvedValue(response)
  return login("maria", "nope").then(
    () => undefined,
    (err: unknown) => signInErrorMessage(err)
  )
}

function refusal(
  status: number,
  code: string,
  headers?: Record<string, string>
) {
  return Response.json({ error: { code } }, { status, headers })
}

it.each([
  ["42", "Muitas senhas erradas. Tente de novo em 42 segundos."],
  ["1", "Muitas senhas erradas. Tente de novo em 1 segundo."],
])("says how long to wait when Retry-After is %s", async (wait, message) => {
  const response = refusal(429, "too_many_attempts", { "Retry-After": wait })

  expect(await messageFor(response)).toBe(message)
})

it("says the longest wait when the browser cannot read Retry-After", async () => {
  expect(await messageFor(refusal(429, "too_many_attempts"))).toBe(
    "Muitas senhas erradas. Tente de novo em 60 segundos."
  )
})

it("tells a wrong password from an API failure", async () => {
  expect(await messageFor(refusal(401, "invalid_credentials"))).toBe(
    "Usuário ou senha incorretos."
  )
  expect(await messageFor(refusal(500, "internal_error"))).toMatch(
    /^Não foi possível entrar/
  )
})
