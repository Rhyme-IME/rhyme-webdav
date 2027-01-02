import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { formatTime, type Device } from "@/lib/api"

/** 设置项的中文名，按显示顺序排列。名称与 settings/config.go 一致。 */
const titles = new Map([
  ["script", "文字"],
  ["emoji", "表情候选"],
  ["tone_display", "拼音显示声调"],
  ["charset_filter", "隐藏生僻字"],
  ["page_size", "每页候选数"],
  ["user_predict", "上下文"],
  ["max_context_length", "参考的上文长度（字）"],
  ["number_classifiers", "数字后量词优先"],
  ["contextual_suggestions", "使用语法模型排序"],
  ["fallback_reorder", "退格重打时交换候选"],
  ["completion", "长词补全"],
  ["correction", "按键纠错"],
  ["mixedcode", "混合编码词库"],
  ["mixedcode_completion", "混合编码自动补全"],
  ["slash_commit", "“/”直接上屏"],
  ["english", "英文候选"],
  ["english_chinese", "显示中文翻译"],
  ["english_spacing", "自动加空格"],
  ["fuzzy/z_zh", "模糊音 z / zh"],
  ["fuzzy/c_ch", "模糊音 c / ch"],
  ["fuzzy/s_sh", "模糊音 s / sh"],
  ["fuzzy/nl", "模糊音 n / l"],
  ["fuzzy/hf", "模糊音 h / f"],
  ["fuzzy/rl", "模糊音 r / l"],
  ["fuzzy/ry", "模糊音 r / y"],
  ["fuzzy/kg", "模糊音 k / g"],
  ["fuzzy/en_eng", "模糊音 en / eng"],
  ["fuzzy/in_ing", "模糊音 in / ing"],
])

const values = new Map([
  ["true", "开"],
  ["false", "关"],
  ["off", "关"],
  ["s2s", "简体"],
  ["s2t", "繁体"],
  ["s2hk", "香港繁体"],
  ["s2tw", "台湾繁体"],
  ["reorder", "根据上文调整候选顺序"],
  ["post", "上屏后显示联想词"],
  ["smart", "连续输入英文时"],
  ["before", "单词前"],
  ["after", "单词后"],
])

const order = [...titles.keys()]

type Props = { device: Device; items: NonNullable<Device["settings"]>["items"] }

export function Settings({ device, items }: Props) {
  const deviceTitle = device.alias || device.name
  // 较新的客户端可能上传这里还不认识的设置项，排在最后并显示原名。
  const position = (key: string) => (titles.has(key) ? order.indexOf(key) : order.length)
  const rows = Object.entries(items).sort(([a], [b]) => position(a) - position(b) || a.localeCompare(b))

  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" aria-label={`查看设置，来自 ${deviceTitle}`}>
          查看设置
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader className="pr-6">
          <DialogTitle>万象设置</DialogTitle>
          <DialogDescription className="wrap-anywhere">来自 {deviceTitle}。同一项在多台设备上不同时，以最后修改的为准</DialogDescription>
        </DialogHeader>
        <ScrollArea className="-mx-6 h-[60dvh]">
          <div className="px-6">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>设置项</TableHead>
                  <TableHead>取值</TableHead>
                  <TableHead className="text-right">修改时间</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map(([key, item]) => (
                  <TableRow key={key}>
                    <TableCell>{titles.get(key) ?? key}</TableCell>
                    <TableCell>{values.get(item.value) ?? item.value}</TableCell>
                    <TableCell className="text-right text-muted-foreground tabular-nums">
                      {/* 首次同步时上传的初始值没有真正的修改时间，用小于 1000 的序号表示，与 settings/settings.go 的 editTime 一致。 */}
                      {item.time >= 1000 ? formatTime(new Date(item.time).toISOString()) : "初始值"}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </ScrollArea>
      </DialogContent>
    </Dialog>
  )
}
