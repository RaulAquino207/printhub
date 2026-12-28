import { describe, expect, it } from "vitest"

import {
  errorsFromApi,
  normalize,
  validateFirstAccess,
} from "@/features/auth/first-access"

const valid = {
  code: "abc",
  username: "maria",
  password: "correct horse",
  confirmation: "correct horse",
}

/** The fields with an error when one value of a valid form changes. */
function invalidFields(change: Partial<typeof valid>) {
  return Object.keys(validateFirstAccess({ ...valid, ...change }))
}

describe("validateFirstAccess", () => {
  it("reports every empty field at once", () => {
    expect(
      validateFirstAccess({
        code: "",
        username: "",
        password: "",
        confirmation: "",
      })
    ).toEqual({
      code: "Informe o código de primeiro acesso.",
      username: "Informe o usuário.",
      password: "Informe a senha.",
      confirmation: "Repita a senha.",
    })
  })

  it.each(["abc", "a".repeat(32), "maria.silva_2-x"])(
    "accepts the username %j",
    (username) => expect(invalidFields({ username })).toEqual([])
  )

  it.each(["ab", "a".repeat(33), "Maria", "maria silva", "josé", "maria\n"])(
    "rejects the username %j",
    (username) => expect(invalidFields({ username })).toEqual(["username"])
  )

  // The limits are in bytes: "é" has 2 and "🖨" has 4.
  it.each([
    "12345678",
    "éééé",
    "🖨🖨",
    "a".repeat(72),
    "é".repeat(36),
    " ".repeat(8),
  ])("accepts the password %j", (password) =>
    expect(invalidFields({ password, confirmation: password })).toEqual([])
  )

  it.each(["1234567", "ééé", "a".repeat(73), "é".repeat(37), "🖨".repeat(19)])(
    "rejects the password %j",
    (password) =>
      expect(invalidFields({ password, confirmation: password })).toEqual([
        "password",
      ])
  )

  // Compared as typed: no trimming, no case or accent folding.
  it.each(["correct horsE", "correct horse ", "correct hors", "córrect horse"])(
    "rejects the confirmation %j",
    (confirmation) =>
      expect(validateFirstAccess({ ...valid, confirmation })).toEqual({
        confirmation: "As senhas não são iguais.",
      })
  )
})

it("normalizes everything but the passwords", () => {
  expect(
    normalize({
      code: " abc\n",
      username: " Maria ",
      password: " Se nha ",
      confirmation: " Se nha ",
    })
  ).toEqual({
    code: "abc",
    username: "maria",
    password: " Se nha ",
    confirmation: " Se nha ",
  })
})

it("translates the fields refused by the API", () => {
  expect(
    errorsFromApi([
      { field: "username", reason: "required" },
      { field: "password", reason: "too_long" },
      { field: "other", reason: "required" },
    ])
  ).toEqual({
    username: "Informe o usuário.",
    password: "Confira o tamanho da senha.",
  })
})
