<script setup lang="ts">
import { computed, ref } from 'vue'
import type { AxiosInstance } from 'axios'

type Entity = { id: number; name: string; studentNo?: string; staffNo?: string; track?: string; college?: string }
const props = defineProps<{ api: AxiosInstance; source: string; modelValue: number[] }>()
const emit = defineEmits<{ 'update:modelValue': [ids: number[]] }>()
const rows = ref<Entity[]>([])
const known = ref<Record<number, Entity>>({})
const loading = ref(false)
const failed = ref(false)
let sequence = 0

const options = computed(() => {
  const current = new Map(rows.value.map(row => [row.id, row]))
  for (const id of props.modelValue) {
    if (!current.has(id) && known.value[id]) current.set(id, known.value[id]!)
  }
  return [...current.values()]
})

function label(row: Entity) {
  const extra = row.studentNo || row.staffNo || row.track || row.college
  return extra ? row.name + '（' + extra + '）' : row.name
}

function update(ids: number[]) {
  known.value = Object.fromEntries(options.value.filter(row => ids.includes(row.id)).map(row => [row.id, row]))
  emit('update:modelValue', ids)
}

async function lookup(q = '') {
  const request = ++sequence
  loading.value = true
  failed.value = false
  try {
    const response = await props.api.get<{ items: Entity[] }>('/' + props.source, { params: { q, pageSize: 20 } })
    if (request === sequence) rows.value = response.data.items
  } catch {
    if (request === sequence) {
      rows.value = []
      failed.value = true
    }
  } finally {
    if (request === sequence) loading.value = false
  }
}
</script>

<template>
  <el-select :model-value="modelValue" multiple :multiple-limit="50" filterable remote clearable collapse-tags
    placeholder="输入关键词搜索" :loading="loading" :remote-method="lookup"
    :no-data-text="failed ? '搜索失败，请重试' : '没有匹配项'"
    @visible-change="(visible: boolean) => { if (visible && !rows.length && !loading) lookup() }"
    @update:model-value="update">
    <el-option v-for="row in options" :key="row.id" :label="label(row)" :value="row.id" />
  </el-select>
</template>
