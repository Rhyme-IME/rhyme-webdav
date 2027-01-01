import { useState, type ReactNode } from "react"

import {
  AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { FieldError } from "@/components/ui/field"
import { Spinner } from "@/components/ui/spinner"

type Props = {
  title: string
  description: string
  action: string
  destructive?: boolean
  onConfirm: () => Promise<void>
  /** 操作成功后刷新页面。 */
  onChange: () => Promise<void>
  /** 打开对话框的按钮。 */
  children: ReactNode
}

/** 需要确认的操作。完成后才关闭，失败时在对话框中显示原因。 */
export function Confirm({ title, description, action, destructive, onConfirm, onChange, children }: Props) {
  const [open, setOpen] = useState(false)
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)

  async function confirm() {
    setPending(true)
    setError("")
    try {
      await onConfirm()
      await onChange()
      setOpen(false)
    } catch (reason) {
      setError((reason as Error).message)
    } finally {
      setPending(false)
    }
  }

  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return
        setOpen(next)
        setError("")
      }}
    >
      <AlertDialogTrigger asChild>{children}</AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle className="break-all">{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
          <FieldError>{error}</FieldError>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>取消</AlertDialogCancel>
          <Button variant={destructive ? "destructive" : "default"} disabled={pending} onClick={confirm}>
            {pending && <Spinner data-icon="inline-start" />}
            {action}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
