import { IconAdjustmentsHorizontal, IconAlertTriangle, IconBook2, IconDevices, IconTrash } from "@tabler/icons-react"

import { Confirm } from "@/components/confirm"
import { Dictionary } from "@/components/dictionary"
import { PrimaryDevice } from "@/components/primary-device"
import { RenameDevice } from "@/components/rename-device"
import { Settings } from "@/components/settings"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/ui/empty"
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemMedia, ItemTitle } from "@/components/ui/item"
import { deleteDevice, dictionaryTitle, formatSize, formatTime, type Status } from "@/lib/api"

/** 客户端应填写的服务器地址，即去掉网页界面自身路径后的地址。 */
const server = new URL("..", location.href).href.replace(/\/$/, "")

export function Devices({ status, onChange }: { status: Status; onChange: () => Promise<void> }) {
  const { devices, username } = status
  const directories = [...new Set(devices.map((device) => device.directory))]

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>设备</h2>
        </CardTitle>
        <CardDescription>
          各设备上传的词库和万象设置。没有变化时不重新上传，时间保持不变。打开“同步万象设置”并同步过的设备才有万象设置。
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {directories.length > 1 && (
          <Alert variant="destructive">
            <IconAlertTriangle />
            <AlertTitle>设备使用了不同的同步目录</AlertTitle>
            <AlertDescription>
              同步目录不同的设备之间不会同步。当前目录：{directories.map((name) => name || "根目录").join("、")}
            </AlertDescription>
          </Alert>
        )}
        {directories.map((directory) => (
          <PrimaryDevice
            key={directory}
            devices={devices.filter((device) => device.directory === directory)}
            directory={directories.length > 1 ? directory || "根目录" : undefined}
            onChange={onChange}
          />
        ))}
        {devices.length === 0 ? (
          <Empty>
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <IconDevices />
              </EmptyMedia>
              <EmptyTitle>还没有设备上传词库</EmptyTitle>
              <EmptyDescription>
                手机和电脑的服务器填写 {server}，用户名填写 {username}，同步目录填写 Rime/sync。
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <ItemGroup>
            {devices.map((device) => (
              <Item key={`${device.directory}/${device.name}`} variant="outline" role="listitem">
                <ItemContent className="min-w-0">
                  <div className="flex items-center gap-1">
                    <ItemTitle className="break-all">{device.alias || device.name}</ItemTitle>
                    <RenameDevice device={device} onChange={onChange} />
                    <Confirm
                      title={`删除“${device.alias || device.name}”？`}
                      description="删除这台设备在服务器上的词库、设置和名称，删除前自动备份。其他设备已经合并的词不受影响。这台设备再次同步时会重新出现，不再使用时需要先在设备上关闭同步。"
                      action="删除"
                      destructive
                      onConfirm={() => deleteDevice(device)}
                      onChange={onChange}
                    >
                      <Button variant="ghost" size="icon-sm" aria-label={`删除 ${device.alias || device.name}`}>
                        <IconTrash />
                      </Button>
                    </Confirm>
                  </div>
                  {device.alias && <ItemDescription className="break-all">设备 ID：{device.name}</ItemDescription>}
                  <ItemDescription>同步目录：{device.directory || "根目录"}</ItemDescription>
                  {device.snapshots.map((snapshot) => (
                    <Item key={snapshot.name} size="xs" variant="muted" className="mt-2">
                      <ItemMedia variant="icon">
                        <IconBook2 />
                      </ItemMedia>
                      <ItemContent className="min-w-0">
                        <ItemTitle>{dictionaryTitle(snapshot.name)}</ItemTitle>
                        <ItemDescription>
                          {dictionaryTitle(snapshot.name) !== snapshot.name && `${snapshot.name}，`}
                          {formatSize(snapshot.size)}，更新于 {formatTime(snapshot.modified)}
                        </ItemDescription>
                      </ItemContent>
                      <ItemActions>
                        <Dictionary device={device} name={snapshot.name} />
                      </ItemActions>
                    </Item>
                  ))}
                  {device.settings && (
                    <Item size="xs" variant="muted" className="mt-2">
                      <ItemMedia variant="icon">
                        <IconAdjustmentsHorizontal />
                      </ItemMedia>
                      <ItemContent className="min-w-0">
                        <ItemTitle>万象设置</ItemTitle>
                        <ItemDescription>
                          {Object.keys(device.settings.items).length} 项，更新于 {formatTime(device.settings.modified)}
                        </ItemDescription>
                      </ItemContent>
                      <ItemActions>
                        <Settings device={device} items={device.settings.items} />
                      </ItemActions>
                    </Item>
                  )}
                </ItemContent>
              </Item>
            ))}
          </ItemGroup>
        )}
      </CardContent>
    </Card>
  )
}
