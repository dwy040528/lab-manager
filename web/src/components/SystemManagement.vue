<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { AxiosInstance } from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import DictionaryManagement from './DictionaryManagement.vue'
import QueryPanel from './QueryPanel.vue'
import { queryFields, queryParams, type QueryValues } from '../query'
import { formatDateTime } from '../dateTime'
import { showRegistrationCode } from '../registrationCodeDialog'
const props = defineProps<{ api: AxiosInstance }>()
const emit = defineEmits<{ revoked: []; title: [value: string]; dictionary: []; viewIdentity: [kind: string, id: number] }>()
const accounts = ref<any[]>([]), people = ref<any[]>([]), logs = ref<any[]>([])
const title = ref('')
const accountFields = queryFields('accounts')
const peopleFields = queryFields('registration-codes')
const logFields = queryFields('audit')
const accountFilters = ref<QueryValues>({})
const peopleFilters = ref<QueryValues>({ identityType: 'MEMBER' })
const logFilters = ref<QueryValues>({})
const accountPage = ref(1), accountTotal = ref(0)
const peoplePage = ref(1), peopleTotal = ref(0), logPage = ref(1), logTotal = ref(0)
let accountRequest = 0, peopleRequest = 0, logRequest = 0
const handoverId = ref<number>(), previousRole = ref('MEMBER'), bindId = ref<number>()
const eligibleAccounts=ref<any[]>([]), eligibleMembers=ref<any[]>([])
const restoreFile = ref<File>()
async function run(action: () => Promise<void>) {
  try { await action() } catch (e: any) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e.response?.data?.error || '操作失败')
  }
}
async function loadAccounts() {
  const request = ++accountRequest
  const data = (await props.api.get('/system/accounts', { params: queryParams({ ...accountFilters.value, page: accountPage.value }) })).data
  if (request !== accountRequest) return
  accounts.value = data.items
  accountTotal.value = data.total
}
async function loadPeople() {
  const request = ++peopleRequest
  const data = (await props.api.get('/registration-codes', { params: queryParams({ ...peopleFilters.value, page: peoplePage.value }) })).data
  if (request !== peopleRequest) return
  people.value = data.items
  peopleTotal.value = data.total
}
async function loadLogs() {
  await run(async () => {
    const request = ++logRequest
    const data = (await props.api.get('/system/audit', { params: queryParams({ ...logFilters.value, page: logPage.value }) })).data
    if (request !== logRequest) return
    logs.value = data.items
    logTotal.value = data.total
  })
}
function searchAccounts(filters: QueryValues) {
  accountFilters.value = filters
  accountPage.value = 1
  return run(loadAccounts)
}
function searchPeople(filters: QueryValues) {
  peopleFilters.value = { ...filters, identityType: filters.identityType || 'MEMBER' }
  peoplePage.value = 1
  return run(loadPeople)
}
function searchLogs(filters: QueryValues) {
  logFilters.value = filters
  logPage.value = 1
  return loadLogs()
}
async function manage(row: any, action: string) {
  await run(async () => {
    await ElMessageBox.confirm('确认对账号 ' + row.username + ' 执行此操作？', '确认操作')
    const result = await props.api.post('/system/accounts/' + row.id + '/' + action, {})
    if (result.data.temporaryPassword) await ElMessageBox.alert(result.data.temporaryPassword, '临时密码仅显示一次，请安全交给用户')
    await loadAccounts()
  })
}
async function code(row: any, issue: boolean) {
  await run(async () => {
    await ElMessageBox.confirm((issue ? '生成或重新生成' : '撤销') + row.name + ' 的注册码？', '确认操作')
    const url = '/registration-codes/' + peopleFilters.value.identityType + '/' + row.id
    const result = issue ? await props.api.post(url) : await props.api.delete(url)
    if (issue) await showRegistrationCode(result.data.code)
    await loadPeople()
  })
}
async function findEligibleAccounts(q: string) {
  await run(async()=>{eligibleAccounts.value=(await props.api.get('/system/accounts',{params:{eligible:true,name:q}})).data.items})
}
async function findEligibleMembers(q: string) {
  await run(async()=>{eligibleMembers.value=(await props.api.get('/registration-codes',{params:{identityType:'MEMBER',eligible:true,q}})).data.items})
}
async function bind() {
  await run(async () => {
    const {value: password} = await ElMessageBox.prompt('请输入当前密码，确认绑定本人档案', '绑定负责人', {inputType:'password'})
    await props.api.post('/system/handover/bind', {memberId: bindId.value, password})
    emit('revoked')
  })
}
async function handover() {
  await run(async () => {
    const {value: password} = await ElMessageBox.prompt('请输入当前密码，移交后双方需要重新登录', '验证负责人', {inputType:'password'})
    await ElMessageBox.confirm('确认移交负责人权限？', '二次确认')
    await props.api.post('/system/handover', {accountId: handoverId.value, previousRole: previousRole.value, password, confirm:true})
    emit('revoked')
  })
}
async function backup() {
  await run(async () => {
    const response = await props.api.post('/system/backup', {}, {responseType:'blob'})
    const url = URL.createObjectURL(response.data), link = document.createElement('a')
    link.href = url; link.download = 'lab-backup.db'; link.click(); URL.revokeObjectURL(url)
  })
}
async function restore() {
  await run(async () => {
    if (!restoreFile.value) return
    const {value: password} = await ElMessageBox.prompt('恢复会覆盖业务数据并注销所有会话，请输入密码', '恢复备份', {inputType:'password'})
    const data = new FormData(); data.append('file', restoreFile.value); data.append('password', password); data.append('confirm', 'true')
    await props.api.post('/system/restore', data); emit('revoked')
  })
}
onMounted(() => run(async () => {
  await Promise.all([loadAccounts(), loadPeople(), loadLogs()])
  title.value = (await props.api.get('/settings')).data.title
}))
</script>
<template>
<el-tabs>
  <el-tab-pane label="账号管理">
    <QueryPanel :api="api" :fields="accountFields" @submit="searchAccounts" />
    <el-table :data="accounts" empty-text="没有符合条件的账号">
      <el-table-column prop="id" label="ID" width="60"/><el-table-column prop="username" label="用户名"/><el-table-column prop="realName" label="姓名"/><el-table-column label="身份"><template #default="{row}">{{row.identityType === 'MEMBER' ? '成员' : row.identityType === 'TEACHER' ? '教师' : '未绑定'}}</template></el-table-column><el-table-column prop="identityNumber" label="学号或工号"/><el-table-column label="角色"><template #default="{row}">{{({ADMIN:'负责人',AGENT:'代理',TEACHER:'教师',MEMBER:'普通成员'} as Record<string,string>)[row.role] || row.role}}</template></el-table-column><el-table-column label="状态"><template #default="{row}">{{row.enabled ? '启用' : '停用'}}</template></el-table-column><el-table-column prop="createdAt" label="注册时间" min-width="165">
        <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
      </el-table-column>
      <el-table-column prop="lastLoginAt" label="最近登录" min-width="165">
        <template #default="{ row }">{{ formatDateTime(row.lastLoginAt) }}</template>
      </el-table-column>
      <el-table-column label="操作" min-width="260"><template #default="{row}"><el-button v-if="row.identityId" link @click="emit('viewIdentity',row.identityType,row.identityId)">查看档案</el-button><el-button v-if="row.role!=='ADMIN'" link @click="manage(row,row.enabled?'disable':'enable')">{{row.enabled?'停用':'启用'}}</el-button><el-button v-if="row.role==='MEMBER'" link @click="manage(row,'promote')">提升代理</el-button><el-button v-if="row.role==='AGENT' && row.identityId" link @click="manage(row,'demote')">撤销代理</el-button><el-button link @click="manage(row,'reset-password')">重置密码</el-button><el-button link @click="manage(row,'revoke-sessions')">强制注销</el-button></template></el-table-column>
    </el-table>
    <el-pagination :current-page="accountPage" :total="accountTotal" :page-size="20" layout="prev, pager, next" @update:current-page="(value: number) => { accountPage = value; run(loadAccounts) }"/>
  </el-tab-pane>
  <el-tab-pane label="注册码">
    <QueryPanel :api="api" :fields="peopleFields" @submit="searchPeople" />
    <el-table :data="people" empty-text="没有符合条件的人员"><el-table-column prop="name" label="姓名"/><el-table-column prop="number" label="编号"/><el-table-column prop="expiresAt" label="注册码有效期" min-width="165">
      <template #default="{ row }">{{ formatDateTime(row.expiresAt) }}</template>
    </el-table-column><el-table-column label="操作"><template #default="{row}"><el-button v-if="!row.accountId && !row.inactive" link @click="code(row,true)">生成</el-button><el-button v-if="row.codeId" link @click="code(row,false)">撤销</el-button></template></el-table-column></el-table>
    <el-pagination :current-page="peoplePage" :total="peopleTotal" :page-size="20" layout="prev, pager, next" @update:current-page="(value: number) => { peoplePage = value; run(loadPeople) }"/>
  </el-tab-pane>
  <el-tab-pane label="负责人移交">
    <p>首次移交前，请选择本人未绑定的成员档案并验证密码。</p><el-select v-model="bindId" filterable remote :remote-method="findEligibleMembers" @focus="findEligibleMembers('')" placeholder="搜索成员"><el-option v-for="person in eligibleMembers" :key="person.id" :value="person.id" :label="person.name+' · '+person.number"/></el-select><el-button @click="bind">绑定本人档案</el-button>
    <el-divider/><p>选择接收人和原负责人移交后的角色。</p><el-select v-model="handoverId" filterable remote :remote-method="findEligibleAccounts" @focus="findEligibleAccounts('')" placeholder="搜索接收人"><el-option v-for="account in eligibleAccounts" :key="account.id" :value="account.id" :label="account.realName+' · '+account.username"/></el-select><el-select v-model="previousRole" style="width:130px"><el-option label="成员" value="MEMBER"/><el-option label="代理" value="AGENT"/></el-select><el-button type="danger" @click="handover">移交权限</el-button>
  </el-tab-pane>
  <el-tab-pane label="数据字典" lazy><DictionaryManagement :api="api" @changed="emit('dictionary')" /></el-tab-pane>
  <el-tab-pane label="操作日志">
    <QueryPanel :api="api" :fields="logFields" @submit="searchLogs" /><el-table :data="logs" empty-text="没有符合条件的日志"><el-table-column type="expand"><template #default="{row}"><dl style="padding:0 16px;overflow-wrap:anywhere"><dt>修改前</dt><dd>{{row.before || '—'}}</dd><dt>修改后</dt><dd>{{row.after || '—'}}</dd></dl></template></el-table-column><el-table-column prop="createdAt" label="时间" min-width="165">
    <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
  </el-table-column><el-table-column prop="actor" label="操作人"/><el-table-column prop="module" label="模块"/><el-table-column prop="action" label="操作"/><el-table-column prop="objectId" label="对象 ID"/><el-table-column prop="result" label="结果"/></el-table><el-pagination :current-page="logPage" :total="logTotal" :page-size="20" layout="prev, pager, next" @update:current-page="(value: number) => { logPage = value; loadLogs() }"/></el-tab-pane>
  <el-tab-pane label="系统设置"><el-input v-model="title" style="width:250px"/><el-button @click="run(async()=>{await api.put('/system/settings',{title});emit('title',title)})">保存</el-button></el-tab-pane>
  <el-tab-pane label="备份恢复"><el-button @click="backup">下载备份</el-button><input type="file" accept=".db" @change="restoreFile=($event.target as HTMLInputElement).files?.[0]"/><el-button :disabled="!restoreFile" @click="restore">恢复</el-button></el-tab-pane>
</el-tabs>
</template>
