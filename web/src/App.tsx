import { useCallback, useEffect, useState } from "react"
import { IconAlertTriangle, IconLogout } from "@tabler/icons-react"

import { Activities } from "@/components/activities"
import { Backups } from "@/components/backups"
import { Devices } from "@/components/devices"
import { LoginForm } from "@/components/login-form"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Skeleton } from "@/components/ui/skeleton"
import { fetchStatus, logout, Unauthorized, type Status } from "@/lib/api"

const refreshInterval = 10_000

export default function App() {
  const [signedOut, setSignedOut] = useState(false)
  const [status, setStatus] = useState<Status>()
  const [error, setError] = useState("")

  const refresh = useCallback(async () => {
    try {
      setStatus(await fetchStatus())
      setError("")
    } catch (reason) {
      if (reason instanceof Unauthorized) {
        setStatus(undefined)
        setSignedOut(true)
      } else {
        setError((reason as Error).message)
      }
    }
  }, [])

  useEffect(() => {
    if (signedOut) return
    const update = () => {
      if (!document.hidden) void refresh()
    }
    update()
    const timer = setInterval(update, refreshInterval)
    document.addEventListener("visibilitychange", update)
    return () => {
      clearInterval(timer)
      document.removeEventListener("visibilitychange", update)
    }
  }, [refresh, signedOut])

  async function signOut() {
    try {
      await logout()
      setStatus(undefined)
      setSignedOut(true)
    } catch (reason) {
      setError((reason as Error).message)
    }
  }

  return (
    <ScrollArea className="h-dvh">
      {signedOut ? (
        <LoginForm onSuccess={() => setSignedOut(false)} />
      ) : (
        <main className="mx-auto flex max-w-2xl flex-col gap-4 p-4 sm:py-8">
          <header className="flex items-center gap-3">
            <img src="./icon.svg" alt="" className="size-8" />
            <h1 className="flex-1 text-lg font-medium">韵</h1>
            <Button variant="outline" onClick={signOut}>
              <IconLogout data-icon="inline-start" />
              退出登录
            </Button>
          </header>
          {error && (
            <Alert variant="destructive">
              <IconAlertTriangle />
              <AlertTitle>刷新失败</AlertTitle>
              <AlertDescription>{error}。每 10 秒自动重试。</AlertDescription>
            </Alert>
          )}
          {status ? (
            <>
              <Devices status={status} onChange={refresh} />
              <Backups backups={status.backups} onChange={refresh} />
              <Activities events={status.events} devices={status.devices} />
            </>
          ) : (
            !error && <Skeleton className="h-48 w-full" />
          )}
        </main>
      )}
    </ScrollArea>
  )
}
