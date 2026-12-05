<script setup lang="ts">
import { ref } from 'vue'
import type { AxiosInstance } from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { formatDateTime } from '../dateTime'
import { showRegistrationCode } from '../registrationCodeDialog'
import QueryPanel from './QueryPanel.vue'
import { queryFields, queryParams, type QueryValues } from '../query'
const props = defineProps<{api: AxiosInstance}>()
const people = ref<any[]>([]), page = ref(1), total = ref(0)
const fields = queryFields('registration-codes', 'AGENT')
const filters = ref<QueryValues>({})
const loading = ref(false)
let sequence = 0

async function load() {
  const request = ++sequence
  loading.value = true
  try {
    const { data } = await props.api.get('/registration-codes', {
      params: queryParams({ ...filters.value, identityType: 'MEMBER', page: page.value }),
    })
    if (request !== sequence) return
    people.value = data.items
    total.value = data.total
  } catch (e: any) {
    if (request === sequence) ElMessage.error(e.response?.data?.error || '查询失败')
  } finally {
    if (request === sequence) loading.value = false
  }
}
function search(values: QueryValues) {
  filters.value = values
  page.value = 1
  return load()
}
async function change(person:any, issue:boolean) {
  try {
    await ElMessageBox.confirm((issue?'生成':'撤销') + person.name + '的注册码？','确认操作')
    const path = '/registration-codes/MEMBER/' + person.id
    const response = issue ? await props.api.post(path) : await props.api.delete(path)
    if(issue) await showRegistrationCode(response.data.code)
    await load()
  } catch(e:any) { if(e !== 'cancel' && e !== 'close') ElMessage.error(e.response?.data?.error || '操作失败') }
}
load()
</script>
<template>
  <QueryPanel :api="api" :fields="fields" :loading="loading" @submit="search" />
  <el-table :data="people" empty-text="没有符合条件的人员">
    <el-table-column prop="name" label="姓名"/><el-table-column prop="number" label="学号"/>
    <el-table-column prop="expiresAt" label="有效期" min-width="165">
      <template #default="{ row }">{{ formatDateTime(row.expiresAt) }}</template>
    </el-table-column>
    <el-table-column label="操作"><template #default="{row}"><el-button link @click="change(row,true)">生成或重发</el-button><el-button v-if="row.codeId" link @click="change(row,false)">撤销</el-button></template></el-table-column>
  </el-table>
  <el-pagination :current-page="page" :total="total" :page-size="20" layout="prev, pager, next" @update:current-page="(value: number) => { page = value; load() }"/>
</template>
