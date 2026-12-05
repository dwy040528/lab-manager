<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { AxiosInstance } from 'axios'
import type { DictionaryOption } from '../dictionary'
import type { QueryField, QueryValues } from '../query'
import QueryEntitySelect from './QueryEntitySelect.vue'

const props = defineProps<{
  api: AxiosInstance
  fields: QueryField[]
  dictionaries?: Record<string, DictionaryOption[]>
  loading?: boolean
}>()
const emit = defineEmits<{ submit: [values: QueryValues] }>()
const advanced = ref(false)
const draft = ref<QueryValues>({})
const hasAdvanced = computed(() => props.fields.some(field => field.advanced))
const number = (key: string) => typeof draft.value[key] === 'number' ? draft.value[key] as number : undefined

function defaults() {
  draft.value = Object.fromEntries(props.fields.filter(field => field.default !== undefined).map(field => [field.key, field.default]))
}
function localBoundary(value: string, followingDay = false) {
  const [year, month, day] = value.split('-').map(Number)
  return new Date(year!, month! - 1, day! + Number(followingDay)).toISOString()
}
function submit() {
  const values: QueryValues = {}
  for (const field of props.fields) {
    const current = draft.value[field.key]
    if (field.type === 'date-range' && Array.isArray(current) && current.length === 2 && field.endKey) {
      const start = String(current[0])
      const end = String(current[1])
      values[field.key] = field.timestamps ? localBoundary(start) : start
      values[field.endKey] = field.timestamps ? localBoundary(end, true) : end
    } else {
      values[field.key] = Array.isArray(current) ? [...current] : current
      if (field.type === 'number-range' && field.endKey) values[field.endKey] = draft.value[field.endKey]
    }
  }
  if (!values.sort) delete values.order
  emit('submit', values)
}
function reset() {
  defaults()
  submit()
}

watch(() => props.fields, defaults, { immediate: true })
</script>

<template>
  <el-form class="query-panel" label-position="top" @submit.prevent="submit">
    <div class="query-grid">
      <template v-for="field in fields" :key="field.key">
        <el-form-item v-show="!field.advanced || advanced" :label="field.label"
          :class="{ 'query-wide': field.type === 'date-range' || field.type === 'number-range' }">
          <el-input v-if="field.type === 'text'" v-model="draft[field.key]" clearable :maxlength="160" />
          <el-select v-else-if="field.type === 'select'" v-model="draft[field.key]" :clearable="field.default === undefined"
            :multiple="field.multiple" :disabled="field.key === 'order' && !draft.sort" placeholder="不限">
            <el-option v-for="option in field.choices" :key="String(option.value)" :label="option.label" :value="option.value" />
          </el-select>
          <el-select v-else-if="field.type === 'dictionary'" v-model="draft[field.key]" clearable filterable
            multiple collapse-tags :multiple-limit="50" placeholder="不限">
            <el-option v-for="option in dictionaries?.[field.source!] || []" :key="option.value"
              :label="option.enabled ? option.label : option.label + '（已停用）'" :value="option.value" />
          </el-select>
          <QueryEntitySelect v-else-if="field.type === 'entity'" :api="api" :source="field.source!"
            :model-value="(draft[field.key] as number[] | undefined) ?? []" @update:model-value="draft[field.key] = $event" />
          <el-date-picker v-else-if="field.type === 'date-range'" type="daterange" value-format="YYYY-MM-DD"
            range-separator="至" start-placeholder="开始日期" end-placeholder="结束日期" unlink-panels
            :model-value="draft[field.key] as [string, string] | undefined" @update:model-value="draft[field.key] = $event" />
          <div v-else-if="field.type === 'number-range' && field.endKey" class="query-number-range">
            <el-input-number :model-value="number(field.key)" :controls="false" :precision="0"
              :min="field.min" :max="field.max" placeholder="最小值" @update:model-value="draft[field.key] = $event" />
            <span>至</span>
            <el-input-number :model-value="number(field.endKey)" :controls="false" :precision="0"
              :min="field.min" :max="field.max" placeholder="最大值" @update:model-value="draft[field.endKey!] = $event" />
          </div>
          <el-input-number v-else-if="field.type === 'number'" :model-value="number(field.key)" :min="field.min"
            :precision="0" :controls="false" @update:model-value="draft[field.key] = $event" />
        </el-form-item>
      </template>
    </div>
    <div class="query-actions">
      <el-button type="primary" native-type="submit" :loading="loading">查询</el-button>
      <el-button @click="reset">重置</el-button>
      <el-button v-if="hasAdvanced" link type="primary" :aria-expanded="advanced"
        @click="advanced = !advanced">{{ advanced ? '收起高级筛选' : '展开高级筛选' }}</el-button>
    </div>
  </el-form>
</template>

<style scoped>
.query-panel { margin-bottom: 16px; padding-bottom: 16px; border-bottom: 1px solid var(--el-border-color-light); }
.query-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 10px 14px; }
.query-grid :deep(.el-form-item) { margin-bottom: 0; }
.query-grid :deep(.el-select), .query-grid :deep(.el-date-editor), .query-grid :deep(.el-input-number) { width: 100%; }
.query-wide { grid-column: span 2; }
.query-number-range { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr); align-items: center; gap: 8px; width: 100%; }
.query-actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }
.query-actions .el-button { margin-left: 0; }
@media (max-width: 600px) {
  .query-grid { grid-template-columns: minmax(0, 1fr); }
  .query-wide { grid-column: span 1; }
}
</style>
