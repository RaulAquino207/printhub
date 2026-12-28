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
    ["?next=%2F%2F", "/"],
    ["?next=%2Ffila%2F..%2Fentrar", "/"],
    ["?next=%2F%2565ntrar", "/"],
    ["?next=%2F%25", "/"],
  ])("a signed-in visitor on /entrar%s goes to %s", (search, want) => {
    expect(redirectFor("authenticated", "/entrar", search)).toBe(want)
  })

  it("always leaves /entrar for a page of this app", () => {
    const app = "https://printhub.example"
    const parts = ["/", "\\", ".", "..", "%2e", "entrar", "%65ntrar", "fila"]
    parts.push("evil.example", "https:", "?a=1", "#b", "@", "\t", "%", "")
    const random = seededRandom(20261228)

    for (let i = 0; i < 5000; i++) {
      const next = Array.from(
        { length: 1 + Math.floor(random() * 7) },
        () => parts[Math.floor(random() * parts.length)]
      ).join("")
      const search = `?${new URLSearchParams({ next })}`
      const target = redirectFor("authenticated", "/entrar", search)

      const url = new URL(target!, `${app}/entrar`)
      expect(url.origin, next).toBe(app)
      expect(decodeURIComponent(url.pathname), next).not.toMatch(/^\/entrar/)
    }
  })
})

/** Same numbers on every run (mulberry32). */
function seededRandom(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}
