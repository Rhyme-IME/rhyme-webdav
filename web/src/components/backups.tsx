import { useId, useState, type FormEvent } from "react"
import { IconAlertTriangle, IconArchive } from "@tabler/icons-react"

import { Confirm } from "@/components/confirm"
import { Columns, Line, PageHeader, Panel } from "@/components/layout"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { FieldError } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { backupUrl, configureBackups, createBackup, formatSize, formatTime, restoreBackup, type Backups as Status } from "@/lib/api"

const kinds = { manual: "手动备份", automatic: "自动备份", "before-delete": "删除设备前的备份", "before-restore": "还原前的备份" }
/** 列表默认显示的份数。 */
const collapsed = 5

export function Backups({ backups, onChange }: { backups: Status; onChange: () => Promise<void> }) {
  const { automatic, keep, failure, items } = backups
  const [backupError, setBackupError] = useState("")
  const [settingsError, setSettingsError] = useState("")
  const [pending, setPending] = useState<"backup" | "settings">()
  const [expanded, setExpanded] = useState(false)
  // 未保存的份数。页面定时刷新，不能覆盖正在输入的内容。
  const [draft, setDraft] = useState<string>()
  const id = useId()

  async function run(kind: "backup" | "settings", action: () => Promise<void>) {
    const setError = kind === "backup" ? setBackupError : setSettingsError
    setPending(kind)
    setError("")
    try {
      await action()
      await onChange()
      return true
    } catch (reason) {
      setError((reason as Error).message)
      return false
    } finally {
      setPending(undefined)
    }
  }

  async function saveKeep(event: FormEvent) {
    event.preventDefault()
    if (await run("settings", () => configureBackups(automatic, Number(draft)))) setDraft(undefined)
  }

  return (
    <>
      <PageHeader title="备份" description="包含所有设备的词库、万象设置和名称，不包含剪贴板。">
        <Button disabled={!!pending} onClick={() => run("backup", createBackup)}>
          {pending === "backup" ? <Spinner data-icon="inline-start" /> : <IconArchive data-icon="inline-start" />}
          立即备份
        </Button>
      </PageHeader>
      {backupError && (
        <Alert variant="destructive" className="mb-4">
          <IconAlertTriangle />
          <AlertTitle>没有完成备份</AlertTitle>
          <AlertDescription className="wrap-anywhere">{backupError}</AlertDescription>
        </Alert>
      )}
      {failure && (
        <Alert variant="destructive" className="mb-4">
          <IconAlertTriangle />
          <AlertTitle>自动备份失败</AlertTitle>
          <AlertDescription className="wrap-anywhere">{failure}。每 10 分钟自动重试。</AlertDescription>
        </Alert>
      )}
      <Columns
        aside={
          <Panel>
            <Line title={<Label htmlFor={`${id}-automatic`} className="font-normal">自动备份</Label>} description="每天一次，内容没有变化时跳过。">
              <Switch
                id={`${id}-automatic`}
                checked={automatic}
                disabled={!!pending}
                onCheckedChange={(isOn) => run("settings", () => configureBackups(isOn, keep))}
              />
            </Line>
            <form onSubmit={saveKeep} className="py-3.5">
              <Label htmlFor={`${id}-keep`} className="font-normal">保留份数</Label>
              <p id={`${id}-keep-description`} className="mt-1 mb-2.5 text-[12.5px] text-muted-foreground">
                1 到 100 份，手动和自动备份合并计算，超出后在下次备份时删除最早的。
              </p>
              <div className="flex gap-2">
                <Input
                  id={`${id}-keep`}
                  type="number"
                  min={1}
                  max={100}
                  required
                  aria-describedby={`${id}-keep-description`}
                  className="w-20"
                  value={draft ?? keep}
                  onChange={(event) => setDraft(event.target.value)}
                />
                <Button
                  type="submit"
                  variant="outline"
                  className="h-10"
                  disabled={!!pending || draft === undefined || draft === String(keep)}
                >
                  保存
                </Button>
              </div>
              <FieldError className="mt-2">{settingsError}</FieldError>
            </form>
          </Panel>
        }
      >
        <Panel className="divide-y-0">
          <h2 className="pt-4 text-sm font-semibold">
            备份记录<span className="ml-3 text-xs font-normal text-muted-foreground">{items.length} 份</span>
          </h2>
          {items.length === 0 ? (
            <p className="py-14 text-center text-muted-foreground">还没有备份</p>
          ) : (
            <div role="list" className="divide-y">
              {items.slice(0, expanded ? undefined : collapsed).map((backup) => (
                <Line
                  key={backup.id}
                  role="listitem"
                  title={<time dateTime={backup.time}>{formatTime(backup.time)}</time>}
                  description={`${kinds[backup.kind]} · ${formatSize(backup.size)}`}
                >
                  <Button variant="outline" asChild>
                    <a href={backupUrl(backup)} download aria-label={`下载 ${formatTime(backup.time)} 的备份`}>
                      下载
                    </a>
                  </Button>
                  <Confirm
                    title={`还原到 ${formatTime(backup.time)}？`}
                    description="服务器上的词库和设置恢复为备份时的内容。还原前自动备份现在的内容，备份失败时不还原。备份之后新增的设备和词库保留。各设备下次同步时与还原的内容合并，设备上已有的词不会减少。"
                    action="确认还原"
                    onConfirm={() => restoreBackup(backup)}
                    onChange={onChange}
                  >
                    <Button variant="ghost" aria-label={`还原到 ${formatTime(backup.time)}`}>
                      还原
                    </Button>
                  </Confirm>
                </Line>
              ))}
            </div>
          )}
          {items.length > collapsed && (
            <div className="border-t py-2.5">
              <Button variant="ghost" className="-ml-1.5 px-1.5" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
                {expanded ? "收起" : `显示全部 ${items.length} 份`}
              </Button>
            </div>
          )}
        </Panel>
      </Columns>
    </>
  )
}
