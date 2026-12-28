import { describe, expect, it } from "vitest"

import { redirectFor } from "@/features/auth/routes"

describe("redirectFor", () => {
  it.each([
    ["setup", "/", "/primeiro-acesso"],
    ["setup", "/entrar", "/primeiro-acesso"],
    ["setup", "/primeiro-acesso", null],
    ["anonymous", "/fila", "/entrar?next=%2Ffila"],
    ["anonymous", "/entrar", null],
    ["anonymous", "/primeiro-acesso", "/entrar"],
    ["authenticated", "/fila", null],
    ["authenticated", "/entrar", null],
    ["authenticated", "/primeiro-acesso", "/"],
    ["loading", "/primeiro-acesso", null],
    ["error", "/primeiro-acesso", null],
  ] as const)("%s on %s goes to %s", (status, pathname, want) => {
    expect(redirectFor(status, pathname)).toBe(want)
  })
})
