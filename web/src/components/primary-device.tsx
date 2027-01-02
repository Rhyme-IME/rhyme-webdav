import { useId, useState } from "react"

import { Well } from "@/components/layout"
import { FieldError } from "@/components/ui/field"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { directoryTitle, setPrimary, type Device } from "@/lib/api"

type Props = { directories: string[]; devices: Device[]; onChange: () => Promise<void> }

/** 选择首次同步的基准设备。同步目录不同的设备之间不会同步，所以每个目录分别选择。 */
export function PrimaryDevice({ directories, devices, onChange }: Props) {
  const id = useId()

  return (
    <Well>
      <h2 id={`${id}-title`} className="text-sm font-semibold">
        首次同步以谁为准
      </h2>
      <p id={`${id}-description`} className="mt-1.5 text-xs leading-relaxed text-muted-foreground">
        默认是第一个上传万象设置的设备。只影响首次同步，切换后不会改动已经同步过的设备，之后以最后修改的为准。
      </p>
      {directories.map((directory) => (
        <Choice
          key={directory}
          id={id}
          directory={directory}
          showsDirectory={directories.length > 1}
          devices={devices.filter((device) => device.directory === directory)}
          onChange={onChange}
        />
      ))}
    </Well>
  )
}

type ChoiceProps = {
  /** 标题和说明的 id 前缀。 */
  id: string
  directory: string
  showsDirectory: boolean
  devices: Device[]
  onChange: () => Promise<void>
}

function Choice({ id, directory, showsDirectory, devices, onChange }: ChoiceProps) {
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)
  const label = useId()

  async function select(name: string) {
    const device = devices.find((device) => device.name === name)
    if (!device) return
    setPending(true)
    setError("")
    try {
      await setPrimary(device)
      await onChange()
    } catch (reason) {
      setError((reason as Error).message)
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="mt-3">
      {showsDirectory && (
        <p id={label} className="mb-1.5 text-xs wrap-anywhere">
          同步目录 {directoryTitle(directory)}
        </p>
      )}
      <Select value={devices.find((device) => device.primary)?.name ?? ""} disabled={pending} onValueChange={select}>
        <SelectTrigger
          aria-labelledby={showsDirectory ? `${id}-title ${label}` : `${id}-title`}
          aria-describedby={`${id}-description`}
          className="w-full"
        >
          <SelectValue placeholder="尚未指定" />
        </SelectTrigger>
        <SelectContent position="popper" className="w-(--radix-select-trigger-width)">
          {devices.map((device) => (
            <SelectItem key={device.name} value={device.name} className="wrap-anywhere">
              {device.alias || device.name}
              {!device.settings && "（尚未上传）"}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <FieldError className="mt-2">{error}</FieldError>
    </div>
  )
}
