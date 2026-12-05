export type WorkbookExportTarget = {
  kind: string
  title: string
  ids: number[]
  byMember: boolean
  filters?: { q: string; field: string; labTeacher: string }
}

export function downloadWorkbook(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 0)
}
