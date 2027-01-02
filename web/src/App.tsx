import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react"
import { IconAlertTriangle, IconArchive, IconDevices, IconHistory, IconLogout } from "@tabler/icons-react"

import { Account } from "@/components/account"
import { Activities } from "@/components/activities"
import { Backups } from "@/components/backups"
import { Devices } from "@/components/devices"
import { LoginForm } from "@/components/login-form"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Spinner } from "@/components/ui/spinner"
import { fetchStatus, logout, Unauthorized, type Status } from "@/lib/api"
import { cn } from "@/lib/utils"

type Page = "devices" | "backups" | "activities"

const refreshInterval = 10_000

const pages: { page: Page; title: string; icon: typeof IconDevices }[] = [
  { page: "devices", title: "设备", icon: IconDevices },
  { page: "backups", title: "备份", icon: IconArchive },
  { page: "activities", title: "最近活动", icon: IconHistory },
]

export default function App() {
  const [signedOut, setSignedOut] = useState(false)
  const [status, setStatus] = useState<Status>()
  const [error, setError] = useState("")
  const [page, setPage] = useState<Page>("devices")
  const viewport = useRef<HTMLDivElement>(null)
  const main = useRef<HTMLElement>(null)

  const leave = useCallback(() => {
    setStatus(undefined)
    setError("")
    setPage("devices")
    setSignedOut(true)
  }, [])

  const refresh = useCallback(async () => {
    try {
      setStatus(await fetchStatus())
      setError("")
    } catch (reason) {
      if (reason instanceof Unauthorized) leave()
      else setError((reason as Error).message)
    }
  }, [leave])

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

  useLayoutEffect(() => {
    if (viewport.current) viewport.current.scrollTop = 0
    // 点按的按钮已经随原来的页面消失时，焦点移到新页面的标题，键盘操作可以继续。
    if (document.activeElement === document.body) main.current?.querySelector("h1")?.focus({ preventScroll: true })
  }, [page])

  async function signOut() {
    try {
      await logout()
      leave()
    } catch (reason) {
      setError((reason as Error).message)
    }
  }

  if (signedOut) {
    return (
      <ScrollArea className="h-dvh">
        <LoginForm onSuccess={() => setSignedOut(false)} />
      </ScrollArea>
    )
  }

  if (!status) {
    return (
      <main className="flex min-h-dvh p-4">
        {error ? (
          <Empty role="alert">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <IconAlertTriangle />
              </EmptyMedia>
              <EmptyTitle>读取服务器状态失败</EmptyTitle>
              <EmptyDescription>{error}。每 10 秒自动重试。</EmptyDescription>
            </EmptyHeader>
            <EmptyContent>
              <Button variant="outline" onClick={refresh}>
                重试
              </Button>
            </EmptyContent>
          </Empty>
        ) : (
          <Empty role="status">
            <EmptyHeader>
              <Spinner className="size-5 text-primary" />
              <EmptyDescription>正在读取服务器状态</EmptyDescription>
            </EmptyHeader>
          </Empty>
        )}
      </main>
    )
  }

  return (
    <div className="flex h-dvh flex-col wide:flex-row">
      {/* 窄屏时位于顶部。 */}
      <header className="flex shrink-0 flex-wrap items-center justify-between gap-x-3 gap-y-2 px-3.5 py-2.5 sm:px-5 wide:w-[212px] wide:flex-col wide:flex-nowrap wide:items-stretch wide:justify-start wide:gap-0 wide:px-2 wide:py-2.5">
        <div className="flex items-center gap-3 whitespace-nowrap wide:mb-3 wide:h-[54px] wide:px-2.5">
          <img src="./icon.svg" alt="" className="size-9" />
          <div className="text-[15px] leading-5 font-semibold">
            韵输入法
            <small className="block text-[10px] leading-4 font-medium tracking-[1.5px] text-muted-foreground">RHYME WebDAV</small>
          </div>
        </div>
        <nav aria-label="页面" className="order-last flex w-full gap-1 sm:order-none sm:w-auto wide:flex-col">
          {pages.map(({ page: target, title, icon: Icon }) => (
            <Button
              key={target}
              variant="ghost"
              aria-current={page === target ? "page" : undefined}
              className={cn(
                "h-auto flex-1 flex-col gap-1 rounded-xl px-1 py-1.5 text-xs text-muted-foreground hover:bg-surface/60 [&_svg]:size-[18px]",
                "aria-[current=page]:border-border aria-[current=page]:bg-surface aria-[current=page]:text-foreground aria-[current=page]:[&_svg]:text-primary",
                "sm:h-[38px] sm:flex-none sm:flex-row sm:gap-2 sm:px-4 sm:text-[13px]",
                "wide:justify-start wide:gap-3 wide:px-3 wide:text-sm"
              )}
              onClick={() => setPage(target)}
            >
              <Icon />
              {title}
            </Button>
          ))}
        </nav>
        <div className="flex min-w-0 items-center gap-1 wide:mt-auto wide:flex-col wide:items-stretch">
          <Account username={status.username} onChange={refresh} />
          <Button
            variant="ghost"
            className="rounded-xl px-2 text-muted-foreground hover:bg-surface/60 wide:h-[38px] wide:justify-start wide:gap-3 wide:px-3 wide:text-sm [&_svg]:size-[18px]"
            onClick={signOut}
          >
            <IconLogout className="hidden wide:block" />
            退出登录
          </Button>
        </div>
      </header>
      {/* 内容面板，在其中滚动。 */}
      <ScrollArea
        className="mx-2 mb-2 min-h-0 min-w-0 flex-1 overflow-hidden rounded-[22px] border bg-surface wide:my-2.5 wide:mr-2.5 wide:ml-0"
        viewportRef={viewport}
      >
        <main ref={main} className="@container mx-auto max-w-[1080px] px-3.5 pt-5 pb-9 sm:px-6 wide:px-9 wide:pt-9">
          {error && (
            <Alert variant="destructive" className="mb-4">
              <IconAlertTriangle />
              <AlertTitle>刷新失败，当前显示上次的数据</AlertTitle>
              <AlertDescription>{error}。每 10 秒自动重试。</AlertDescription>
            </Alert>
          )}
          {page === "devices" && <Devices status={status} onChange={refresh} onShow={setPage} />}
          {page === "backups" && <Backups backups={status.backups} onChange={refresh} />}
          {page === "activities" && <Activities events={status.events} devices={status.devices} onRefresh={refresh} />}
        </main>
      </ScrollArea>
    </div>
  )
}
