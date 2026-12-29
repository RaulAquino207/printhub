import { useEffect, useMemo, useRef, type RefObject } from "react"

import { Button } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldTitle,
} from "@/components/ui/field"
import { PrinterImage } from "@/features/printers/printer-image"
import { PHOTO_TYPES } from "@/features/printers/printers"

const TITLE_ID = "printer-photo-title"
const HELP_ID = "printer-photo-help"
const ERROR_ID = "printer-photo-error"

/** A file to save, null to remove the saved photo, undefined to keep it. */
export type PhotoChange = File | null | undefined

/** Shows and chooses the photo. The form checks and saves it. */
export function PhotoField({
  savedUrl,
  change,
  onChange,
  error,
  readOnly,
  buttonRef,
}: {
  savedUrl?: string
  change: PhotoChange
  onChange: (change: PhotoChange) => void
  error?: string
  readOnly: boolean
  buttonRef: RefObject<HTMLButtonElement | null>
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  const chosenUrl = useObjectUrl(change)
  const src = change === undefined ? savedUrl : chosenUrl

  function choose(files: FileList | null) {
    if (files?.[0]) onChange(files[0])
    // Allow choosing the same file again.
    if (inputRef.current) inputRef.current.value = ""
  }

  function remove() {
    onChange(savedUrl ? null : undefined)
    buttonRef.current?.focus() // the remove button goes away
  }

  return (
    <Field data-invalid={!!error} aria-labelledby={TITLE_ID}>
      <FieldTitle id={TITLE_ID}>Foto (opcional)</FieldTitle>
      <input
        ref={inputRef}
        type="file"
        accept={PHOTO_TYPES.join(",")}
        hidden
        onChange={(e) => choose(e.target.files)}
      />
      <div className="flex flex-wrap items-center gap-3">
        <PrinterImage src={src} />
        {/* aria-disabled instead of disabled: the button keeps the focus. */}
        <Button
          ref={buttonRef}
          variant="outline"
          className="h-11 aria-disabled:opacity-50 md:h-9"
          aria-disabled={readOnly}
          aria-describedby={error ? `${HELP_ID} ${ERROR_ID}` : HELP_ID}
          onClick={() => !readOnly && inputRef.current?.click()}
        >
          {src ? "Trocar foto" : "Escolher foto"}
        </Button>
        {src && (
          <Button
            variant="ghost"
            className="h-11 aria-disabled:opacity-50 md:h-9"
            aria-disabled={readOnly}
            onClick={() => !readOnly && remove()}
          >
            Remover foto
          </Button>
        )}
      </div>
      <FieldDescription id={HELP_ID}>
        JPG, PNG ou WebP de até 5 MB.
      </FieldDescription>
      <FieldError id={ERROR_ID}>{error}</FieldError>
    </Field>
  )
}

/** An address for a file that is only in the browser. */
function useObjectUrl(file: File | null | undefined) {
  const url = useMemo(
    () => (file ? URL.createObjectURL(file) : undefined),
    [file]
  )
  useEffect(() => {
    if (url) return () => URL.revokeObjectURL(url)
  }, [url])
  return url
}
