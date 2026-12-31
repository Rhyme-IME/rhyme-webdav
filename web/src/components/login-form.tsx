import { useState, type FormEvent } from "react"

import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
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
    <main className="mx-auto flex min-h-dvh max-w-sm flex-col justify-center p-4">
      <Card>
        <CardHeader>
          <CardTitle>
            <h1>Rime 词库同步</h1>
          </CardTitle>
          <CardDescription>使用 WebDAV 的用户名和密码登录</CardDescription>
        </CardHeader>
        <CardContent>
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
              <Button type="submit" disabled={pending}>
                {pending && <Spinner data-icon="inline-start" />}
                登录
              </Button>
            </FieldGroup>
          </form>
        </CardContent>
      </Card>
    </main>
  )
}
