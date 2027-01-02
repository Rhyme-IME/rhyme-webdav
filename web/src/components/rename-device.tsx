import { useState, type FormEvent } from "react"
import { IconPencil } from "@tabler/icons-react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { rename, type Device } from "@/lib/api"

type Props = { device: Device; onChange: () => Promise<void> }

export function RenameDevice({ device, onChange }: Props) {
  const [open, setOpen] = useState(false)
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const alias = String(new FormData(event.currentTarget).get("alias"))
    setPending(true)
    setError("")
    try {
      await rename(device, alias)
      await onChange()
      setOpen(false)
    } catch (reason) {
      setError((reason as Error).message)
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        setError("")
      }}
    >
      <DialogTrigger asChild>
        <Button variant="ghost" size="icon" title="改名" aria-label={`改名 ${device.alias || device.name}`} className="text-muted-foreground hover:text-primary">
          <IconPencil className="size-[18px]" />
        </Button>
      </DialogTrigger>
      <DialogContent>
        <form onSubmit={submit} className="flex flex-col gap-4">
          <DialogHeader>
            <DialogTitle>修改设备名称</DialogTitle>
            <DialogDescription className="break-all">设备 ID：{device.name}</DialogDescription>
          </DialogHeader>
          <Field data-invalid={!!error || undefined}>
            <FieldLabel htmlFor="alias">名称</FieldLabel>
            <Input id="alias" name="alias" defaultValue={device.alias} maxLength={40} autoComplete="off" aria-invalid={!!error} />
            <FieldDescription>只用于显示，不影响同步。最多 40 个字符，留空时显示设备 ID。</FieldDescription>
            <FieldError>{error}</FieldError>
          </Field>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="outline">取消</Button>
            </DialogClose>
            <Button type="submit" disabled={pending}>
              {pending && <Spinner data-icon="inline-start" />}
              保存
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
