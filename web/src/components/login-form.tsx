import { useState, type FormEvent } from "react"

import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Field, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { login } from "@/lib/api"

export function LoginForm({ onSuccess }: { onSuccess: () => void }) {
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    setPending(true)
    setError("")
    try {
      await login(String(form.get("username")), String(form.get("password")))
      onSuccess()
    } catch (reason) {
      setError((reason as Error).message)
      setPending(false)
    }
  }

  return (
    <main className="flex min-h-dvh items-center justify-center px-4 py-9">
      <Card className="w-full max-w-[390px] gap-6 rounded-[20px] border-0 px-6 py-8 shadow-[0_20px_65px_#30215512] sm:px-8 dark:border">
        <div className="flex flex-col items-center gap-3 text-center">
          <img src="./icon.svg" alt="" className="size-[58px]" />
          <h1 className="text-[21px] leading-snug font-semibold tracking-wide">
            韵输入法
            <small className="mt-0.5 block text-[11px] leading-4 font-medium tracking-[2px] text-muted-foreground">RHYME WebDAV</small>
          </h1>
          <p className="text-xs text-muted-foreground">使用 WebDAV 的用户名和密码登录</p>
        </div>
        <form onSubmit={submit}>
          <FieldGroup>
            <Field data-invalid={!!error || undefined}>
              <FieldLabel htmlFor="username">用户名</FieldLabel>
              <Input id="username" name="username" autoComplete="username" autoCapitalize="none" required autoFocus aria-invalid={!!error} />
            </Field>
            <Field data-invalid={!!error || undefined}>
              <FieldLabel htmlFor="password">密码</FieldLabel>
              <Input id="password" name="password" type="password" autoComplete="current-password" required aria-invalid={!!error} />
              <FieldError>{error}</FieldError>
            </Field>
            <Button type="submit" size="lg" disabled={pending}>
              {pending && <Spinner data-icon="inline-start" />}
              登录
            </Button>
          </FieldGroup>
        </form>
      </Card>
    </main>
  )
}
