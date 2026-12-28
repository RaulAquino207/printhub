import type { FieldError } from "@/lib/api"

export type FirstAccessField = "code" | "username" | "password" | "confirmation"
export type FirstAccessValues = Record<FirstAccessField, string>
export type FirstAccessErrors = Partial<Record<FirstAccessField, string>>

const messages: Record<
  FirstAccessField,
  { required: string; invalid: string }
> = {
  code: {
    required: "Informe o código de primeiro acesso.",
    invalid: "Código incorreto. Confira o código no log da API.",
  },
  username: {
    required: "Informe o usuário.",
    invalid: "Confira o tamanho e os caracteres do usuário.",
  },
  password: {
    required: "Informe a senha.",
    invalid: "Confira o tamanho da senha.",
  },
  confirmation: {
    required: "Repita a senha.",
    invalid: "As senhas não são iguais.",
  },
}

export const INVALID_CODE: FirstAccessErrors = { code: messages.code.invalid }

/** Cleans what was typed. The passwords are never changed. */
export function normalize(values: FirstAccessValues): FirstAccessValues {
  return {
    ...values,
    code: values.code.trim(),
    username: values.username.trim().toLowerCase(),
  }
}

/**
 * Same rules as the API (auth.ValidateCredentials), on normalized values, plus
 * the confirmation, which exists only here.
 */
export function validateFirstAccess(
  values: FirstAccessValues
): FirstAccessErrors {
  const passwordBytes = new TextEncoder().encode(values.password).length
  const errors: FirstAccessErrors = {}

  if (!values.code) errors.code = messages.code.required

  if (!values.username) errors.username = messages.username.required
  else if (!/^[a-z0-9._-]{3,32}$/.test(values.username))
    errors.username = messages.username.invalid

  if (!values.password) errors.password = messages.password.required
  else if (passwordBytes < 8 || passwordBytes > 72)
    errors.password = messages.password.invalid

  if (!values.confirmation) errors.confirmation = messages.confirmation.required
  else if (values.confirmation !== values.password)
    errors.confirmation = messages.confirmation.invalid

  return errors
}

/** The messages for the fields the API refused (422). */
export function errorsFromApi(fields: FieldError[]): FirstAccessErrors {
  const errors: FirstAccessErrors = {}
  for (const { field, reason } of fields) {
    if (field !== "username" && field !== "password") continue
    errors[field] =
      messages[field][reason === "required" ? "required" : "invalid"]
  }
  return errors
}
