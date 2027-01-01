"use client"

import { useCallback, useEffect, useRef, useState } from "react"
import { CircleAlert } from "lucide-react"

import { Alert, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogFooter,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  explainFailure,
  NO_FAILURE,
  photoProblem,
  queuesNotice,
  QUEUE_TAKEN,
  type Operation,
} from "@/features/printers/messages"
import { PhotoField, type PhotoChange } from "@/features/printers/photo-field"
import { fetchQueues, type Queue } from "@/features/printers/print-server"
import {
  changePhoto,
  createPrinter,
  photoUrl,
  updatePrinter,
  type Printer,
} from "@/features/printers/printers"
import {
  NO_QUEUE,
  queueChoice,
  queueList,
  sameQueue,
  type QueueList,
  type RefusedQueue,
} from "@/features/printers/queue-choice"
import { knownData, useLoad, useRetryWithFocus } from "@/hooks/use-load"

type FormProps = {
  /** None when registering a new one. */
  printer?: Printer
  serverUrl?: string
  onSaved: (printer: Printer) => void
  /** The change may have been saved, or not. */
  onUncertain: () => void
}

/** Registers a printer, or changes its name, its queue and its photo. */
export function PrinterEditor({
  open,
  opening,
  onClose,
  finalFocus,
  ...form
}: FormProps & {
  open: boolean
  /** Changes each time it opens, so the form starts over. */
  opening: number
  onClose: () => void
  finalFocus: () => HTMLElement | null
}) {
  const [saving, setSaving] = useState(false)

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => !next && !saving && onClose()}
      // A click outside must not lose what was typed.
      disablePointerDismissal
    >
      <DialogContent
        finalFocus={finalFocus}
        className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg motion-reduce:data-open:animate-none motion-reduce:data-closed:animate-none"
      >
        <DialogTitle className="text-lg">
          {form.printer ? "Editar impressora" : "Cadastrar impressora"}
        </DialogTitle>
        <PrinterForm
          key={opening}
          {...form}
          saving={saving}
          onSavingChange={setSaving}
        />
      </DialogContent>
    </Dialog>
  )
}

