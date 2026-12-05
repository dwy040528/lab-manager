<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import type { AxiosInstance } from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { DictionaryItem, DictionaryType } from '../dictionary'
import QueryPanel from './QueryPanel.vue'
import { queryFields, queryParams, type QueryValues } from '../query'

const props = defineProps<{ api: AxiosInstance }>()
const emit = defineEmits<{ changed: [] }>()
const types = ref<DictionaryType[]>([])
const code = ref('')
const selected = computed(() => types.value.find(type => type.code === code.value))
const items = ref<DictionaryItem[]>([])
const fields = queryFields('dictionary')
const filters = ref<QueryValues>({})
const page = ref(1)
const total = ref(0)
const loading = ref(false)
const busy = ref(false)
const loadError = ref('')
let itemRequest = 0

const editorOpen = ref(false)
const editing = ref<DictionaryItem>()
const draft = ref({ label: '', value: '', order: 0, note: '' })
const valueLocked = computed(() => !!selected.value?.system || !!editing.value?.references)

function itemsURL(type = code.value) {
  return '/system/dictionary/' + encodeURIComponent(type) + '/items'
}

function errorMessage(error: unknown, fallback: string) {
  return (error as { response?: { data?: { error?: string } } })?.response?.data?.error || fallback
}

async function loadTypes() {
  loading.value = true
  loadError.value = ''
  try {
    types.value = (await props.api.get<DictionaryType[]>('/system/dictionary/types')).data
    const first = types.value[0]
    if (first) await selectType(first.code)
  } catch (error) {
    loadError.value = errorMessage(error, '加载字典类型失败')
  } finally {
    loading.value = false
  }
}

async function selectType(type: string) {
  const request = ++itemRequest
  if (code.value !== type) {
    items.value = []
    filters.value = {}
    page.value = 1
    total.value = 0
  }
  code.value = type
  loading.value = true
  loadError.value = ''
  try {
    const { data } = await props.api.get<{ items: DictionaryItem[]; total: number }>(itemsURL(type), {
      params: queryParams({ ...filters.value, page: page.value }),
    })
    if (request !== itemRequest) return
    items.value = data.items
    total.value = data.total
    if (page.value > Math.max(1, Math.ceil(total.value / 20))) {
      page.value = Math.max(1, Math.ceil(total.value / 20))
      await selectType(type)
    }
  } catch (error) {
    if (request === itemRequest) loadError.value = errorMessage(error, '加载字典项失败')
  } finally {
    if (request === itemRequest) loading.value = false
  }
}

function search(values: QueryValues) {
  filters.value = values
  page.value = 1
  return selectType(code.value)
}
async function openEditor(item?: DictionaryItem) {
  editing.value = item
  let order = 0
  if (!item) {
    const type = code.value
    busy.value = true
    try {
      const { data } = await props.api.get<{ items: DictionaryItem[] }>(itemsURL(type), {
        params: queryParams({ page: 1, pageSize: 1, sort: 'order', order: 'desc' }),
      })
      const last = data.items[0]
      if (last) order = Math.min(last.order + 1, 1000)
    } catch (error) {
      ElMessage.error(errorMessage(error, '加载排序权重失败'))
      return
    } finally {
      busy.value = false
    }
  }
  draft.value = item
    ? { label: item.label, value: item.value, order: item.order, note: item.note }
    : { label: '', value: '', order, note: '' }
  editorOpen.value = true
}

async function mutate(operation: () => Promise<unknown>, success: string, closeEditor = false) {
  if (busy.value) return
  busy.value = true
  try {
    await operation()
    if (closeEditor) editorOpen.value = false
    emit('changed')
    ElMessage.success(success)
    await selectType(code.value)
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') {
      ElMessage.error(errorMessage(error, '字典维护失败'))
      if ((error as { response?: { status?: number } })?.response?.status === 409) {
        await selectType(code.value)
        if (editing.value) editing.value = items.value.find(item => item.id === editing.value?.id) || editing.value
      }
    }
  } finally {
    busy.value = false
  }
}

async function save() {
  if (!draft.value.label.trim() || (!valueLocked.value && !draft.value.value.trim()) || !Number.isInteger(draft.value.order)) {
    ElMessage.warning('请填写显示名称、字典值和排序权重')
    return
  }
  const id = editing.value?.id
  await mutate(
    () => id ? props.api.put(itemsURL() + '/' + id, draft.value) : props.api.post(itemsURL(), draft.value),
    '字典项已保存',
    true,
  )
}

async function changeStatus(item: DictionaryItem) {
  await mutate(async () => {
    if (item.enabled) {
      await ElMessageBox.confirm(
        `停用「${item.label}」后，新记录将无法选择此项，已有引用仍可显示。`,
        '停用字典项',
        { type: 'warning' },
      )
    }
    await props.api.patch(itemsURL() + '/' + item.id + '/status', { enabled: !item.enabled })
  }, item.enabled ? '字典项已停用' : '字典项已启用')
}

async function remove(item: DictionaryItem) {
  await mutate(async () => {
    await ElMessageBox.confirm(`确定删除「${item.label}」？`, '删除字典项', { type: 'warning' })
    await props.api.delete(itemsURL() + '/' + item.id)
  }, '字典项已删除')
}

onMounted(loadTypes)
</script>

