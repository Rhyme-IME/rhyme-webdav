import { useState, type FormEvent } from "react"
import { IconUserCircle } from "@tabler/icons-react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { changeAccount } from "@/lib/api"

/** 与 internal/server/account.go 的限制一致。 */
const minPasswordLength = 8
const maxLength = 128
const wrongPassword = "当前密码错误"

type Props = { username: string; onChange: () => Promise<void> }

/** 显示用户名，点按后修改账号。 */
export function Account({ username, onChange }: Props) {
  const [open, setOpen] = useState(false)
  const [error, setError] = useState<{ message: string; field?: "current" | "repeated" }>()
  const [pending, setPending] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const password = String(form.get("password"))
    if (password !== form.get("repeated")) {
      setError({ message: "两次输入的新密码不一致", field: "repeated" })
      return
    }
    setPending(true)
    setError(undefined)
    try {
      await changeAccount(String(form.get("username")), String(form.get("current")), password)
      await onChange()
      setOpen(false)
    } catch (reason) {
      const { message } = reason as Error
      setError({ message, field: message === wrongPassword ? "current" : undefined })
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (pending) return
        setOpen(next)
        setError(undefined)
      }}
    >
      <DialogTrigger asChild>
        <Button
          variant="ghost"
          title="修改账号"
          aria-label={`修改账号 ${username}`}
          className="min-w-0 shrink gap-2 rounded-xl px-2 text-foreground hover:bg-surface/60 wide:h-[38px] wide:justify-start wide:gap-3 wide:px-3 wide:text-sm [&_svg]:size-[18px]"
        >
          <IconUserCircle />
          <span className="hidden max-w-32 truncate min-[480px]:block">{username}</span>
        </Button>
      </DialogTrigger>
      <DialogContent>
        <form onSubmit={submit} className="flex flex-col gap-4">
          <DialogHeader className="pr-6">
            <DialogTitle>修改账号</DialogTitle>
            <DialogDescription>
              网页和 WebDAV 使用同一个账号。修改后，所有设备都要在同步设置中填写新的用户名和密码，否则无法同步；其他浏览器需要重新登录。
            </DialogDescription>
          </DialogHeader>
          <FieldGroup className="gap-4">
            <Field>
              <FieldLabel htmlFor="account-username">用户名</FieldLabel>
              <Input
                id="account-username"
                name="username"
                defaultValue={username}
                maxLength={maxLength}
                pattern="[^:]*"
                title="不能包含冒号"
                autoComplete="username"
                autoCapitalize="none"
                required
              />
            </Field>
            <Field data-invalid={error?.field === "current" || undefined}>
              <FieldLabel htmlFor="account-current">当前密码</FieldLabel>
              <Input
                id="account-current"
                name="current"
                type="password"
                autoComplete="current-password"
                required
                aria-invalid={error?.field === "current"}
              />
              <FieldError>{error?.field === "current" && error.message}</FieldError>
            </Field>
            <Field>
              <FieldLabel htmlFor="account-password">新密码</FieldLabel>
              <Input
                id="account-password"
                name="password"
                type="password"
                minLength={minPasswordLength}
                maxLength={maxLength}
                autoComplete="new-password"
              />
              <FieldDescription>至少 {minPasswordLength} 个字符，留空时不修改密码。</FieldDescription>
            </Field>
            <Field data-invalid={error?.field === "repeated" || undefined}>
              <FieldLabel htmlFor="account-repeated">再次输入新密码</FieldLabel>
              <Input
                id="account-repeated"
                name="repeated"
                type="password"
                maxLength={maxLength}
                autoComplete="new-password"
                aria-invalid={error?.field === "repeated"}
              />
              <FieldError>{error?.field === "repeated" && error.message}</FieldError>
            </Field>
          </FieldGroup>
          <FieldError>{error && !error.field && error.message}</FieldError>
          <DialogFooter>
            <DialogClose asChild>
              <Button variant="outline" disabled={pending}>
                取消
              </Button>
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
