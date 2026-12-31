import { IconAlertTriangle, IconDownload, IconLock, IconUpload } from "@tabler/icons-react"

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemMedia, ItemTitle } from "@/components/ui/item"
import { displayPath, formatTime, type Activity, type Device } from "@/lib/api"

const kinds = {
  upload: { icon: IconUpload, title: "上传" },
  download: { icon: IconDownload, title: "下载" },
  denied: { icon: IconLock, title: "登录失败" },
  failed: { icon: IconAlertTriangle, title: "请求失败" },
}

export function Activities({ events, devices }: { events: Activity[]; devices: Device[] }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>最近活动</h2>
        </CardTitle>
        <CardDescription>
          {events.length ? "服务启动后的最近 30 条记录，重启后清空。" : "服务启动后还没有上传或下载。"}
        </CardDescription>
      </CardHeader>
      {events.length > 0 && (
        <CardContent>
          <ItemGroup>
            {events.map((event, index) => {
              const { icon: Icon, title } = kinds[event.kind]
              return (
                <Item key={`${event.time}-${index}`} size="xs" role="listitem" className="flex-nowrap px-0">
                  <ItemMedia variant="icon">
                    <Icon />
                  </ItemMedia>
                  <ItemContent className="min-w-0">
                    <ItemTitle>{event.kind === "failed" ? `${title}（${event.status}）` : title}</ItemTitle>
                    <ItemDescription className="break-all">
                      {event.path ? `${displayPath(event.path, devices)}，来自 ${event.remote}` : `来自 ${event.remote}`}
                    </ItemDescription>
                  </ItemContent>
                  <ItemActions className="self-start text-xs text-muted-foreground tabular-nums">
                    <time dateTime={event.time}>{formatTime(event.time)}</time>
                  </ItemActions>
                </Item>
              )
            })}
          </ItemGroup>
        </CardContent>
      )}
    </Card>
  )
}