<template>
  <div class="dictionary-layout">
    <nav class="dictionary-types" aria-label="字典类型">
      <el-menu v-if="types.length" :default-active="code" @select="selectType">
        <el-menu-item v-for="type in types" :key="type.code" :index="type.code" :disabled="busy">
          <span class="dictionary-type">
            <strong>{{ type.name }}</strong>
            <code>{{ type.code }}</code>
          </span>
        </el-menu-item>
      </el-menu>
    </nav>
    <section v-loading="loading" class="dictionary-content" aria-label="字典项">
      <div v-if="selected" class="dictionary-heading">
        <div>
          <h3>{{ selected.name }}</h3>
          <p>{{ selected.description }}</p>
        </div>
        <el-tag v-if="selected.system" type="info" effect="plain">系统内置</el-tag>
        <el-button v-else type="primary" :disabled="loading || busy || !!loadError" @click="openEditor()">新增字典项</el-button>
      </div>
      <QueryPanel v-if="selected" :key="selected.code" :api="api" :fields="fields" :loading="loading" @submit="search" />
      <div v-if="loadError" class="dictionary-error">
        <el-alert :title="loadError" type="error" :closable="false" show-icon />
        <el-button :disabled="busy" @click="selected ? selectType(code) : loadTypes()">重试</el-button>
      </div>
      <el-table v-else-if="selected" :data="items" row-key="id" empty-text="没有符合条件的字典项">
        <el-table-column prop="label" label="显示名称" min-width="110" show-overflow-tooltip />
        <el-table-column prop="value" label="字典值" min-width="110" show-overflow-tooltip />
        <el-table-column prop="order" label="排序权重" width="92" align="right" />
        <el-table-column label="启用状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" effect="plain">{{ row.enabled ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="note" label="备注" min-width="95" show-overflow-tooltip>
          <template #default="{ row }">{{ row.note || '—' }}</template>
        </el-table-column>
        <el-table-column label="操作" :width="selected.system ? 76 : 157" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" :disabled="busy" @click="openEditor(row)">编辑</el-button>
            <template v-if="!selected?.system">
              <el-button link :disabled="busy" @click="changeStatus(row)">{{ row.enabled ? '停用' : '启用' }}</el-button>
              <el-tooltip v-if="row.references" :content="`已被 ${row.references} 条业务记录引用`">
                <span class="disabled-delete" tabindex="0" :aria-label="`删除不可用，已被 ${row.references} 条业务记录引用`">
                  <el-button link type="danger" disabled>删除</el-button>
                </span>
              </el-tooltip>
              <el-button v-else link type="danger" :disabled="busy" @click="remove(row)">删除</el-button>
            </template>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination v-if="selected && !loadError" :current-page="page" :total="total" :page-size="20"
        layout="total, prev, pager, next" @update:current-page="(value: number) => { page = value; selectType(code) }" />
    </section>

    <el-dialog v-model="editorOpen" :title="editing ? '编辑字典项' : '新增字典项'" append-to-body
      width="min(460px, calc(100vw - 32px))" :close-on-click-modal="!busy" :close-on-press-escape="!busy" :show-close="!busy">
      <el-form label-position="top" @submit.prevent="save">
        <el-form-item label="显示名称" required>
          <el-input v-model="draft.label" maxlength="40" />
        </el-form-item>
        <el-form-item label="字典值" required>
          <el-input v-model="draft.value" :maxlength="valueLocked ? undefined : 64" :disabled="valueLocked" />
          <small v-if="valueLocked">{{ selected?.system ? '业务代码固定此值。' : '此值已被业务记录引用。' }}</small>
        </el-form-item>
        <el-form-item label="排序权重" required>
          <el-input-number v-model="draft.order" :min="0" :max="1000" :precision="0" />
          <small class="order-hint">数值越小越靠前。</small>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="draft.note" type="textarea" :rows="3" maxlength="500" show-word-limit />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button :disabled="busy" @click="editorOpen = false">取消</el-button>
        <el-button type="primary" :loading="busy" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.dictionary-layout { display: grid; grid-template-columns: 200px minmax(0, 1fr); gap: 20px; }
.dictionary-types .el-menu { border: 1px solid var(--el-border-color-light); border-radius: 6px; }
.dictionary-types .el-menu-item { height: auto; min-height: 54px; line-height: 1.3; padding-block: 8px; }
.dictionary-types .el-menu-item.is-active { background: var(--el-color-primary-light-9); }
.dictionary-type { display: grid; gap: 3px; min-width: 0; }
.dictionary-type code { color: var(--el-text-color-secondary); font-size: 11px; white-space: normal; overflow-wrap: anywhere; }
.dictionary-content { min-height: 140px; }
.dictionary-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; margin-bottom: 12px; }
.dictionary-heading h3 { margin: 0 0 4px; }
.dictionary-heading p { margin: 0; color: var(--el-text-color-secondary); }
.dictionary-error { display: flex; align-items: center; gap: 8px; }
.disabled-delete { display: inline-flex; margin-left: 12px; }
.order-hint { margin-left: 10px; }
@media (max-width: 720px) {
  .dictionary-layout { grid-template-columns: minmax(0, 1fr); gap: 16px; }
  .dictionary-types { overflow-x: auto; }
  .dictionary-types .el-menu { display: flex; width: max-content; min-width: 100%; }
  .dictionary-types .el-menu-item { padding-inline: 12px; }
}
</style>
