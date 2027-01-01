import { describe, expect, it } from "vitest"

import { failureMessage } from "@/features/jobs/messages"

describe("failureMessage", () => {
  // The document may have come out: printing again without looking wastes paper.
  it.each(["submit_timeout", "interrupted"])(
    "asks to check the printer before sending again: %s",
    (reason) => {
      expect(failureMessage(reason)).toContain("Confira na impressora")
    }
  )

  it.each([undefined, "a_new_reason"])("has a fallback: %s", (reason) => {
    expect(failureMessage(reason)).toBe("A impressão falhou.")
  })
})
