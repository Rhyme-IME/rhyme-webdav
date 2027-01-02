import { useId, useState } from "react"

import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { setPrimary, type Device } from "@/lib/api"

type Props = {
  /** 同一个同步目录中的设备。 */
  devices: Device[]
  /** 有多个同步目录时，用来区分的目录名。 */
  directory?: string
  onChange: () => Promise<void>
}

export function PrimaryDevice({ devices, directory, onChange }: Props) {
  const [error, setError] = useState("")
  const [pending, setPending] = useState(false)
  const id = useId()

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
    <div className="flex flex-col gap-2">
      <Field orientation="horizontal">
        <FieldContent>
          <FieldLabel htmlFor={id}>万象设置首次同步以谁为准{directory && `（${directory}）`}</FieldLabel>
          <FieldDescription>
            默认是第一个上传万象设置的设备。只影响首次同步，切换后不会改动已经同步过的设备，之后以最后修改的为准。
          </FieldDescription>
        </FieldContent>
        <Select value={devices.find((device) => device.primary)?.name ?? ""} disabled={pending} onValueChange={select}>
          <SelectTrigger id={id} className="w-36 shrink-0 sm:w-44">
            <SelectValue placeholder="尚未上传" />
          </SelectTrigger>
          <SelectContent>
            {devices.map((device) => (
              <SelectItem key={device.name} value={device.name}>
                {device.alias || device.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <FieldError>{error}</FieldError>
    </div>
  )
}
