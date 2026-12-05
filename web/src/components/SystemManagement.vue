<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { AxiosInstance } from 'axios'
import { ElMessage, ElMessageBox } from 'element-plus'
import DictionaryManagement from './DictionaryManagement.vue'
import { formatDateTime } from '../dateTime'
const props = defineProps<{ api: AxiosInstance }>()
const emit = defineEmits<{ revoked: []; title: [value: string]; dictionary: []; viewIdentity: [kind: string, id: number] }>()
const accounts = ref<any[]>([]), people = ref<any[]>([]), logs = ref<any[]>([])
const identityType = ref('MEMBER'), search = ref(''), accountSearch = ref(''), title = ref('')
const accountName=ref(''), accountIdentity=ref(''), accountRole=ref(''), accountStatus=ref(''), accountPage=ref(1), accountTotal=ref(0)
const peoplePage=ref(1), peopleTotal=ref(0), logPage=ref(1), logTotal=ref(0)
const handoverId = ref<number>(), previousRole = ref('MEMBER'), bindId = ref<number>()
const eligibleAccounts=ref<any[]>([]), eligibleMembers=ref<any[]>([])
const restoreFile = ref<File>()
async function run(action: () => Promise<void>) {
  try { await action() } catch (e: any) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error(e.response?.data?.error || '操作失败')
  }
}
async function loadAccounts() {
  const data = (await props.api.get('/system/accounts', {params: {username: accountSearch.value, name: accountName.value, identityType: accountIdentity.value, role: accountRole.value, status: accountStatus.value, page: accountPage.value}})).data
  accounts.value = data.items; accountTotal.value = data.total
}
async function loadPeople() {
  const data = (await props.api.get('/registration-codes', {params: {identityType: identityType.value, q: search.value, page:peoplePage.value}})).data
  people.value=data.items;peopleTotal.value=data.total
}
async function loadLogs(){await run(async()=>{const data=(await props.api.get('/system/audit',{params:{page:logPage.value}})).data;logs.value=data.items;logTotal.value=data.total})}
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
    const url = '/registration-codes/' + identityType.value + '/' + row.id
    const result = issue ? await props.api.post(url) : await props.api.delete(url)
    if (issue) await ElMessageBox.alert(result.data.code, '注册码仅显示一次，有效期 24 小时')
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
  await loadAccounts(); await loadPeople()
  title.value = (await props.api.get('/settings')).data.title
}))
</script>
<template>
<el-tabs>
  <el-tab-pane label="账号管理">
    <el-input v-model="accountSearch" placeholder="用户名" style="width:140px" @keyup.enter="accountPage=1;loadAccounts()"/>
    <el-input v-model="accountName" placeholder="姓名" style="width:140px" @keyup.enter="accountPage=1;loadAccounts()"/>
    <el-select v-model="accountIdentity" clearable placeholder="身份" style="width:110px"><el-option label="成员" value="MEMBER"/><el-option label="教师" value="TEACHER"/></el-select>
    <el-select v-model="accountRole" clearable placeholder="角色" style="width:110px"><el-option label="负责人" value="ADMIN"/><el-option label="代理" value="AGENT"/><el-option label="教师" value="TEACHER"/><el-option label="成员" value="MEMBER"/></el-select>
    <el-select v-model="accountStatus" clearable placeholder="状态" style="width:110px"><el-option label="启用" value="ACTIVE"/><el-option label="停用" value="DISABLED"/></el-select>
    <el-button @click="accountPage=1;loadAccounts()">查询</el-button>
    <el-table :data="accounts">
      <el-table-column prop="id" label="ID" width="60"/><el-table-column prop="username" label="用户名"/><el-table-column prop="realName" label="姓名"/><el-table-column label="身份"><template #default="{row}">{{row.identityType === 'MEMBER' ? '成员' : row.identityType === 'TEACHER' ? '教师' : '未绑定'}}</template></el-table-column><el-table-column prop="identityNumber" label="学号或工号"/><el-table-column label="角色"><template #default="{row}">{{({ADMIN:'负责人',AGENT:'代理',TEACHER:'教师',MEMBER:'普通成员'} as Record<string,string>)[row.role] || row.role}}</template></el-table-column><el-table-column label="状态"><template #default="{row}">{{row.enabled ? '启用' : '停用'}}</template></el-table-column><el-table-column prop="createdAt" label="注册时间" min-width="165">
        <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
      </el-table-column>
      <el-table-column prop="lastLoginAt" label="最近登录" min-width="165">
        <template #default="{ row }">{{ formatDateTime(row.lastLoginAt) }}</template>
      </el-table-column>
      <el-table-column label="操作" min-width="260"><template #default="{row}"><el-button v-if="row.identityId" link @click="emit('viewIdentity',row.identityType,row.identityId)">查看档案</el-button><el-button v-if="row.role!=='ADMIN'" link @click="manage(row,row.enabled?'disable':'enable')">{{row.enabled?'停用':'启用'}}</el-button><el-button v-if="row.role==='MEMBER'" link @click="manage(row,'promote')">提升代理</el-button><el-button v-if="row.role==='AGENT' && row.identityId" link @click="manage(row,'demote')">撤销代理</el-button><el-button link @click="manage(row,'reset-password')">重置密码</el-button><el-button link @click="manage(row,'revoke-sessions')">强制注销</el-button></template></el-table-column>
    </el-table>
    <el-pagination v-model:current-page="accountPage" :total="accountTotal" :page-size="20" layout="prev, pager, next" @current-change="loadAccounts"/>
  </el-tab-pane>
  <el-tab-pane label="注册码">
    <el-select v-model="identityType" style="width:140px" @change="peoplePage=1;loadPeople()"><el-option label="成员" value="MEMBER"/><el-option label="教师" value="TEACHER"/></el-select><el-input v-model="search" style="width:180px" placeholder="姓名或编号"/><el-button @click="peoplePage=1;loadPeople()">查询</el-button>
    <el-table :data="people"><el-table-column prop="name" label="姓名"/><el-table-column prop="number" label="编号"/><el-table-column prop="expiresAt" label="注册码有效期" min-width="165">
      <template #default="{ row }">{{ formatDateTime(row.expiresAt) }}</template>
    </el-table-column><el-table-column label="操作"><template #default="{row}"><el-button v-if="!row.accountId && !row.inactive" link @click="code(row,true)">生成</el-button><el-button v-if="row.codeId" link @click="code(row,false)">撤销</el-button></template></el-table-column></el-table>
    <el-pagination v-model:current-page="peoplePage" :total="peopleTotal" :page-size="20" layout="prev, pager, next" @current-change="loadPeople"/>
  </el-tab-pane>
  <el-tab-pane label="负责人移交">
    <p>首次移交前，请选择本人未绑定的成员档案并验证密码。</p><el-select v-model="bindId" filterable remote :remote-method="findEligibleMembers" @focus="findEligibleMembers('')" placeholder="搜索成员"><el-option v-for="person in eligibleMembers" :key="person.id" :value="person.id" :label="person.name+' · '+person.number"/></el-select><el-button @click="bind">绑定本人档案</el-button>
    <el-divider/><p>选择接收人和原负责人移交后的角色。</p><el-select v-model="handoverId" filterable remote :remote-method="findEligibleAccounts" @focus="findEligibleAccounts('')" placeholder="搜索接收人"><el-option v-for="account in eligibleAccounts" :key="account.id" :value="account.id" :label="account.realName+' · '+account.username"/></el-select><el-select v-model="previousRole" style="width:130px"><el-option label="成员" value="MEMBER"/><el-option label="代理" value="AGENT"/></el-select><el-button type="danger" @click="handover">移交权限</el-button>
  </el-tab-pane>
  <el-tab-pane label="数据字典" lazy><DictionaryManagement :api="api" @changed="emit('dictionary')" /></el-tab-pane>
  <el-tab-pane label="操作日志"><el-button @click="loadLogs">刷新</el-button><el-table :data="logs"><el-table-column type="expand"><template #default="{row}"><dl style="padding:0 16px;overflow-wrap:anywhere"><dt>修改前</dt><dd>{{row.before || '—'}}</dd><dt>修改后</dt><dd>{{row.after || '—'}}</dd></dl></template></el-table-column><el-table-column prop="createdAt" label="时间" min-width="165">
    <template #default="{ row }">{{ formatDateTime(row.createdAt) }}</template>
  </el-table-column><el-table-column prop="actor" label="操作人"/><el-table-column prop="module" label="模块"/><el-table-column prop="action" label="操作"/><el-table-column prop="objectId" label="对象 ID"/><el-table-column prop="result" label="结果"/></el-table><el-pagination v-model:current-page="logPage" :total="logTotal" :page-size="20" layout="prev, pager, next" @current-change="loadLogs"/></el-tab-pane>
  <el-tab-pane label="系统设置"><el-input v-model="title" style="width:250px"/><el-button @click="run(async()=>{await api.put('/system/settings',{title});emit('title',title)})">保存</el-button></el-tab-pane>
  <el-tab-pane label="备份恢复"><el-button @click="backup">下载备份</el-button><input type="file" accept=".db" @change="restoreFile=($event.target as HTMLInputElement).files?.[0]"/><el-button :disabled="!restoreFile" @click="restore">恢复</el-button></el-tab-pane>
</el-tabs>
</template>
