import { IconAlertTriangle, IconChevronRight, IconDeviceDesktop, IconDeviceMobile, IconDevices, IconTrash } from "@tabler/icons-react"

import { Confirm } from "@/components/confirm"
import { Dictionary } from "@/components/dictionary"
import { Columns, Detail, Line, PageHeader, Panel, RefreshButton } from "@/components/layout"
import { PrimaryDevice } from "@/components/primary-device"
import { RenameDevice } from "@/components/rename-device"
import { Settings } from "@/components/settings"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty"
import { deleteDevice, dictionaryTitle, directoryTitle, formatSeconds, formatSize, formatTime, type Device, type Status } from "@/lib/api"

/** 客户端应填写的服务器地址，即去掉网页界面自身路径后的地址。 */
const server = new URL("..", location.href).href.replace(/\/$/, "")
/** 客户端默认的同步目录，还没有设备时显示。 */
const defaultDirectory = "Rime/sync"

type Props = {
  status: Status
  onChange: () => Promise<void>
  /** 打开其他页面。 */
  onShow: (page: "backups" | "activities") => void
}

export function Devices({ status, onChange, onShow }: Props) {
  const { devices, username, backups, events } = status
  const directories = [...new Set(devices.map((device) => device.directory))]

  return (
    <>
      <PageHeader title="设备" description={`共 ${devices.length} 台设备 · 上传时间仅在内容变化时更新`}>
        <RefreshButton onRefresh={onChange} />
      </PageHeader>
      {directories.length > 1 && (
        <Alert variant="destructive" className="mb-4">
          <IconAlertTriangle />
          <AlertTitle>设备使用了不同的同步目录</AlertTitle>
          <AlertDescription className="wrap-anywhere">
            同步目录不同的设备之间不会同步。当前目录：{directories.map(directoryTitle).join("、")}
          </AlertDescription>
        </Alert>
      )}
      <Columns
        aside={
          <>
            {devices.length > 0 && <PrimaryDevice directories={directories} devices={devices} onChange={onChange} />}
            <Panel>
              <h2 className="border-b-0 pt-4 text-sm font-semibold">客户端连接信息</h2>
              <dl className="divide-y">
                <Detail title="服务器">{server}</Detail>
                <Detail title="用户名">{username}</Detail>
                <Detail title="同步目录">{directories.map(directoryTitle).join("、") || defaultDirectory}</Detail>
              </dl>
            </Panel>
            <Panel>
              <Line
                title={<h2 className="font-semibold">最近备份</h2>}
                description={backups.items.length ? formatTime(backups.items[0].time) : "还没有备份"}
              >
                <Button variant="ghost" className="-mr-2.5" onClick={() => onShow("backups")}>
                  全部备份
                  <IconChevronRight data-icon="inline-end" />
                </Button>
              </Line>
              <Line
                title={<h2 className="font-semibold">最近活动</h2>}
                description={events.length ? formatSeconds(events[0].time) : "服务启动后还没有活动"}
              >
                <Button variant="ghost" className="-mr-2.5" onClick={() => onShow("activities")}>
                  查看记录
                  <IconChevronRight data-icon="inline-end" />
                </Button>
              </Line>
            </Panel>
          </>
        }
      >
        {devices.length === 0 ? (
          <Panel>
            <Empty className="py-14">
              <EmptyHeader>
                <EmptyMedia variant="icon">
                  <IconDevices />
                </EmptyMedia>
                <EmptyTitle>还没有设备上传词库</EmptyTitle>
                <EmptyDescription>在手机和电脑的同步设置中填写本页的客户端连接信息，同步后显示在这里。</EmptyDescription>
              </EmptyHeader>
            </Empty>
          </Panel>
        ) : (
          devices.map((device) => (
            <DeviceCard key={`${device.directory}/${device.name}`} device={device} onChange={onChange} />
          ))
        )}
      </Columns>
    </>
  )
}

function DeviceCard({ device, onChange }: { device: Device; onChange: () => Promise<void> }) {
  const title = device.alias || device.name
  const { directory, settings } = device
  // 服务端不记录设备类型。rhyme-ios 生成的设备 ID 以 iphone- 开头，其余按电脑显示。
  const Icon = /^(iphone|ipad)/i.test(device.name) ? IconDeviceMobile : IconDeviceDesktop

  return (
    <Panel>
      <div className="flex items-center gap-2 py-3.5">
        <div className="flex min-w-0 flex-1 items-center gap-2.5 min-[510px]:gap-3.5">
          <div className="flex size-[42px] shrink-0 items-center justify-center rounded-[11px] bg-accent text-primary">
            <Icon aria-hidden className="size-6" stroke={1.75} />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <h2 className="text-base leading-snug font-semibold wrap-anywhere">{title}</h2>
              {device.primary && <span className="rounded-md bg-accent px-2 py-0.5 text-[11px] text-primary">首次同步基准</span>}
            </div>
            <p className="font-mono text-[11px] leading-relaxed wrap-anywhere text-muted-foreground sm:text-xs">
              <span className="sr-only">设备 ID：</span>
              {device.name}
              <span aria-hidden className="mx-2">
                /
              </span>
              <span className="sr-only">，同步目录：</span>
              {directoryTitle(directory)}
            </p>
          </div>
        </div>
        <div className="-mr-2 flex shrink-0 gap-0.5">
          <RenameDevice device={device} onChange={onChange} />
          <Confirm
            title={`删除“${title}”？`}
            description="删除这台设备在服务器上的词库、设置和名称，删除前自动备份，备份失败时不删除。其他设备已经合并的词不受影响。这台设备再次同步时会重新出现，不再使用时需要先在设备上关闭同步。"
            action="确认删除"
            destructive
            onConfirm={() => deleteDevice(device)}
            onChange={onChange}
          >
            <Button
              variant="ghost"
              size="icon"
              title="删除"
              aria-label={`删除 ${title}`}
              className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
            >
              <IconTrash className="size-[18px]" />
            </Button>
          </Confirm>
        </div>
      </div>
      {device.snapshots.map(({ name, size, modified }) => (
        <Line
          key={name}
          title={dictionaryTitle(name)}
          description={`${dictionaryTitle(name) === name ? "" : name + " · "}${formatSize(size)} · ${formatTime(modified)}`}
        >
          <Dictionary device={device} name={name} />
        </Line>
      ))}
      {settings ? (
        <Line title="万象设置" description={`${Object.keys(settings.items).length} 项 · ${formatTime(settings.modified)}`}>
          <Settings device={device} items={settings.items} />
        </Line>
      ) : (
        <Line title="万象设置" description="在设备上打开“同步万象设置”并同步后显示">
          <span className="text-xs text-muted-foreground">尚未上传</span>
        </Line>
      )}
    </Panel>
  )
}
