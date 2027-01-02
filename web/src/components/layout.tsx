import { useState, type ReactNode } from "react"
import { IconRefresh } from "@tabler/icons-react"

import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Item, ItemActions, ItemContent, ItemDescription, ItemTitle } from "@/components/ui/item"
import { Spinner } from "@/components/ui/spinner"
import { cn } from "@/lib/utils"

/** 页面标题。切换页面后焦点可能移到标题上，所以它可以获得焦点。 */
export function PageHeader({ title, description, children }: { title: string; description: ReactNode; children?: ReactNode }) {
  return (
    <div className="mb-5 flex flex-wrap items-center justify-between gap-3">
      <div className="min-w-0">
        <h1 tabIndex={-1} className="text-[21px] leading-snug font-semibold tracking-wide wrap-anywhere outline-none sm:text-[23px]">
          {title}
        </h1>
        <p className="mt-0.5 text-xs leading-relaxed wrap-anywhere text-muted-foreground">{description}</p>
      </div>
      {children}
    </div>
  )
}

export function RefreshButton({ onRefresh }: { onRefresh: () => Promise<void> }) {
  const [pending, setPending] = useState(false)

  async function refresh() {
    setPending(true)
    await onRefresh()
    setPending(false)
  }

  return (
    <Button variant="outline" disabled={pending} onClick={refresh}>
      {pending ? <Spinner data-icon="inline-start" /> : <IconRefresh data-icon="inline-start" />}
      刷新
    </Button>
  )
}

/** 主列和辅列，窄屏时上下排列。 */
export function Columns({ children, aside }: { children: ReactNode; aside: ReactNode }) {
  return (
    <div className="grid items-start gap-5 @[740px]:grid-cols-[minmax(0,1.85fr)_minmax(254px,1fr)]">
      <div className="grid min-w-0 gap-4">{children}</div>
      <div className="grid min-w-0 gap-4">{aside}</div>
    </div>
  )
}

/** 卡片，其中的各行用细线隔开。 */
export function Panel({ className, ...props }: React.ComponentProps<typeof Card>) {
  return <Card className={cn("gap-0 divide-y px-3.5 py-0 sm:px-5", className)} {...props} />
}

type LineProps = { title: ReactNode; description?: ReactNode; children?: ReactNode; role?: string }

export function Line({ title, description, children, role }: LineProps) {
  return (
    <Item role={role} className="gap-x-3 gap-y-2.5 rounded-none border-x-0 border-t-0 border-border px-0 py-3.5 last:border-b-0">
      <ItemContent className="min-w-0 basis-40 gap-0.5">
        <ItemTitle className="line-clamp-none w-auto font-normal wrap-anywhere">{title}</ItemTitle>
        {description && <ItemDescription className="line-clamp-none text-[12.5px] wrap-anywhere">{description}</ItemDescription>}
      </ItemContent>
      {children && <ItemActions className="max-w-full flex-wrap gap-1.5">{children}</ItemActions>}
    </Item>
  )
}

/** 名称和取值，取值过长时换行。 */
export function Detail({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap justify-between gap-x-4 gap-y-1 py-3.5">
      <dt>{title}</dt>
      <dd className="min-w-0 font-mono text-xs leading-[21px] wrap-anywhere text-muted-foreground">{children}</dd>
    </div>
  )
}

/** 带底色和波纹的区域。 */
export function Well({ children }: { children: ReactNode }) {
  return (
    <section className="relative overflow-hidden rounded-[15px] bg-linear-[125deg] from-accent to-card p-4 sm:px-5 sm:py-[19px]">
      <Waves />
      <div className="relative">{children}</div>
    </section>
  )
}

/** 波纹只用于装饰。 */
function Waves() {
  return (
    <svg aria-hidden width="235" height="90" viewBox="0 0 235 90" fill="none" className="pointer-events-none absolute right-0 bottom-0 text-primary opacity-20">
      {Array.from({ length: 12 }, (_, index) => (
        <path
          key={index}
          stroke="currentColor"
          d={`M0 ${91 + index * 3} Q62 ${103 - index * 3} 130 ${60 + index * 3} T250 ${18 + 5 * index}`}
        />
      ))}
    </svg>
  )
}
