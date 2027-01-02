import { describe, expect, it } from "vitest"

import { redirectFor } from "@/features/auth/routes"

describe("redirectFor", () => {
  it.each([
    ["setup", "/", "/setup"],
    ["setup", "/login", "/setup"],
    ["setup", "/setup", null],
    ["anonymous", "/queue", "/login?next=%2Fqueue"],
    ["anonymous", "/login", null],
    ["anonymous", "/setup", "/login"],
    ["authenticated", "/queue", null],
    ["authenticated", "/login", "/"],
    ["authenticated", "/setup", "/"],
    ["loading", "/setup", null],
    ["error", "/setup", null],
  ] as const)("%s on %s goes to %s", (status, pathname, want) => {
    expect(redirectFor(status, pathname)).toBe(want)
  })

  it.each([
    ["?next=%2Fqueue", "/queue"],
    ["?next=%2Fqueue%3Fpagina%3D2", "/queue?pagina=2"],
    ["", "/"],
    ["?next=", "/"],
    ["?next=%2Flogin", "/"],
    ["?next=https%3A%2F%2Fevil.example", "/"],
    ["?next=%2F%2Fevil.example", "/"],
    ["?next=%2F%2F", "/"],
    ["?next=%2Fqueue%2F..%2Flogin", "/"],
    ["?next=%2F%256cogin", "/"],
    ["?next=%2F%25", "/"],
  ])("a signed-in visitor on /login%s goes to %s", (search, want) => {
    expect(redirectFor("authenticated", "/login", search)).toBe(want)
  })

  it("always leaves /login for a page of this app", () => {
    const app = "https://printhub.example"
    const parts = ["/", "\\", ".", "..", "%2e", "login", "%6cogin", "queue"]
    parts.push("evil.example", "https:", "?a=1", "#b", "@", "\t", "%", "")
    const random = seededRandom(20261228)

    for (let i = 0; i < 5000; i++) {
      const next = Array.from(
        { length: 1 + Math.floor(random() * 7) },
        () => parts[Math.floor(random() * parts.length)]
      ).join("")
      const search = `?${new URLSearchParams({ next })}`
      const target = redirectFor("authenticated", "/login", search)

      const url = new URL(target!, `${app}/login`)
      expect(url.origin, next).toBe(app)
      expect(decodeURIComponent(url.pathname), next).not.toMatch(/^\/login/)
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
