import { afterEach, expect, it, vi } from "vitest"

import { createFirstAccount } from "@/features/auth/auth"

afterEach(() => vi.restoreAllMocks())

it("does not send the confirmation of the password", async () => {
  const fetch = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValue(Response.json({ user: { username: "maria" } }))
  const account = { code: "abc", username: "maria", password: "correct horse" }
  const typed = { ...account, confirmation: "correct horse" }

  await createFirstAccount(typed)

  expect(JSON.parse(fetch.mock.calls[0][1]?.body as string)).toEqual(account)
})
