<script setup lang="ts">
import { ref } from 'vue'
import type { AxiosInstance } from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import { formatDateTime } from '../dateTime'
const props = defineProps<{api: AxiosInstance}>()
const people = ref<any[]>([]), q = ref(''), page = ref(1), total = ref(0)
async function load() {
  try { const data = (await props.api.get('/registration-codes',{params:{identityType:'MEMBER',q:q.value,page:page.value}})).data; people.value = data.items; total.value = data.total }
  catch(e:any) { ElMessage.error(e.response?.data?.error || '查询失败') }
}
async function change(person:any, issue:boolean) {
  try {
    await ElMessageBox.confirm((issue?'生成':'撤销') + person.name + '的注册码？','确认操作')
    const path = '/registration-codes/MEMBER/' + person.id
    const response = issue ? await props.api.post(path) : await props.api.delete(path)
    if(issue) await ElMessageBox.alert(response.data.code,'注册码仅显示一次，有效期 24 小时')
    await load()
  } catch(e:any) { if(e !== 'cancel' && e !== 'close') ElMessage.error(e.response?.data?.error || '操作失败') }
}
load()
</script>
<template>
  <el-input v-model="q" placeholder="姓名或学号" style="width:200px" @keyup.enter="load"/>
  <el-button @click="page=1;load()">查询</el-button>
  <el-table :data="people">
    <el-table-column prop="name" label="姓名"/><el-table-column prop="number" label="学号"/>
    <el-table-column prop="expiresAt" label="有效期" min-width="165">
      <template #default="{ row }">{{ formatDateTime(row.expiresAt) }}</template>
    </el-table-column>
    <el-table-column label="操作"><template #default="{row}"><el-button link @click="change(row,true)">生成或重发</el-button><el-button v-if="row.codeId" link @click="change(row,false)">撤销</el-button></template></el-table-column>
  </el-table>
  <el-pagination v-model:current-page="page" :total="total" :page-size="20" layout="prev, pager, next" @current-change="load"/>
</template>
