import type { APIBackupRecord, APIBackupSchedule } from "@/api/client"

/** Configuration alone says nothing about a completed external copy. */
export function confirmedExternalCopy(record: APIBackupRecord): boolean {
  const at = record.offsite_uploaded_at
  return record.state === "verified" && record.offsite_state === "uploaded" && Boolean(at && /^\d{4}-\d{2}-\d{2}T/.test(at) && Number.isFinite(Date.parse(at)))
}

/** A verified backup can be downloaded only when a file exists locally or in a confirmed off-site copy. */
export function backupDownloadable(record: APIBackupRecord): boolean {
  return record.state === "verified" && Boolean(record.filename) && (!record.local_file_deleted || confirmedExternalCopy(record))
}

export function latestExternalCopy(records: APIBackupRecord[]): string | undefined {
  return records.filter(confirmedExternalCopy).map((record) => record.offsite_uploaded_at!).sort((a, b) => Date.parse(b) - Date.parse(a))[0]
}

export function externalCopyState(record: APIBackupRecord, configured: boolean): "confirmed" | "failed" | "pending" | "unknown" | "not_configured" {
  if (confirmedExternalCopy(record)) return "confirmed"
  if (record.offsite_state === "failed") return "failed"
  if (record.offsite_state === "uploaded") return "unknown"
  return configured ? "pending" : "not_configured"
}

/** A restore test only says something about a backup that still exists somewhere. */
export function latestRestoreTest(records: APIBackupRecord[]): string | undefined {
  return records.filter((record) => record.state === "verified" && (!record.local_file_deleted || confirmedExternalCopy(record))).map((record) => record.completed_at ?? record.created_at).sort().at(-1)
}

/** The daily backup is late when the newest one is older than this (the same limit as the owner notice). */
const backupMaxAgeHours = 26

export function backupTooOld(record: APIBackupRecord, now = Date.now()): boolean {
  return now - Date.parse(record.completed_at ?? record.created_at) > backupMaxAgeHours * 3_600_000
}

// backupScheduleText says when automatic backups run and how many are kept.
// The hour is stored in UTC and shown in the browser's own time.
export function backupScheduleText(schedule?: APIBackupSchedule): string {
  if (!schedule?.enabled) return "Automatiske backups er slået fra. Tag en backup med knappen, når du vil have en."
  const at = new Date()
  at.setUTCHours(schedule.hour_utc, 0, 0, 0)
  const hour = at.toLocaleTimeString("da-DK", { hour: "2-digit", minute: "2-digit" })
  const weeks = schedule.keep_weekly > 0 ? ` og én fra hver af de ${schedule.keep_weekly} uger før` : ""
  return `Media Manager tager selv en backup hver dag omkring kl. ${hour}. De ${schedule.keep_daily} nyeste automatiske backups gemmes${weeks}; ældre automatiske backups slettes. Backups, du selv tager, slettes aldrig.`
}
