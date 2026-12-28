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
    ["authenticated", "/entrar", "/"],
    ["authenticated", "/primeiro-acesso", "/"],
    ["loading", "/primeiro-acesso", null],
    ["error", "/primeiro-acesso", null],
  ] as const)("%s on %s goes to %s", (status, pathname, want) => {
    expect(redirectFor(status, pathname)).toBe(want)
  })

  it.each([
    ["?next=%2Ffila", "/fila"],
    ["?next=%2Ffila%3Fpagina%3D2", "/fila?pagina=2"],
    ["", "/"],
    ["?next=", "/"],
    ["?next=%2Fentrar", "/"],
    ["?next=https%3A%2F%2Fevil.example", "/"],
    ["?next=%2F%2Fevil.example", "/"],
  ])("a signed-in visitor on /entrar%s goes to %s", (search, want) => {
    expect(redirectFor("authenticated", "/entrar", search)).toBe(want)
  })
})
