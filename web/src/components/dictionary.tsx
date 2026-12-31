import { useEffect, useState } from "react"
import { IconChevronLeft, IconChevronRight, IconSearch } from "@tabler/icons-react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { FieldError } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { dictionaryTitle, fetchEntries, type Device, type EntryPage } from "@/lib/api"

type Props = { device: Device; name: string }

export function Dictionary({ device, name }: Props) {
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" aria-label={`查看 ${device.alias || device.name} 的词库 ${dictionaryTitle(name)}`}>
          <IconSearch data-icon="inline-start" />
          查看
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{dictionaryTitle(name)}</DialogTitle>
          <DialogDescription>来自 {device.alias || device.name}，按使用次数排序，不含已删除的词</DialogDescription>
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
  const [result, setResult] = useState<EntryPage>()
  const [error, setError] = useState("")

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
        if (isCurrent) setError((reason as Error).message)
      }
    }, 200)
    return () => {
      isCurrent = false
      clearTimeout(timer)
    }
  }, [directory, deviceName, name, query, page])

  const pages = result ? Math.max(1, Math.ceil(result.total / result.pageSize)) : 1

  return (
    <>
      <Input
        type="search"
        aria-label="搜索词库"
        placeholder={isPredict ? "词或上文" : "词或拼音，拼音不需要声调"}
        value={query}
        onChange={(event) => {
          setQuery(event.target.value)
          setPage(0)
        }}
      />
      <FieldError>{error}</FieldError>
      {/* 换页后重新创建，回到顶部。 */}
      <ScrollArea key={page} className="-mx-4 h-[55dvh]">
        <div className="px-4">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>词</TableHead>
                <TableHead>{isPredict ? "上文" : "编码"}</TableHead>
                <TableHead className="text-right">次数</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {result?.entries.map((entry, index) => (
                <TableRow key={`${index}\t${entry.code}\t${entry.text}`}>
                  <TableCell className="break-all whitespace-normal">{entry.text}</TableCell>
                  <TableCell className="break-all whitespace-normal text-muted-foreground">{entry.code}</TableCell>
                  <TableCell className="text-right tabular-nums">{entry.count}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          {result?.total === 0 && (
            <p className="py-8 text-center text-muted-foreground">{query.trim() ? "没有匹配的词" : "词库为空"}</p>
          )}
        </div>
      </ScrollArea>
      <div className="flex items-center gap-2">
        <span className="flex-1 text-muted-foreground tabular-nums">
          {result ? `共 ${result.total} 个词，第 ${page + 1} / ${pages} 页` : !error && "正在读取"}
        </span>
        <Button variant="outline" size="icon" aria-label="上一页" disabled={page === 0} onClick={() => setPage(page - 1)}>
          <IconChevronLeft />
        </Button>
        <Button variant="outline" size="icon" aria-label="下一页" disabled={page + 1 >= pages} onClick={() => setPage(page + 1)}>
          <IconChevronRight />
        </Button>
      </div>
    </>
  )
}
