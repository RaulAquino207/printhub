export function PageHeader({
  id,
  title,
  description,
}: {
  /** Makes the title a target for links and for the focus. */
  id?: string
  title: string
  description?: string
}) {
  return (
    <div className="flex flex-col gap-1">
      <h1
        id={id}
        tabIndex={id ? -1 : undefined}
        className="rounded-sm text-2xl font-semibold tracking-tight outline-none focus-visible:ring-3 focus-visible:ring-ring/50 sm:text-3xl"
      >
        {title}
      </h1>
      {description && <p className="text-muted-foreground">{description}</p>}
    </div>
  )
}
