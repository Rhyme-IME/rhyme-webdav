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
  /** 首次同步万象设置时以这台设备为准。 */
  primary: boolean
}
export type Activity = {
  time: string
  kind: "upload" | "download" | "denied" | "failed"
  path: string
  remote: string
  status: number
}
export type Backup = {
  id: string
  time: string
  kind: "manual" | "automatic" | "before-delete" | "before-restore"
  size: number
}
export type Backups = {
  automatic: boolean
  /** 保留的份数。 */
  keep: number
  /** 最近一次自动备份失败的原因，没有失败时为空。 */
  failure: string
  /** 新的在前。 */
  items: Backup[]
}
export type Status = {
  username: string
  devices: Device[]
  events: Activity[]
  backups: Backups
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

async function post(path: string, form?: object) {
  await request(path, { method: "POST", body: form && JSON.stringify(form) })
}

export const rename = (device: Device, alias: string) =>
  post("rename", { directory: device.directory, device: device.name, alias })

export const deleteDevice = (device: Device) => post("delete", { directory: device.directory, device: device.name })

export const setPrimary = (device: Device) => post("primary", { directory: device.directory, device: device.name })

export const createBackup = () => post("backup")

export const restoreBackup = (backup: Backup) => post("backup/restore", { id: backup.id })

export const configureBackups = (automatic: boolean, keep: number) => post("backup/settings", { automatic, keep })

export const backupUrl = (backup: Backup) => "api/backup/file?" + new URLSearchParams({ id: backup.id })

export const login = (username: string, password: string) => post("login", { username, password })

export const changeAccount = (username: string, current: string, password: string) =>
  post("account", { username, current, password })

export const logout = () => post("logout")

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

const snapshotSuffix = ".userdb.txt"
const settingsFile = "wanxiang-settings.json"

/** 显示活动涉及的文件。设备的词库和设置显示为名称，其他文件显示路径。 */
export function displayPath(path: string, devices: Device[]) {
  const hasManyDirectories = new Set(devices.map((device) => device.directory)).size > 1
  for (const { directory, name, alias } of devices) {
    const folder = `${directory && directory + "/"}${name}/`
    if (!path.startsWith(folder)) continue
    const file = path.slice(folder.length)
    const title = file === settingsFile ? "万象设置" : file.endsWith(snapshotSuffix) ? dictionaryTitle(file.slice(0, -snapshotSuffix.length)) : file
    return [...(hasManyDirectories ? [directoryTitle(directory)] : []), alias || name, title].join(" / ")
  }
  return path
}

export function directoryTitle(directory: string) {
  return directory || "根目录"
}

const day = new Intl.DateTimeFormat("zh-CN", { month: "long", day: "numeric" })
const minutes = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" })
const seconds = new Intl.DateTimeFormat("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" })

function formatDay(date: Date) {
  const now = new Date()
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1)
  if (date.toDateString() === now.toDateString()) return "今天"
  return date.toDateString() === yesterday.toDateString() ? "昨天" : day.format(date)
}

export function formatTime(value: string) {
  const date = new Date(value)
  return `${formatDay(date)} ${minutes.format(date)}`
}

/** 精确到秒，当天的只显示时间。 */
export function formatSeconds(value: string) {
  const date = new Date(value)
  const name = formatDay(date)
  return (name === "今天" ? "" : name + " ") + seconds.format(date)
}

export function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}
