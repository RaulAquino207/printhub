import { afterEach, describe, expect, it, vi } from "vitest"

import { checkSession } from "@/features/auth/session"

afterEach(() => vi.restoreAllMocks())

/** Answers each path of the API; undefined never answers. */
function mockApi(answers: Record<string, Response | undefined>) {
  vi.spyOn(globalThis, "fetch").mockImplementation((url, init) => {
    const answer = answers[new URL(String(url)).pathname]
    if (answer) return Promise.resolve(answer)
    return new Promise((_, reject) => {
      init!.signal!.addEventListener("abort", () =>
        reject(init!.signal!.reason)
      )
    })
  })
}

const me = "/api/v1/auth/me"
const setup = "/api/v1/auth/setup"
const json = (status: number, body: unknown) => Response.json(body, { status })
const signedOut = () => json(401, { error: { code: "unauthenticated" } })

describe("checkSession", () => {
  it("finds who is signed in", async () => {
    mockApi({ [me]: json(200, { user: { username: "maria" } }) })
    expect(await checkSession()).toEqual({
      status: "authenticated",
      user: { username: "maria" },
    })
  })

  it.each([
    [json(200, { open: true }), "setup"],
    [json(200, { open: false }), "anonymous"],
    [json(500, {}), "error"],
  ])("without a session, first access decides (%#)", async (answer, status) => {
    mockApi({ [me]: signedOut(), [setup]: answer })
    expect(await checkSession()).toEqual({ status })
  })

  it("reports a failing API", async () => {
    mockApi({ [me]: json(500, {}) })
    expect(await checkSession()).toEqual({ status: "error" })
  })

  it.each([
    ["the session", {}],
    ["first access", { [me]: signedOut() }],
  ])("gives up when %s never answers", async (_, answers) => {
    const deadline = new AbortController()
    vi.spyOn(AbortSignal, "timeout").mockReturnValue(deadline.signal)
    mockApi(answers)

    const session = checkSession()
    await vi.waitFor(() =>
      expect(fetch).toHaveBeenCalledTimes(Object.keys(answers).length + 1)
    )
    deadline.abort()

    expect(await session).toEqual({ status: "error" })
  })
})
