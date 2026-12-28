/** Says whether a value from outside has the type the code expects. */
export type Check<T> = (value: unknown) => value is T

export const isString: Check<string> = (value) => typeof value === "string"
export const isNumber: Check<number> = (value) => typeof value === "number"
export const isBoolean: Check<boolean> = (value) => typeof value === "boolean"
export const isUndefined: Check<undefined> = (value) => value === undefined

export function oneOf<T>(...options: T[]): Check<T> {
  return (value): value is T => options.includes(value as T)
}

export function nullable<T>(check: Check<T>): Check<T | null> {
  return (value): value is T | null => value === null || check(value)
}

export function arrayOf<T>(check: Check<T>): Check<T[]> {
  return (value): value is T[] => Array.isArray(value) && value.every(check)
}

/** Fields that are not listed are ignored: the API may add new ones. */
export function shape<T extends object>(checks: {
  [K in keyof T]: Check<T[K]>
}): Check<T> {
  return (value): value is T =>
    typeof value === "object" &&
    value !== null &&
    Object.entries<Check<unknown>>(checks).every(([field, check]) =>
      check((value as Record<string, unknown>)[field])
    )
}
