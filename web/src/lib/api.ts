export type Snapshot = { name: string; size: number; modified: string }
export type Device = {
  /** 设备 ID，也是目录名。 */
  name: string
  /** 用户设置的名称，没有设置时为空。 */
  alias: string
  directory: string
  snapshots: Snapshot[]
  /** 设备上传的万象设置，没有上传时为 null。 */
  settings: { modified: string; items: Record<string, { value: string; time: number }> } | null
}
export type Activity = {
  time: string
  kind: "upload" | "download" | "denied" | "failed"
  path: string
  remote: string
  status: number
}
export type Status = {
  username: string
  devices: Device[]
  events: Activity[]
}

export type EntryPage = {
  total: number
  pageSize: number
  entries: { text: string; code: string; count: number }[]
}

export class Unauthorized extends Error {}

async function request(path: string, init?: RequestInit) {
  let response: Response
  try {
    response = await fetch("api/" + path, init)
  } catch {
    throw new Error("无法连接服务器")
  }
  if (response.ok) return response
  const message = (await response.text()).trim() || `服务器返回错误 ${response.status}`
  throw response.status === 401 ? new Unauthorized(message) : new Error(message)
}

export async function fetchStatus(): Promise<Status> {
  return (await request("status")).json()
}

export async function fetchEntries(form: Record<string, string>): Promise<EntryPage> {
  return (await request("entries?" + new URLSearchParams(form))).json()
}

export async function rename(device: Device, alias: string) {
  await request("rename", {
    method: "POST",
    body: JSON.stringify({ directory: device.directory, device: device.name, alias }),
  })
}

export async function login(username: string, password: string) {
  await request("login", {
    method: "POST",
    body: JSON.stringify({ username, password }),
  })
}

export async function logout() {
  await request("logout", { method: "POST" })
}

/** 万象拼音各词库的中文名，只用于显示，请求时仍用原名。 */
const dictionaryTitles = new Map([
  ["wanxiang", "万象拼音"],
  ["zc", "万象拼音（增强版）"],
  ["en", "英文"],
  ["predict", "上下文记录"],
  ["sequence", "手动排序"],
  ["stats", "输入统计"],
])

export function dictionaryTitle(name: string) {
  return dictionaryTitles.get(name) ?? name
}

/** 把路径中的设备 ID 换成设备名称。 */
export function displayPath(path: string, devices: Device[]) {
  for (const { directory, name, alias } of devices) {
    const parent = directory && directory + "/"
    const folder = `${parent}${name}/`
    if (alias && path.startsWith(folder)) return `${parent}${alias}/${path.slice(folder.length)}`
  }
  return path
}

const time = new Intl.DateTimeFormat("zh-CN", {
  month: "long",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
})

export function formatTime(value: string) {
  return time.format(new Date(value))
}

export function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}
