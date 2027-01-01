import { useId, useState, type FormEvent } from "react"
import { IconAlertTriangle, IconArchive, IconDownload, IconRestore } from "@tabler/icons-react"

import { Confirm } from "@/components/confirm"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemMedia, ItemTitle } from "@/components/ui/item"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { backupUrl, configureBackups, createBackup, formatSize, formatTime, restoreBackup, type Backups as Status } from "@/lib/api"

const kinds = { manual: "手动备份", automatic: "自动备份", "before-delete": "删除设备前的备份", "before-restore": "还原前的备份" }
/** 列表默认显示的份数。 */
const collapsed = 5

export function Backups({ backups, onChange }: { backups: Status; onChange: () => Promise<void> }) {
  const { automatic, keep, failure, items } = backups
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)
  const [expanded, setExpanded] = useState(false)
  // 未保存的份数。页面定时刷新，不能覆盖正在输入的内容。
  const [draft, setDraft] = useState<string>()
  const id = useId()

  async function run(action: () => Promise<void>) {
    setPending(true)
    setError("")
    try {
      await action()
      await onChange()
      return true
    } catch (reason) {
      setError((reason as Error).message)
      return false
    } finally {
      setPending(false)
    }
  }

  async function saveKeep(event: FormEvent) {
    event.preventDefault()
    if (await run(() => configureBackups(automatic, Number(draft)))) setDraft(undefined)
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>备份</h2>
        </CardTitle>
        <CardDescription>
          包含所有设备的词库、万象设置和名称，不包含剪贴板。备份与词库保存在同一个数据目录，需要防范硬盘损坏时应下载到其他地方。
        </CardDescription>
        <CardAction>
          <Button variant="outline" disabled={pending} onClick={() => run(createBackup)}>
            {pending ? <Spinner data-icon="inline-start" /> : <IconArchive data-icon="inline-start" />}
            立即备份
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {failure && (
          <Alert variant="destructive">
            <IconAlertTriangle />
            <AlertTitle>自动备份失败</AlertTitle>
            <AlertDescription>{failure}。每 10 分钟自动重试。</AlertDescription>
          </Alert>
        )}
        <Field orientation="horizontal">
          <FieldContent>
            <FieldLabel htmlFor={`${id}-automatic`}>自动备份</FieldLabel>
            <FieldDescription>每天一次，内容没有变化时跳过。</FieldDescription>
          </FieldContent>
          <Switch
            id={`${id}-automatic`}
            checked={automatic}
            disabled={pending}
            onCheckedChange={(isOn) => run(() => configureBackups(isOn, keep))}
          />
        </Field>
        <form onSubmit={saveKeep}>
          <Field orientation="horizontal">
            <FieldContent>
              <FieldLabel htmlFor={`${id}-keep`}>保留份数</FieldLabel>
              <FieldDescription>手动和自动备份合并计算，超出后在下次备份时删除最早的。</FieldDescription>
            </FieldContent>
            <Input
              id={`${id}-keep`}
              type="number"
              min={1}
              max={100}
              required
              className="w-18"
              value={draft ?? keep}
              onChange={(event) => setDraft(event.target.value)}
            />
            <Button type="submit" variant="outline" disabled={pending || draft === undefined || draft === String(keep)}>
              保存
            </Button>
          </Field>
        </form>
        <FieldError>{error}</FieldError>
        {items.length > 0 && (
          <ItemGroup>
            {items.slice(0, expanded ? undefined : collapsed).map((backup) => (
              <Item key={backup.id} size="xs" variant="muted" role="listitem">
                <ItemMedia variant="icon">
                  <IconArchive />
                </ItemMedia>
                <ItemContent className="min-w-0">
                  <ItemTitle>
                    <time dateTime={backup.time}>{formatTime(backup.time)}</time>
                  </ItemTitle>
                  <ItemDescription>
                    {kinds[backup.kind]}，{formatSize(backup.size)}
                  </ItemDescription>
                </ItemContent>
                <ItemActions>
                  <Button variant="ghost" size="icon-sm" asChild>
                    <a href={backupUrl(backup)} download aria-label={`下载 ${formatTime(backup.time)} 的备份`}>
                      <IconDownload />
                    </a>
                  </Button>
                  <Confirm
                    title={`还原到 ${formatTime(backup.time)}？`}
                    description="服务器上的词库和设置恢复为备份时的内容，还原前自动备份现在的内容。备份之后新增的设备和词库保留。各设备下次同步时与还原的内容合并，设备上已有的词不会减少。"
                    action="还原"
                    onConfirm={() => restoreBackup(backup)}
                    onChange={onChange}
                  >
                    <Button variant="ghost" size="icon-sm" aria-label={`还原到 ${formatTime(backup.time)}`}>
                      <IconRestore />
                    </Button>
                  </Confirm>
                </ItemActions>
              </Item>
            ))}
          </ItemGroup>
        )}
        {items.length > collapsed && (
          <Button variant="ghost" onClick={() => setExpanded(!expanded)}>
            {expanded ? "收起" : `显示全部 ${items.length} 份`}
          </Button>
        )}
      </CardContent>
    </Card>
  )
}