function PrinterForm({
  printer: initial,
  serverUrl,
  onSaved,
  onUncertain,
  saving,
  onSavingChange,
}: FormProps & {
  saving: boolean
  onSavingChange: (saving: boolean) => void
}) {
  const loads = useRef(0)
  const lastList = useRef<QueueList>(undefined)
  const loadQueues = useCallback(async (signal: AbortSignal) => {
    const load = ++loads.current
    const answer = await fetchQueues(signal)
    lastList.current = queueList(answer, load, lastList.current)
    return lastList.current
  }, [])
  const queues = useLoad(loadQueues)
  // Also set when a new printer was saved but its photo was not: trying again
  // must not register it twice.
  const [printer, setPrinter] = useState(initial)
  const [name, setName] = useState(printer?.name ?? "")
  const [nameEdited, setNameEdited] = useState(printer !== undefined)
  // null after the API refused the choice: another one is needed.
  const [selected, setSelected] = useState<string | null>(
    printer?.queueName ?? NO_QUEUE
  )
  const [refused, setRefused] = useState<RefusedQueue[]>([])
  const [photo, setPhoto] = useState<PhotoChange>()
  const [failure, setFailure] = useState(NO_FAILURE)
  const nameRef = useRef<HTMLInputElement>(null)
  const queueRef = useRef<HTMLButtonElement>(null)
  const photoRef = useRef<HTMLButtonElement>(null)
  const noticeRef = useRef<HTMLParagraphElement>(null)
  const alertRef = useRef<HTMLDivElement>(null)
  const notice = queuesNotice(queues, serverUrl)
  const retryQueues = useRetryWithFocus(
    queues,
    notice.failed ?? false,
    queueRef,
    noticeRef
  )

  const errors = failure.fields
  const { value, current, free, taken, unlisted } = queueChoice({
    list: knownData(queues),
    printer,
    selected,
    refused,
    saving,
  })
  const queueError =
    errors.queueName ?? (value === null ? QUEUE_TAKEN : undefined)
  const progress = printer ? "Salvando alterações…" : "Cadastrando impressora…"

  useEffect(() => {
    if (failure.fields.name) nameRef.current?.focus()
    else if (failure.fields.queueName) queueRef.current?.focus()
    else if (failure.fields.file) photoRef.current?.focus()
    else if (failure.alert) alertRef.current?.focus()
  }, [failure])

  function chooseQueue(value: string | null) {
    if (value === null) return // The type allows it; no option has it.
    setSelected(value)
    setFailure(NO_FAILURE)
    if (!nameEdited) setName(value)
  }

  function choosePhoto(change: PhotoChange) {
    const problem = change && photoProblem(change)
    setFailure(problem ? { fields: { file: problem } } : NO_FAILURE)
    if (!problem) setPhoto(change)
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (saving) return
    if (value === null) {
      setFailure({ fields: { queueName: QUEUE_TAKEN } })
      return
    }
    setFailure(NO_FAILURE)
    onSavingChange(true)
    const input = { name, queueName: value || null }
    let step: Operation = printer ? "updatePrinter" : "createPrinter"
    try {
      const saved = await (printer
        ? updatePrinter(printer.id, input)
        : createPrinter(input))
      if (photo === undefined) {
        onSaved(saved)
      } else {
        step = "savePhoto"
        setPrinter(saved)
        const photoVersion = await changePhoto(saved.id, photo)
        onSaved({ ...saved, photoVersion })
      }
    } catch (err) {
      const failure = explainFailure(err, step)
      setFailure(failure)
      if (failure.fields.queueName === QUEUE_TAKEN) {
        setSelected(null)
        setRefused([...refused, { name: value, load: loads.current }])
        queues.refresh()
      }
      if (failure.alert) onUncertain()
    }
    onSavingChange(false)
  }

  return (
    <>
      <form
        id="printer-form"
        onSubmit={submit}
        noValidate
        aria-busy={saving}
        className="flex min-w-0 flex-col gap-3"
      >
        <FieldGroup className="gap-5">
          <Field data-invalid={!!errors.name}>
            <FieldLabel htmlFor="printer-name">Nome da impressora</FieldLabel>
            <Input
              ref={nameRef}
              id="printer-name"
              autoComplete="off"
              required
              aria-invalid={!!errors.name}
              aria-describedby={
                errors.name
                  ? "printer-name-help printer-name-error"
                  : "printer-name-help"
              }
              readOnly={saving}
              className="h-11 read-only:bg-muted md:h-9"
              value={name}
              onChange={(e) => {
                setName(e.target.value)
                setNameEdited(true)
                setFailure(NO_FAILURE)
              }}
            />
            <FieldDescription id="printer-name-help">
              Use até 100 caracteres.
            </FieldDescription>
            <FieldError id="printer-name-error">{errors.name}</FieldError>
          </Field>

          <Field data-invalid={!!queueError}>
            <FieldLabel htmlFor="printer-queue">
              Fila do servidor (opcional)
            </FieldLabel>
            <Select
              value={value}
              isItemEqualToValue={sameQueue}
              onValueChange={chooseQueue}
              readOnly={saving}
            >
              <SelectTrigger
                ref={queueRef}
                id="printer-queue"
                aria-invalid={!!queueError}
                aria-describedby={
                  queueError
                    ? "printer-queue-help printer-queue-error"
                    : "printer-queue-help"
                }
                className="w-full data-[size=default]:h-11 md:data-[size=default]:h-9 dark:data-placeholder:hover:text-foreground"
              >
                <SelectValue placeholder="Selecione uma fila">
                  {(value: string | null) =>
                    value === null
                      ? "Selecione uma fila"
                      : value || "Sem vínculo"
                  }
                </SelectValue>
              </SelectTrigger>
              <SelectContent alignItemWithTrigger={false}>
                <SelectItem value={NO_QUEUE}>Sem vínculo</SelectItem>
                {current && (
                  <SelectItem value={current.name}>
                    <QueueLabel
                      name={current.name}
                      detail={current.model ?? "Vínculo atual"}
                    />
                  </SelectItem>
                )}
                {unlisted && (
                  <SelectItem value={unlisted} disabled={value === null}>
                    <QueueLabel name={unlisted} />
                  </SelectItem>
                )}
                {free.length > 0 && (
                  <SelectGroup className="p-0">
                    <SelectLabel>Filas livres</SelectLabel>
                    {free.map((queue) => (
                      <SelectItem key={queue.name} value={queue.name}>
                        <QueueLabel name={queue.name} detail={queue.model} />
                      </SelectItem>
                    ))}
                  </SelectGroup>
                )}
              </SelectContent>
            </Select>
            <FieldDescription id="printer-queue-help">
              Escolha a fila da impressora no servidor. Você pode vincular
              depois.
            </FieldDescription>
            <FieldError id="printer-queue-error">{queueError}</FieldError>
          </Field>

          <PhotoField
            savedUrl={printer && photoUrl(printer)}
            change={photo}
            onChange={choosePhoto}
            error={errors.file}
            readOnly={saving}
            buttonRef={photoRef}
          />
        </FieldGroup>

        {taken.length > 0 && <TakenQueues queues={taken} />}
      </form>

      {/* Outside the form: aria-busy silences what is inside it. */}
      <div className="flex flex-col gap-2 empty:hidden">
        <p
          ref={noticeRef}
          tabIndex={-1}
          role="status"
          className={
            notice.failed ? "text-destructive" : "text-muted-foreground"
          }
        >
          {saving ? progress : notice.text}
        </p>
        {notice.failed && !saving && (
          <Button
            variant="outline"
            size="sm"
            className="self-start"
            onClick={retryQueues}
          >
            Tentar novamente
          </Button>
        )}
      </div>

      {failure.alert && (
        <Alert ref={alertRef} tabIndex={-1} variant="destructive">
          <CircleAlert aria-hidden />
          <AlertTitle>{failure.alert}</AlertTitle>
        </Alert>
      )}

      {/* aria-disabled instead of disabled: the button keeps the focus. */}
      <DialogFooter className="flex-col">
        <DialogClose
          render={<Button variant="outline" className="h-11 md:h-9" />}
          aria-disabled={saving}
        >
          Cancelar
        </DialogClose>
        <Button
          type="submit"
          form="printer-form"
          className="h-11 aria-disabled:cursor-wait aria-disabled:opacity-50 md:h-9"
          aria-disabled={saving}
        >
          {saving ? progress : printer ? "Salvar alterações" : "Cadastrar"}
        </Button>
      </DialogFooter>
    </>
  )
}

function QueueLabel({ name, detail }: { name: string; detail?: string }) {
  return (
    <span className="min-w-0 wrap-anywhere whitespace-normal">
      {name}
      {detail && ` · ${detail}`}
    </span>
  )
}

/** Not options: a queue belongs to one printer. */
function TakenQueues({ queues }: { queues: Queue[] }) {
  return (
    <details className="text-sm">
      <summary className="w-fit cursor-pointer rounded-sm outline-none focus-visible:ring-3 focus-visible:ring-ring/50">
        Filas já vinculadas
      </summary>
      <ul className="mt-2 flex flex-col gap-1 text-muted-foreground">
        {queues.map((queue) => (
          <li key={queue.name} className="wrap-anywhere">
            {queue.name} · Vinculada a {queue.linkedPrinterName}
          </li>
        ))}
      </ul>
    </details>
  )
}
