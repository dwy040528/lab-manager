export interface DictionaryOption {
  value: string
  label: string
  order: number
  enabled: boolean
}

export interface DictionaryType {
  code: string
  name: string
  system: boolean
  description: string
}

export interface DictionaryItem extends DictionaryOption {
  id: number
  note: string
  references: number
}
