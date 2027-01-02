import { useEffect, useState } from "react"
import { IconAlertTriangle } from "@tabler/icons-react"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Spinner } from "@/components/ui/spinner"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { dictionaryTitle, fetchEntries, type Device, type EntryPage } from "@/lib/api"

type Props = { device: Device; name: string }

export function Dictionary({ device, name }: Props) {
  const deviceTitle = device.alias || device.name

  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" aria-label={`查看词库 ${dictionaryTitle(name)}，来自 ${deviceTitle}`}>
          查看词库
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader className="pr-6">
          <DialogTitle>{dictionaryTitle(name)}</DialogTitle>
          <DialogDescription className="wrap-anywhere">来自 {deviceTitle}，按使用次数排序，不含已删除的词</DialogDescription>
        </DialogHeader>
        <Entries device={device} name={name} />
      </DialogContent>
    </Dialog>
  )
}

function Entries({ device, name }: Props) {
  const { directory, name: deviceName } = device
  // 上下文词库记录的是在什么内容之后输入了这个词，没有拼音。
  const isPredict = name === "predict"
  const [query, setQuery] = useState("")
  const [page, setPage] = useState(0)
  const [attempt, setAttempt] = useState(0)
  const [result, setResult] = useState<EntryPage>()
  const [error, setError] = useState("")
  const [pending, setPending] = useState(true)

  useEffect(() => {
    let isCurrent = true
    // 停止输入后再搜索。
    const timer = setTimeout(async () => {
      try {
        const next = await fetchEntries({ directory, device: deviceName, name, query, page: String(page) })
        if (!isCurrent) return
        setResult(next)
        setError("")
      } catch (reason) {
        if (!isCurrent) return
        setResult(undefined)
        setError((reason as Error).message)
      }
      setPending(false)
    }, 200)
    return () => {
      isCurrent = false
      clearTimeout(timer)
    }
  }, [directory, deviceName, name, query, page, attempt])

  function search(text: string) {
    setQuery(text)
    setPage(0)
    setPending(true)
  }

  function turn(next: number) {
    setPage(next)
    setPending(true)
  }

  const pages = result ? Math.max(1, Math.ceil(result.total / result.pageSize)) : 1

  return (
    <>
      <Input
        type="search"
        aria-label="搜索词库"
        placeholder={isPredict ? "词或上文" : "词或拼音，无需声调"}
        value={query}
        onChange={(event) => search(event.target.value)}
      />
      {/* 换页后重新创建，回到顶部。 */}
      <ScrollArea key={page} className="-mx-6 h-[55dvh]">
        <div aria-busy={pending} className="px-6 transition-opacity aria-busy:opacity-60">
          {error ? (
            <Alert variant="destructive">
              <IconAlertTriangle />
              <AlertTitle>读取词库失败</AlertTitle>
              <AlertDescription className="wrap-anywhere">{error}</AlertDescription>
              <div className="col-start-2 mt-2">
                <Button
                  variant="outline"
                  className="text-foreground"
                  disabled={pending}
                  onClick={() => {
                    setPending(true)
                    setAttempt(attempt + 1)
                  }}
                >
                  {pending && <Spinner data-icon="inline-start" />}
                  重试
                </Button>
              </div>
            </Alert>
          ) : (
            <>
              <Table className="table-fixed">
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-[38%]">词</TableHead>
                    <TableHead>{isPredict ? "上文" : "编码"}</TableHead>
                    <TableHead className="w-16 text-right">次数</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {result?.entries.map((entry, index) => (
                    <TableRow key={`${index}\t${entry.code}\t${entry.text}`}>
                      <TableCell>{entry.text}</TableCell>
                      <TableCell className="text-muted-foreground">{entry.code}</TableCell>
                      <TableCell className="text-right tabular-nums">{entry.count}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
              {result?.total === 0 && (
                <p className="py-14 text-center text-muted-foreground">{query.trim() ? "没有匹配的词" : "词库为空"}</p>
              )}
              {!result && <p className="py-14 text-center text-muted-foreground">正在读取</p>}
            </>
          )}
        </div>
      </ScrollArea>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span aria-live="polite" className="text-muted-foreground tabular-nums">
          {result && `共 ${result.total} 个词 · 第 ${page + 1} / ${pages} 页`}
        </span>
        <div className="flex gap-1.5">
          <Button variant="outline" disabled={!result || page === 0} onClick={() => turn(page - 1)}>
            上一页
          </Button>
          <Button variant="outline" disabled={!result || page + 1 >= pages} onClick={() => turn(page + 1)}>
            下一页
          </Button>
        </div>
      </div>
    </>
  )
}
