import { useState } from "react"
import { IconAlertTriangle, IconDownload, IconLock, IconUpload } from "@tabler/icons-react"

import { PageHeader, Panel, RefreshButton } from "@/components/layout"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { displayPath, formatSeconds, type Activity, type Device } from "@/lib/api"

const kinds = {
  upload: { icon: IconUpload, title: "上传", color: "text-primary" },
  download: { icon: IconDownload, title: "下载", color: "text-primary" },
  denied: { icon: IconLock, title: "登录失败", color: "text-destructive" },
  failed: { icon: IconAlertTriangle, title: "请求失败", color: "text-destructive" },
}

const filters = [["all", "全部"], ...Object.entries(kinds).map(([kind, { title }]) => [kind, title])]

type Props = { events: Activity[]; devices: Device[]; onRefresh: () => Promise<void> }

export function Activities({ events, devices, onRefresh }: Props) {
  const [filter, setFilter] = useState("all")
  const shown = events.filter((event) => filter === "all" || event.kind === filter)

  return (
    <>
      <PageHeader title="最近活动" description="服务启动后的最近 30 条记录，重启后清空。">
        <RefreshButton onRefresh={onRefresh} />
      </PageHeader>
      <Panel className="divide-y-0">
        <div role="group" aria-label="活动类型" className="flex flex-wrap gap-0.5 pt-3.5 pb-1.5">
          {filters.map(([kind, title]) => (
            <Button
              key={kind}
              variant="ghost"
              aria-pressed={filter === kind}
              className="h-[33px] text-muted-foreground aria-pressed:bg-accent aria-pressed:font-semibold aria-pressed:text-primary"
              onClick={() => setFilter(kind)}
            >
              {title}
            </Button>
          ))}
        </div>
        {shown.length === 0 ? (
          <p className="border-t py-14 text-center text-muted-foreground">
            {events.length ? "没有匹配的记录" : "服务启动后还没有上传或下载"}
          </p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>时间</TableHead>
                <TableHead>活动</TableHead>
                <TableHead>资源</TableHead>
                <TableHead className="hidden sm:table-cell">来源</TableHead>
                <TableHead className="text-right">状态</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {shown.map((event, index) => {
                const { icon: Icon, title, color } = kinds[event.kind]
                return (
                  <TableRow key={`${event.time}-${index}`}>
                    <TableCell className="w-px wrap-normal tabular-nums sm:pr-6 sm:whitespace-nowrap">
                      <time dateTime={event.time}>{formatSeconds(event.time)}</time>
                    </TableCell>
                    <TableCell className="w-px whitespace-nowrap sm:pr-6">
                      <span className="flex items-center gap-1.5">
                        <Icon aria-hidden className={`hidden size-4 sm:block ${color}`} />
                        {title}
                      </span>
                    </TableCell>
                    <TableCell>
                      {event.path ? displayPath(event.path, devices) : "登录"}
                      {/* 窄屏放不下来源一列，改为显示在资源下方。 */}
                      <span className="block text-xs text-muted-foreground sm:hidden">来自 {event.remote}</span>
                    </TableCell>
                    <TableCell className="hidden w-px tabular-nums sm:table-cell sm:pr-6 lg:whitespace-nowrap">
                      {/* 放得下 IPv4 地址，更长的 IPv6 地址换行。 */}
                      <span className="block min-w-28">{event.remote}</span>
                    </TableCell>
                    <TableCell className="text-right tabular-nums">{event.status}</TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        )}
      </Panel>
    </>
  )
}
