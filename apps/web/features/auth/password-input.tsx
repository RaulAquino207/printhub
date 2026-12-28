import { Eye, EyeOff } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { cn } from "cn"

/**
 * A password field with a show/hide button. The parent owns `visible`, so that
 * several fields can share it; `label` says what the button shows.
 */
export function PasswordInput({
  label,
  visible,
  onVisibleChange,
  className,
  ...props
}: Omit<React.ComponentProps<typeof Input>, "type"> & {
  label: "senha" | "senhas"
  visible: boolean
  onVisibleChange: (visible: boolean) => void
}) {
  const Icon = visible ? EyeOff : Eye
  return (
    <div className="relative">
      <Input
        type={visible ? "text" : "password"}
        // While visible it is a text field: nothing may correct what is typed.
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        // Edge draws its own show button, for one field only.
        className={cn("pr-11 md:pr-9 [&::-ms-reveal]:hidden", className)}
        {...props}
      />
      <Button
        variant="ghost"
        size="icon"
        className="absolute inset-y-0 right-0 size-11 text-muted-foreground md:size-9"
        aria-label={`${visible ? "Ocultar" : "Mostrar"} ${label}`}
        onClick={() => onVisibleChange(!visible)}
      >
        <Icon aria-hidden />
      </Button>
    </div>
  )
}
