import * as React from "react"
import { XIcon } from "lucide-react"
import { Dialog as DialogPrimitive } from "radix-ui"

import { cn } from "@/lib/utils"
import { Button } from "@/components/ui/button"

function Dialog({
  ...props
}: React.ComponentProps<typeof DialogPrimitive.Root>) {
  return <DialogPrimitive.Root data-slot="dialog" {...props} />
}

function DialogTrigger({
  ...props
}: React.ComponentProps<typeof DialogPrimitive.Trigger>) {
  return <DialogPrimitive.Trigger data-slot="dialog-trigger" {...props} />
}

function DialogPortal({
  ...props
}: React.ComponentProps<typeof DialogPrimitive.Portal>) {
  return <DialogPrimitive.Portal data-slot="dialog-portal" {...props} />
}

function DialogClose({
  ...props
}: React.ComponentProps<typeof DialogPrimitive.Close>) {
  return <DialogPrimitive.Close data-slot="dialog-close" {...props} />
}

function DialogOverlay({
  className,
  ...props
}: React.ComponentProps<typeof DialogPrimitive.Overlay>) {
  return (
    <DialogPrimitive.Overlay
      data-slot="dialog-overlay"
      className={cn(
        "fixed inset-0 z-50 bg-black/50 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0",
        className
      )}
      {...props}
    />
  )
}

// What had the focus when each dialog that is in the page opened, and what that
// was in, innermost first.
const openers: HTMLElement[][] = []

function openedFrom(): HTMLElement[] {
  const path: HTMLElement[] = []
  let el = document.activeElement as HTMLElement | null
  for (; el && el !== document.body && el !== document.documentElement; el = el.parentElement) path.push(el)
  // One dialog can open another as it closes: then the first one's opener is the way back.
  const inDialog = path.some((e) => e.dataset.slot === "dialog-content")
  return path.length === 0 || inDialog ? [...path, ...(openers.at(-1) ?? [])] : path
}

// Is mounted with the content, and renders before anything in it takes the focus.
function RememberOpener({ pathRef }: { pathRef: React.RefObject<HTMLElement[]> }) {
  const [path] = React.useState(openedFrom)
  React.useLayoutEffect(() => {
    pathRef.current = path
    openers.push(path)
    // Later: a dialog that opens in this one's place is mounted just after.
    return () => void setTimeout(() => openers.splice(openers.indexOf(path), 1))
  }, [pathRef, path])
  return null
}

// The focus goes back to what opened the dialog. When that is gone, or cannot
// be used any more, it goes to the nearest thing around it that is left, so
// that the next Tab goes on from there and not from the top of the page.
function returnFocus(event: Event, path: HTMLElement[]) {
  // The dialog has its own way, or Radix has: it knows the trigger.
  if (event.defaultPrevented || path.length === 0) return
  event.preventDefault()
  // Somebody has it already: the page, or a dialog that has opened since.
  if (document.activeElement && document.activeElement !== document.body) return
  for (const el of path) {
    if (!el.isConnected) continue
    el.focus()
    if (document.activeElement === el) return
    el.tabIndex = -1
    el.dataset.focusKept = ""
    const forget = () => {
      el.removeAttribute("tabindex")
      delete el.dataset.focusKept
    }
    el.focus({ preventScroll: true })
    if (document.activeElement === el) {
      el.addEventListener("blur", forget, { once: true })
      return
    }
    forget()
  }
}

function DialogContent({
  className,
  bodyClassName,
  children,
  showCloseButton = true,
  onCloseAutoFocus,
  ...props
}: React.ComponentProps<typeof DialogPrimitive.Content> & {
  // For the part that scrolls, inside the frame that className styles.
  bodyClassName?: string
  showCloseButton?: boolean
}) {
  const opener = React.useRef<HTMLElement[]>([])
  return (
    <DialogPortal data-slot="dialog-portal">
      <DialogOverlay />
      <DialogPrimitive.Content
        data-slot="dialog-content"
        className={cn(
          "fixed top-[50%] left-[50%] z-50 flex max-h-[calc(100dvh-2rem)] w-full max-w-[calc(100%-2rem)] translate-x-[-50%] translate-y-[-50%] flex-col overflow-hidden rounded-lg border bg-background shadow-lg duration-200 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95 sm:max-w-lg",
          className
        )}
        onCloseAutoFocus={(event) => {
          onCloseAutoFocus?.(event)
          returnFocus(event, opener.current)
        }}
        {...props}
      >
        <RememberOpener pathRef={opener} />
        {/* The body scrolls and the close button does not, so it stays in reach. */}
        <div
          data-slot="dialog-body"
          className={cn(
            "grid min-h-0 grid-cols-[minmax(0,1fr)] gap-4 overflow-y-auto overscroll-contain p-6 break-words",
            bodyClassName
          )}
        >
          {children}
        </div>
        {showCloseButton && (
          <DialogPrimitive.Close
            data-slot="dialog-close"
            className="absolute top-3 right-3 flex size-8 items-center justify-center rounded-md bg-background text-muted-foreground pointer-coarse:top-2 pointer-coarse:right-2 pointer-coarse:size-10 ring-offset-background transition-colors hover:text-foreground focus:ring-2 focus:ring-ring focus:ring-offset-2 focus:outline-hidden disabled:pointer-events-none [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4"
          >
            <XIcon />
            <span className="sr-only">Close</span>
          </DialogPrimitive.Close>
        )}
      </DialogPrimitive.Content>
    </DialogPortal>
  )
}

function DialogHeader({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div
      data-slot="dialog-header"
      className={cn("flex flex-col gap-2 pr-6 text-left", className)}
      {...props}
    />
  )
}

function DialogFooter({
  className,
  showCloseButton = false,
  children,
  ...props
}: React.ComponentProps<"div"> & {
  showCloseButton?: boolean
}) {
  return (
    <div
      data-slot="dialog-footer"
      className={cn(
        "flex flex-col-reverse gap-2 sm:flex-row sm:justify-end",
        className
      )}
      {...props}
    >
      {children}
      {showCloseButton && (
        <DialogPrimitive.Close asChild>
          <Button variant="outline">Close</Button>
        </DialogPrimitive.Close>
      )}
    </div>
  )
}

function DialogTitle({
  className,
  ...props
}: React.ComponentProps<typeof DialogPrimitive.Title>) {
  return (
    <DialogPrimitive.Title
      data-slot="dialog-title"
      className={cn("text-lg leading-tight font-semibold", className)}
      {...props}
    />
  )
}

function DialogDescription({
  className,
  ...props
}: React.ComponentProps<typeof DialogPrimitive.Description>) {
  return (
    <DialogPrimitive.Description
      data-slot="dialog-description"
      className={cn("text-sm text-muted-foreground", className)}
      {...props}
    />
  )
}

export {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogOverlay,
  DialogPortal,
  DialogTitle,
  DialogTrigger,
}
