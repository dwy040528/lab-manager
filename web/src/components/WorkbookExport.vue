<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import axios, { type AxiosInstance } from 'axios'
import { ElMessage } from 'element-plus'
import { queryParams } from '../query'
import { downloadWorkbook, type WorkbookExportTarget } from '../workbook'

type MemberField = { key: string; label: string; default: boolean }

const props = defineProps<{ api: AxiosInstance; target: WorkbookExportTarget }>()
const emit = defineEmits<{ close: [] }>()
const open = ref(true)
const scope = ref(props.target.ids.length ? 'selected' : 'matched')
const memberExport = computed(() => props.target.kind === 'members')
const memberFields = ref<MemberField[]>([])
const fields = ref<string[]>([])
const projects = ref(false)
const competitionRecords = ref(false)
const loadingFields = ref(memberExport.value)
const fieldsError = ref(false)
const exporting = ref(false)
const canExport = computed(() =>
  (!memberExport.value || (!loadingFields.value && !fieldsError.value && fields.value.length > 0)) &&
  (scope.value !== 'selected' || props.target.ids.length > 0),
)

async function loadFields() {
  loadingFields.value = true
  fieldsError.value = false
  try {
    const { data } = await props.api.get<{ fields: MemberField[] }>('/members/export/fields')
    memberFields.value = data.fields
    fields.value = data.fields.filter(field => field.default).map(field => field.key)
  } catch {
    fieldsError.value = true
  } finally {
    loadingFields.value = false
  }
}

async function exportRows() {
  if (!canExport.value || exporting.value) return
  exporting.value = true
  try {
    const { kind, byMember, ids, filters } = props.target
    const selection = scope.value === 'selected' ? { [byMember ? 'memberIds' : 'ids']: ids } : {}
    const options = memberExport.value ? { fields: fields.value, projects: projects.value, competitionRecords: competitionRecords.value } : {}
    const response = await props.api.post<Blob>('/' + kind + '/export', { ...selection, ...options }, {
      params: scope.value === 'matched' && filters ? queryParams(filters) : undefined,
      responseType: 'blob',
    })
    downloadWorkbook(response.data, kind + '.xlsx')
    open.value = false
  } catch (error) {
    let message = '导出失败'
    if (axios.isAxiosError(error) && error.response?.data instanceof Blob) {
      try {
        message = JSON.parse(await error.response.data.text()).error || message
      } catch { /* Use the default message for non-JSON responses. */ }
    }
    ElMessage.error(message)
  } finally {
    exporting.value = false
  }
}

onMounted(() => {
  if (memberExport.value) void loadFields()
})
</script>

<template>
  <el-dialog v-model="open" :title="target.title" width="min(540px, calc(100vw - 32px))"
    :show-close="!exporting" :close-on-click-modal="!exporting" :close-on-press-escape="!exporting"
    @closed="emit('close')">
    <el-form label-position="top" @submit.prevent="exportRows">
      <el-form-item label="导出范围">
        <el-radio-group v-model="scope">
          <el-radio value="matched">{{ target.byMember ? '全部发展方向' : '当前筛选结果' }}</el-radio>
          <el-radio value="selected" :disabled="!target.ids.length">
            {{ target.byMember ? '已勾选成员的发展方向' : '已勾选' }}（{{ target.ids.length }}{{ target.byMember ? ' 人' : ' 条' }}）
          </el-radio>
        </el-radio-group>
      </el-form-item>
      <el-form-item v-if="memberExport" label="成员字段">
        <el-button v-if="fieldsError" @click="loadFields">加载字段失败，重试</el-button>
        <span v-else-if="loadingFields">正在加载字段…</span>
        <el-checkbox-group v-else v-model="fields" class="export-fields">
          <el-checkbox v-for="field in memberFields" :key="field.key" :value="field.key">{{ field.label }}</el-checkbox>
        </el-checkbox-group>
      </el-form-item>
      <el-form-item v-if="memberExport" label="附加工作表">
        <el-checkbox v-model="projects">关联项目</el-checkbox>
        <el-checkbox v-model="competitionRecords">实际参赛记录</el-checkbox>
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button :disabled="exporting" @click="open = false">取消</el-button>
      <el-button type="primary" :loading="exporting" :disabled="!canExport" @click="exportRows">下载 Excel</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.export-fields { display: flex; flex-wrap: wrap; }
</style>
