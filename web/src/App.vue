<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox, type TableInstance } from 'element-plus'
import axios from 'axios'
import { useRoute, useRouter } from 'vue-router'
import { modules, type Field } from './modules'
import type { DictionaryOption } from './dictionary'
import Dashboard from './components/Dashboard.vue'
import SystemManagement from './components/SystemManagement.vue'
import WorkbookExport from './components/WorkbookExport.vue'
import QueryPanel from './components/QueryPanel.vue'
import { queryFields, queryParams, type QueryValues } from './query'
import { downloadWorkbook, type WorkbookExportTarget } from './workbook'
import RegistrationCodes from './components/RegistrationCodes.vue'
const api=axios.create({baseURL:'/api'})
const route=useRoute(), router=useRouter()
const active=ref('dashboard'), logged=ref(false), loginOpen=ref(false), dialog=ref(false), detailOpen=ref(false), busy=ref(false), listLoading=ref(false)
let loadSequence=0, detailSequence=0, sessionSequence=0
const sessionReady=ref(false)
const credentials=ref({username:'',password:''}), rows=ref<any[]>([]), total=ref(0), page=ref(1), form=ref<any>({}), selected=ref<any>({}), stats=ref<any>({})
const options=ref<Record<string,any[]>>({members:[],projects:[],competitions:[]})
const importOpen=ref(false), importFile=ref<File|null>(null), importMode=ref('create'), importResult=ref<any>(null)
const related=ref<Record<string,any[]>>({})
const formKind=ref('')
const planMemberLocked = ref(false)
const importKind=ref('')
const exportTarget = ref<WorkbookExportTarget>()
const exportSelection = ref<number[]>([])
const exportTable = ref<TableInstance>()
const appliedQuery = ref<QueryValues>({})
const activeQueryFields = computed(() => queryFields(active.value, role.value))
const formModule=computed(()=>modules.find(m=>m.key===formKind.value))
const navModules=computed(()=>modules.filter(m=>can(m.key,'read')))
function objectName(title=''){return title === '成员发展方向' ? '发展方向' : title.replace(/(管理|库)$/,'')}
const current=computed(()=>modules.find(m=>m.key===active.value))
async function load(){const sequence=++loadSequence,kind=active.value;if(kind==='teachers'&&!logged.value){if(sessionReady.value)active.value='dashboard';return};if(kind==='dashboard'){try{const data=(await api.get('/dashboard')).data;if(sequence===loadSequence&&logged.value)stats.value=data}catch{if(sequence===loadSequence)ElMessage.error('加载数据失败')}return};listLoading.value=true;try{const r=await api.get('/'+kind,{params:queryParams({...appliedQuery.value,page:page.value})});if(sequence!==loadSequence||kind!==active.value)return;rows.value=r.data.items||[];total.value=r.data.total}catch(e:any){if(sequence===loadSequence)ElMessage.error(e.response?.data?.error||'加载数据失败')}finally{if(sequence===loadSequence)listLoading.value=false}}
async function loadOptions(source:string,keyword=''){const sequence=loadSequence;try{const r=await api.get('/'+source,{params:{q:keyword,pageSize:20,memberFirst:formKind.value==='development-plans'&&source==='projects'?form.value.memberId:undefined}});if(sequence!==loadSequence||!logged.value)return;const selectedIds=new Set<number>();for(const f of formModule.value?.fields||[]){if(f.source!==source)continue;const v=form.value[f.key];for(const id of Array.isArray(v)?v:[v])if(id)selectedIds.add(id)};const retained=options.value[source]!.filter(x=>selectedIds.has(x.id));const fetched=r.data.items as any[]
const items=[...fetched,...retained.filter(x=>!fetched.some(y=>y.id===x.id))]
options.value[source]=source==='teachers'?items.sort((a,b)=>Number(Boolean(b.labTeacher))-Number(Boolean(a.labTeacher))||b.id-a.id):items}catch{ElMessage.error('加载选项失败')}}
function label(key:string,item:any){return key==='members'?(item.studentNo ? `${item.name}（${item.studentNo}）` : item.name):key==='competitions'?`${item.name}（${item.track||'无赛道'}）`:key==='teachers'&&item.college?`${item.name}（${item.college}）`:item.name}
const roleTags:Record<string,'danger'|'warning'|'success'|'info'|'primary'>={
 '负责人':'danger','助理':'warning','正式':'success','待考核':'info','自定义':'primary',
}
function roleLabel(role:string){return dictionaryLabel('members','role',role)}
function display(row:any,f:Field){if(f.key==='competitionId'&&!row.competitionId)return row.customCompetition||'';if(f.key==='role')return row.role==='自定义'&&row.customRole?row.customRole:roleLabel(row.role);if(f.key==='majorMode'&&row.majorMode==='自定义')return (row.majors||[]).join('、')||'自定义';const v=row[f.key];if(f.kind==='relation')return(v||[]).map((x:any)=>f.source==='teachers'?x.name:label(f.source!,x)).join('、');if(f.kind==='ref')return row[f.object!]?label(f.source!,row[f.object!]):'';if(Array.isArray(v))return v.map(x=>typeof x==='string'?dictionaryLabel(active.value,f.key,x):x).join('、');if(typeof v==='boolean')return v?'是':'否';return typeof v==='string'?dictionaryLabel(active.value,f.key,v):v??''}
function edit(row?: any, kind = active.value) {
  void loadDictionaries()
  formKind.value = kind
  planMemberLocked.value = kind === 'development-plans' && (!!row || role.value === 'MEMBER')
  form.value = {}
  options.value = {}
  for (const field of formModule.value!.fields) {
    let value = row?.[field.key]
    if (field.source) options.value[field.source] ??= []
    if (field.kind === 'text-list') value = (value || []).join('、')
    if (field.kind === 'relation') {
      options.value[field.source!]!.push(...(value || []))
      value = (value || []).map((item: { id: number }) => item.id)
    } else if (field.kind === 'ref' && row?.[field.object!]) {
      options.value[field.source!]!.push(row[field.object!])
    }
    form.value[field.key] = value ?? (
      ['multi', 'tags', 'relation'].includes(field.kind || '') ? [] : field.kind === 'boolean' ? false : ''
    )
  }
  if (!row) {
    if (kind === 'assets') form.value.quantity = 1
    if (kind === 'members') form.value.role = '待考核'
    if (kind === 'projects') form.value.progress = '开发中'
    if (kind === 'competitions') {
      form.value.majorMode = '待核实'
      form.value.grades = ['待核实']
    }
    if (kind === 'competition-records') {
      form.value.status = '进行中'
      form.value.projectMode = '无'
      form.value.year = new Date().getFullYear()
    }
    const self = identityId.value
    if (self && (kind === 'projects' || kind === 'competition-records')) {
      if (role.value === 'TEACHER') {
        form.value.teachers = [self]
        options.value.teachers = [{ id: self, name: realName.value }]
      } else if (role.value === 'MEMBER') {
        if (kind === 'projects') form.value.leaderId = self
        else form.value.members = [self]
        options.value.members = [{ id: self, name: realName.value || '本人' }]
      }
    }
  }
  if (kind === 'development-plans' && role.value === 'MEMBER' && identityId.value) {
    const self = identityId.value
    form.value.memberId = self
    if (!options.value.members!.some(item => item.id === self)) {
      options.value.members!.push({ id: self, name: realName.value || '本人' })
    }
  }
  if (kind === 'competition-records' && row?.customCompetition && !row.competitionId) {
    form.value.competitionId = 'outside-library'
  }
  form.value.id = row?.id
  dialog.value = true
  for (const key of Object.keys(options.value)) void loadOptions(key)
}

function lockedMemberID(field: Field) {
  if (field.key === 'memberId' && formKind.value === 'development-plans' && planMemberLocked.value) return form.value.memberId || undefined
  if (role.value !== 'MEMBER' || form.value.id) return undefined
  const ownLeader = formKind.value === 'projects' && field.key === 'leaderId'
  const ownParticipation = formKind.value === 'competition-records' && field.key === 'members'
  return ownLeader || ownParticipation ? identityId.value ?? undefined : undefined
}

function updateRelation(field: Field, value: number | string | number[] | null | undefined) {
  const self = lockedMemberID(field)
  if (self === undefined) form.value[field.key] = value
  else if (field.kind === 'relation') {
    const otherIDs = Array.isArray(value) ? value.filter(id => id !== self) : []
    form.value[field.key] = [self, ...otherIDs]
  }
}
function visible(f:Field){return !f.when||f.when(form.value)}
function fieldOptions(f:Field){
 const items=options.value[f.source!]||[]
 if(formKind.value!=='projects'||f.source!=='members')return items
 return items.filter(o=>f.key==='leaderId'?!(form.value.members||[]).includes(o.id):o.id!==form.value.leaderId)
}
async function removePlan(){
 try{
  await ElMessageBox.confirm('确定删除这条发展方向记录吗？','确认删除',{type:'warning'})
  await api.delete('/development-plans/'+related.value.plans?.[0]?.id)
  ElMessage.success('删除成功')
  await showDetail(selected.value,true)
 }catch(e:any){if(e!=='cancel'&&e!=='close')ElMessage.error(e.response?.data?.error||'删除失败')}
}
function editPlan(){edit(related.value.plans?.[0]||{memberId:selected.value.id,member:selected.value},'development-plans')}
function openImport(kind=active.value){importKind.value=kind;importFile.value=null;importResult.value=null;importOpen.value=true}
async function showDetail(row:any, focusPlan=false){
 const kind=active.value, sequence=++detailSequence
 selected.value=row;related.value={};detailOpen.value=true
 try{
  const [detail,links]=await Promise.all([api.get(`/${kind}/${row.id}`),kind === 'competitions' ? Promise.resolve({data:{}}) : api.get(`/${kind}/${row.id}/related`)])
  if(sequence!==detailSequence||kind!==active.value||!detailOpen.value)return
  selected.value=detail.data;related.value=links.data
  if(focusPlan){await nextTick();document.getElementById('member-development-plan')?.scrollIntoView({block:'nearest'})}
 }catch{if(sequence===detailSequence&&detailOpen.value)ElMessage.error('详情加载失败')}
}
async function openIdentity(kind:string,id:number){systemOpen.value=false;active.value=kind==='TEACHER'?'teachers':'members';await nextTick();await showDetail({id})}
async function openRelated(key:string,row:any){
 const kind=key==='records'?'competition-records':key==='plans'?'members':key
 active.value=kind
 await showDetail(key==='plans'?row.member:row,key==='plans')
}
async function save(){const data:any={...form.value};for(const f of formModule.value!.fields){if(f.kind==='text-list')data[f.key]=data[f.key].split(/[,，、;；\n]/).map((v:string)=>v.trim()).filter(Boolean);if(f.required&&visible(f)&&(data[f.key]===''||data[f.key]==null||(Array.isArray(data[f.key])&&!data[f.key].length))){ElMessage.warning(`请填写${f.label}`);return};if(f.kind==='relation')data[f.key]=data[f.key].map((id:number)=>({id}));if(f.kind==='ref'&&(!data[f.key]||data[f.key]==='outside-library'))data[f.key]=null};busy.value=true;try{if(data.id)await api.put(`/${formKind.value}/${data.id}`,data);else await api.post('/'+formKind.value,data);dialog.value=false;ElMessage.success('保存成功');if(formKind.value==='development-plans'&&active.value==='members'&&detailOpen.value)await showDetail(selected.value);else await load()}catch(e:any){ElMessage.error(e.response?.data?.error||'保存失败')}finally{busy.value=false}}
async function remove(row:any){try{await ElMessageBox.confirm('确定删除这条记录吗？','确认删除',{type:'warning'});await api.delete(`/${active.value}/${row.id}`);ElMessage.success('删除成功');await load()}catch(e:any){if(e!=='cancel'&&e!=='close')ElMessage.error(e.response?.data?.error||'删除失败')}}
const role=ref(''), identityId=ref<number|null>(null)
const canManageSystem=computed(()=>role.value==='ADMIN')
const canDeleteCurrent=computed(()=>can(active.value,'manage'))
const capabilities=ref<Record<string,Record<string,boolean>>>({})
const can=(module:string,action:string)=>!!capabilities.value[module]?.[action]
const csrf=ref('')
const registerOpen=ref(false), registering=ref(false), loggingIn=ref(false)
const registration=ref({identityType:'MEMBER',number:'',name:'',code:'',username:'',password:'',confirmPassword:''})
async function register(){
  if(registering.value)return
  registering.value=true
  try{
    await api.post('/auth/register',registration.value)
    registration.value={identityType:'MEMBER',number:'',name:'',code:'',username:'',password:'',confirmPassword:''}
    registerOpen.value=false
    await router.replace('/login')
    ElMessage.success('注册成功，请登录')
  }catch(e:any){ElMessage.error(e.response?.data?.error||'注册失败')}
  finally{registering.value=false}
}
const systemOpen=ref(false), codesOpen=ref(false), profileOpen=ref(false)
const profile=ref<any>({}), username=ref(''), realName=ref('')
async function openProfile(){const sequence=sessionSequence;try{const [response]=await Promise.all([api.get('/profile'),loadDictionaries()]);const data=response.data;if(sequence!==sessionSequence||!logged.value)return;profile.value=data;profileOpen.value=true}catch(e:any){if(sequence===sessionSequence)ElMessage.error(e.response?.data?.error||'读取个人资料失败')}}
async function saveProfile(){try{const f=profile.value.fields;const data=profile.value.identityType==='MEMBER'?{goals:f.goals||[],direction:f.direction||'',skills:f.skills||''}:{direction:f.direction||'',email:f.email||'',phone:f.phone||''};await api.patch('/profile',data);profileOpen.value=false;ElMessage.success('个人资料已保存')}catch(e:any){ElMessage.error(e.response?.data?.error||'保存失败')}}

const passwordOpen=ref(false), mustChangePassword=ref(false)
const passwordForm=ref({currentPassword:'',password:''})
const systemTitle=ref('实验室综合管理系统')
const dictionaries=ref<Record<string,DictionaryOption[]>>({})
async function loadDictionaries(){const sequence=sessionSequence;try{const data=(await api.get('/dictionary')).data;if(sequence===sessionSequence&&logged.value)dictionaries.value=data}catch{}}
function dictionaryOptions(kind: string, field: string, selected?: string | string[]) {
  const current = Array.isArray(selected) ? selected : [selected]
  return (dictionaries.value[kind + '.' + field] || [])
    .filter(option => option.enabled || current.includes(option.value))
    .map(option => ({ ...option, label: option.enabled ? option.label : option.label + '（已停用）' }))
}
function dictionaryLabel(kind:string,key:string,value:string){return dictionaries.value[kind+'.'+key]?.find(option=>option.value===value)?.label||value}
function submitQuery(values: QueryValues) {
  appliedQuery.value = values
  if (page.value === 1) void load()
  else page.value = 1
}

function setSession(data:{authenticated?:boolean;role?:string;csrfToken?:string;capabilities?:Record<string,Record<string,boolean>>;mustChangePassword?:boolean;username?:string;realName?:string;identityId?:number|null}={}){
  sessionSequence++
  logged.value=!!data.authenticated
  role.value=data.role||''
  identityId.value=data.identityId??null
  username.value=data.username||'';realName.value=data.realName||''
  csrf.value=data.csrfToken||''
  capabilities.value=data.capabilities||{}
  mustChangePassword.value=!!data.mustChangePassword
  if(mustChangePassword.value) passwordOpen.value=true
  if(!logged.value){
    systemOpen.value=false;codesOpen.value=false;profileOpen.value=false;exportTarget.value=undefined;exportSelection.value=[];appliedQuery.value={}
    passwordOpen.value=false;dialog.value=false;importOpen.value=false;detailOpen.value=false
    rows.value=[];total.value=0;stats.value={};selected.value={};related.value={}
    options.value={};profile.value={};form.value={};dictionaries.value={};importResult.value=null;importFile.value=null
    loadSequence++;detailSequence++
    if(active.value==='teachers')active.value='dashboard'
  }
}
api.interceptors.request.use(config=>{
  (config as typeof config & {sessionSequence?:number}).sessionSequence=sessionSequence
  if(csrf.value)config.headers.set('X-CSRF-Token',csrf.value)
  return config
})
api.interceptors.response.use(response=>response,error=>{
  if(error.response?.status===401&&error.config?.sessionSequence===sessionSequence&&!['/auth/login','/auth/register'].includes(error.config?.url)){setSession();void router.replace({path:'/login',query:route.meta.public?{}:{redirect:route.fullPath}})}
  if(error.response?.status===403&&error.config?.sessionSequence===sessionSequence&&error.response?.data?.code==='PASSWORD_CHANGE_REQUIRED')passwordOpen.value=true
  else if(error.response?.status===403&&error.config?.sessionSequence===sessionSequence)ElMessage.error('没有执行此操作的权限')
  return Promise.reject(error)
})
async function loadTitle(){
  const sequence=sessionSequence
  try{const title=(await api.get('/settings')).data.title;if(sequence===sessionSequence&&logged.value)systemTitle.value=title}catch{}
}
async function revoked(){
  setSession()
  await router.replace('/login')
  ElMessage.success('操作成功，请重新登录')
}
async function login(){
  if(loggingIn.value)return
  loggingIn.value=true
  try{
    setSession((await api.post('/auth/login',credentials.value)).data)
    loginOpen.value=false
    ElMessage.success('登录成功')
    const candidate=typeof route.query.redirect==='string'?route.query.redirect:''
    const redirect=candidate.startsWith('/')&&!candidate.startsWith('//')&&!/^\/(login|register)([?#/]|$)/.test(candidate)?candidate:'/'
    await router.replace(redirect)
    if(!mustChangePassword.value) await Promise.all([load(),loadTitle(),loadDictionaries()])
  }catch(e:any){ElMessage.error(e.response?.data?.error||'登录失败')}
  finally{credentials.value.password='';loggingIn.value=false}
}
async function logout(){
  try{await api.post('/auth/logout');setSession();await router.replace('/login')}
  catch(e:any){ElMessage.error(e.response?.data?.error||'退出失败')}
}
async function changePassword(){
  try{await api.post('/auth/password',passwordForm.value);await revoked()}
  catch(e:any){ElMessage.error(e.response?.data?.error||'修改密码失败')}
}

async function downloadTemplate(kind = active.value) {
  try {
    const { data } = await api.get<Blob>('/' + kind + '/template', { responseType: 'blob' })
    downloadWorkbook(data, kind + '-template.xlsx')
  } catch {
    ElMessage.error('下载失败')
  }
}
function selectExportRows(items: { id: number }[]) {
  exportSelection.value = items.map(item => item.id)
}
function openExport(kind = active.value) {
  if (!can(kind, 'export')) return
  const byMember = kind === 'development-plans' && active.value === 'members'
  const sameModule = kind === active.value
  exportTarget.value = {
    kind,
    title: kind === 'members' ? '导出成员名单' : kind === 'assets' ? '导出资产名单' : '导出' + (modules.find(module => module.key === kind)?.title || ''),
    ids: sameModule || byMember ? [...exportSelection.value] : [],
    byMember,
    filters: sameModule ? { ...appliedQuery.value } : undefined,
  }
}
async function runImport(preview:boolean){if(!importFile.value){ElMessage.warning('请选择 Excel 文件');return};const data=new FormData();data.append('file',importFile.value);data.append('mode',importMode.value);busy.value=true;try{const r=await api.post(`/${importKind.value}/import${preview?'/preview':''}`,data);importResult.value=r.data;if(!preview&&r.data.imported){ElMessage.success(`成功导入 ${r.data.valid} 条记录`);importOpen.value=false;if(importKind.value==='development-plans'&&detailOpen.value)await showDetail(selected.value);else await load()}}catch(e:any){ElMessage.error(e.response?.data?.error||'导入失败')}finally{busy.value=false}}
watch(active, () => {
  exportSelection.value = []
  appliedQuery.value = {}
  rows.value = []
  total.value = 0
  listLoading.value = active.value !== 'dashboard'
  if (page.value !== 1) page.value = 1
  else if (logged.value) void load()
})
watch(page, () => { if (logged.value) void load() })
watch(()=>route.fullPath,()=>{if(route.meta.public&&logged.value)setSession();loginOpen.value=route.path==='/login';registerOpen.value=route.path==='/register';if(route.path==='/forbidden'||route.path==='/login'||route.path==='/register')return;const name=typeof route.params.module==='string'?route.params.module:'dashboard';active.value=modules.some(m=>m.key===name)?name:'dashboard'},{immediate:true})
watch(active,value=>{if(logged.value&&route.path!=='/forbidden'&&(route.params.module||'dashboard')!==value)router.push(value==='dashboard'?'/':`/${value}`)})
function changeCompetitionField(key:string,value:string|string[]){if(formKind.value!=='competitions')return;if(key==='majorMode'){if(value==='待核实')form.value.grades=['待核实'];else form.value.grades=(form.value.grades||[]).filter((v:string)=>v!=='待核实')}else if(key==='grades'){const grades=value as string[];if(grades.includes('待核实')){if(grades.length>1&&form.value.majorMode==='待核实'){form.value.grades=grades.filter(v=>v!=='待核实');form.value.majorMode=''}else{form.value.grades=['待核实'];form.value.majorMode='待核实'}}else if(form.value.majorMode==='待核实'){form.value.majorMode=''}}}
watch(()=>form.value.projectMode,(mode)=>{if(!dialog.value)return;if(mode!=='已有项目')form.value.projectId=null;if(mode!=='自定义项目')form.value.customProject=''})
watch(()=>form.value.competitionId,(id)=>{if(formKind.value==='competition-records'&&id!=='outside-library')form.value.customCompetition=''})
watch(()=>form.value.memberId,()=>{if(dialog.value&&formKind.value==='development-plans')loadOptions('projects')})
onMounted(async()=>{if(!route.meta.public){try{setSession((await api.get('/auth/session')).data)}catch{}}sessionReady.value=true;if(logged.value&&!mustChangePassword.value&&!route.path.includes('forbidden'))await Promise.all([load(),loadTitle(),loadDictionaries()])})

</script>
<template>
<div v-if="logged && !route.meta.public" class="shell"><aside><div class="brand"><span>实</span><div>实验室管理<small>LAB MANAGEMENT</small></div></div><div class="nav-label">工作空间</div><button :class="{active:active==='dashboard'}" @click="active='dashboard'">▦ <span>首页概览</span></button><button v-for="m in navModules" :key="m.key" :class="{active:active===m.key}" @click="active=m.key">{{m.icon}} <span>{{m.title}}</span></button><div class="side-note">LAB WORKSPACE<br><span>实验室内部管理系统</span></div></aside>
<main><header><div><strong>{{systemTitle}}</strong><span class="header-sub"> / {{current?.title||'首页概览'}}</span></div><div><span>{{username}} {{realName}}</span> <el-tag v-if="logged" type="success" effect="plain">{{({ADMIN:"负责人",AGENT:"代理",TEACHER:"教师",MEMBER:"普通成员"} as Record<string,string>)[role] || role}}</el-tag><span v-else class="visitor">访客阅览</span><el-button v-if="role==='AGENT'" text @click="codesOpen=true">注册码</el-button><el-button text @click="openProfile">个人中心</el-button><el-button v-if="canManageSystem" text @click="systemOpen=true">系统管理</el-button><el-button v-if="logged && role !== &quot;&quot;" text @click="passwordOpen=true">修改密码</el-button><el-button text @click="logged?logout():loginOpen=true">{{logged?'退出登录':'管理员登录'}}</el-button></div></header>
<div class="content"><template v-if="route.path==='/forbidden'"><el-result icon="warning" title="无权访问"><template #extra><el-button @click="router.push('/')">返回首页</el-button></template></el-result></template><template v-else-if="active==='dashboard'"><Dashboard :stats="stats" @navigate="active=$event"/></template>
<template v-else><div class="heading"><div><div class="eyebrow">WORKSPACE / {{current?.key.toUpperCase()}}</div><h1>{{current?.title}}</h1><p>{{current?.description}}</p></div><div v-if="can(active,'import') || can(active,'export') || can(active,'create')" class="module-actions"><el-button v-if="can(active,'import')" @click="downloadTemplate()">下载模板</el-button><el-button v-if="can(active,'export')" @click="openExport()">{{active==='members'?'导出成员名单':active==='assets'?'导出资产名单':'导出'}}</el-button><el-button v-if="active==='members'&&can('development-plans','export')" @click="openExport('development-plans')">导出发展方向</el-button><el-button v-if="can(active,'import')" @click="openImport()">导入</el-button><el-button v-if="can(active,'create')" type="primary" @click="edit()">＋ 新增{{objectName(current?.title)}}</el-button></div></div><section class="panel">
<QueryPanel :key="active" :api="api" :fields="activeQueryFields" :dictionaries="dictionaries" :loading="listLoading" @submit="submitQuery" />
<div class="toolbar"><span class="spacer"/><template v-if="can(active,'export')&&exportSelection.length"><span class="count">已勾选 {{exportSelection.length}} 条</span><el-button link @click="exportTable?.clearSelection()">清空勾选</el-button></template><span class="count">共 {{total}} 条记录</span></div><el-table :key="active" ref="exportTable" v-loading="listLoading" :data="rows" row-key="id" stripe empty-text="没有符合条件的记录" @selection-change="selectExportRows"><el-table-column v-if="can(active,'export')" type="selection" :reserve-selection="true" width="50"/><el-table-column v-for="f in current?.fields.filter(x=>x.list)" :key="f.key" :label="f.label" min-width="140" show-overflow-tooltip><template #default="scope"><el-tag v-if="f.key==='focus' && scope.row.focus" type="warning" effect="light">重点关注</el-tag><el-tag v-else-if="f.key==='competitionId'&&!scope.row.competitionId&&scope.row.customCompetition" type="info">{{scope.row.customCompetition}}</el-tag><el-tag v-else-if="f.key==='role'&&scope.row.role" :type="roleTags[scope.row.role]">{{display(scope.row,f)}}</el-tag><template v-else>{{display(scope.row,f)}}</template></template></el-table-column><el-table-column label="操作" width="160" fixed="right"><template #default="scope"><el-button link type="primary" @click="showDetail(scope.row)">详情</el-button><el-button v-if="can(active,'update')" link type="primary" @click="edit(scope.row)">编辑</el-button><el-button v-if="canDeleteCurrent" link type="danger" @click="remove(scope.row)">删除</el-button></template></el-table-column></el-table><div class="pagination"><el-pagination v-model:current-page="page" :page-size="20" :total="total" layout="total, prev, pager, next"/></div></section></template></div></main></div>
<el-dialog v-model="codesOpen" title="成员注册码" width="min(700px,96vw)" destroy-on-close><RegistrationCodes v-if="codesOpen" :api="api"/></el-dialog>
<el-dialog v-model="profileOpen" title="个人中心" width="480">
  <template v-if="profile.fields">
  <p>{{profile.fields.name}} {{profile.fields.studentNo || profile.fields.staffNo}}</p>
  <el-form label-position="top">
    <el-form-item v-if="profile.identityType==='MEMBER'" label="发展目标"><el-select v-model="profile.fields.goals" multiple><el-option v-for="goal in dictionaryOptions('members', 'goals', profile.fields.goals)" :key="goal.value" :value="goal.value" :label="goal.label"/></el-select></el-form-item>
    <el-form-item label="方向"><el-input v-model="profile.fields.direction"/></el-form-item>
    <el-form-item v-if="profile.identityType==='MEMBER'" label="技能"><el-input v-model="profile.fields.skills" type="textarea"/></el-form-item>
    <template v-else><el-form-item label="邮箱"><el-input v-model="profile.fields.email"/></el-form-item><el-form-item label="电话"><el-input v-model="profile.fields.phone"/></el-form-item></template>
  </el-form>
  </template><p v-else>请先绑定本人档案</p>
  <template #footer><el-button @click="profileOpen=false">关闭</el-button><el-button v-if="profile.fields" type="primary" @click="saveProfile">保存</el-button></template>
</el-dialog>
<el-dialog v-model="systemOpen" title="系统管理" width="min(1000px, 96vw)" destroy-on-close>
<SystemManagement v-if="canManageSystem" :api="api" @revoked="revoked" @title="systemTitle = $event" @dictionary="loadDictionaries" @view-identity="openIdentity" />
</el-dialog>
<el-dialog v-model="passwordOpen" :show-close="!mustChangePassword" :close-on-click-modal="!mustChangePassword" :close-on-press-escape="!mustChangePassword" title="修改密码" width="420" @closed="passwordForm={currentPassword:'',password:''}">
  <el-form label-position="top">
    <el-form-item label="当前密码"><el-input v-model="passwordForm.currentPassword" type="password" autocomplete="current-password" /></el-form-item>
    <el-form-item label="新密码"><el-input v-model="passwordForm.password" type="password" autocomplete="new-password" @keyup.enter="changePassword" /></el-form-item>
  </el-form>
  <template #footer><el-button v-if="!mustChangePassword" @click="passwordOpen=false">取消</el-button><el-button type="primary" @click="changePassword">保存</el-button></template>
</el-dialog>
<el-dialog v-model="loginOpen" :show-close="false" :close-on-click-modal="false" :close-on-press-escape="false" title="登录" width="400"><el-form label-position="top"><el-form-item label="账号"><el-input v-model="credentials.username" autocomplete="username"/></el-form-item><el-form-item label="密码"><el-input v-model="credentials.password" type="password" show-password autocomplete="current-password" @keyup.enter="login"/></el-form-item></el-form><template #footer><el-button :disabled="loggingIn" @click="router.push('/register')">注册</el-button><el-button type="primary" :loading="loggingIn" @click="login">登录</el-button></template></el-dialog>
<el-dialog v-model="registerOpen" @closed="registration.password='';registration.confirmPassword='';registration.code=''" :show-close="false" :close-on-click-modal="false" :close-on-press-escape="false" title="账号注册" width="440"><el-form label-position="top"><el-form-item label="身份"><el-select v-model="registration.identityType"><el-option label="实验室成员" value="MEMBER"/><el-option label="教师" value="TEACHER"/></el-select></el-form-item><el-form-item label="学号或工号"><el-input v-model="registration.number"/></el-form-item><el-form-item label="姓名"><el-input v-model="registration.name"/></el-form-item><el-form-item label="注册码"><el-input v-model="registration.code"/></el-form-item><el-form-item label="用户名"><el-input v-model="registration.username"/></el-form-item><el-form-item label="密码"><el-input v-model="registration.password" type="password"/></el-form-item><el-form-item label="确认密码"><el-input v-model="registration.confirmPassword" type="password"/></el-form-item></el-form><template #footer><el-button :disabled="registering" @click="router.push('/login')">返回登录</el-button><el-button type="primary" :loading="registering" @click="register">注册</el-button></template></el-dialog>
<el-dialog v-model="dialog" :title="(form.id?'编辑':'新增')+objectName(formModule?.title)" width="min(680px, calc(100vw - 32px))" destroy-on-close><el-form label-position="top" class="form-grid"><template v-for="f in formModule?.fields" :key="f.key"><el-form-item v-if="visible(f)" :label="f.label" :required="f.required" :class="{wide:f.kind==='textarea'}"><el-input v-if="!f.kind||f.kind==='text'||f.kind==='text-list'" v-model="form[f.key]" :placeholder="f.kind==='text-list'?'多个内容请用顿号或逗号分隔':''"/><el-input v-else-if="f.kind==='textarea'" v-model="form[f.key]" type="textarea" :rows="3"/><el-input-number v-else-if="f.kind==='number'" v-model="form[f.key]" :min="f.key==='quantity'?0:1900" :max="f.key==='quantity'?Number.MAX_SAFE_INTEGER:9999" :precision="0"/><el-date-picker v-else-if="f.kind==='date'" v-model="form[f.key]" type="date" value-format="YYYY-MM-DD"/><el-switch v-else-if="f.kind==='boolean'" v-model="form[f.key]"/><el-select v-else-if="f.kind==='select'||f.kind==='multi'" v-model="form[f.key]" :multiple="f.kind==='multi'" clearable @change="changeCompetitionField(f.key,$event)"><el-option v-for="o in dictionaryOptions(formKind, f.key, form[f.key])" :key="o.value" :label="o.label" :value="o.value"/></el-select><el-select v-else-if="f.kind==='tags'" v-model="form[f.key]" multiple filterable allow-create default-first-option placeholder="输入后按回车添加"/><template v-else-if="f.kind==='ref'||f.kind==='relation'">
  <el-select :model-value="form[f.key]" :multiple="f.kind==='relation'" :disabled="f.kind==='ref' && lockedMemberID(f)!==undefined"
    filterable remote :remote-method="(value:string)=>loadOptions(f.source!,value)" clearable @update:model-value="updateRelation(f,$event)">
    <el-option v-if="f.key==='competitionId'" label="不在竞赛库中" value="outside-library"/>
    <el-option v-for="o in fieldOptions(f)" :key="o.id" :label="label(f.source!,o)" :value="o.id" :disabled="o.id===lockedMemberID(f)"/>
  </el-select>
  <small v-if="f.key!=='memberId' && lockedMemberID(f)!==undefined" class="form-hint">{{ f.kind==='relation' ? '参赛成员须包含本人。' : '新增项目由本人担任负责人。' }}</small>
  <small v-else-if="formKind==='development-plans' && f.key==='projects'" class="form-hint">可留空。</small>
</template></el-form-item></template></el-form><template #footer><el-button @click="dialog=false">取消</el-button><el-button type="primary" :loading="busy" @click="save">保存</el-button></template></el-dialog>
<el-drawer class="record-detail" v-model="detailOpen" :title="current?.title+'详情'" size="540"><el-descriptions :column="1" border><el-descriptions-item v-for="f in current?.fields.filter(field=>field.key!=='customCompetition'&&field.detail!==false&&(active!=='members'||role!=='MEMBER'||Object.hasOwn(selected,field.key)))" :key="f.key" :label="f.label"><template v-if="f.kind==='ref'&&selected[f.object!]"><el-button link type="primary" @click="openRelated(f.source!,selected[f.object!])">{{label(f.source!,selected[f.object!])}}</el-button></template><template v-else-if="f.kind==='relation'&&f.source!=='teachers'&&selected[f.key]?.length"><el-button v-for="item in selected[f.key]" :key="item.id" link type="primary" @click="openRelated(f.source!,item)">{{label(f.source!,item)}}</el-button></template><el-tag v-else-if="f.key==='competitionId'&&!selected.competitionId&&selected.customCompetition" type="info">{{selected.customCompetition}}</el-tag><el-tag v-else-if="f.key==='role'&&selected.role" :type="roleTags[selected.role]">{{display(selected,f)}}</el-tag><template v-else>{{display(selected,f)||'—'}}</template></el-descriptions-item></el-descriptions>
<section v-if="active==='members'&&related.plans&&(role!=='MEMBER'||selected.id===identityId)" id="member-development-plan">
<h3>发展方向</h3>
<el-descriptions v-if="related.plans[0]" :column="1" border>
<el-descriptions-item v-for="field in [{key:'projects',label:'关联项目'},{key:'competitions',label:'计划参加竞赛'}]" :key="field.key" :label="field.label">
<el-button v-for="item in related.plans[0][field.key]" :key="item.id" link type="primary" @click="openRelated(field.key,item)">{{label(field.key,item)}}</el-button>
<span v-if="!related.plans[0][field.key]?.length">—</span>
</el-descriptions-item>
<el-descriptions-item label="备注">{{related.plans[0].notes || '—'}}</el-descriptions-item>
</el-descriptions>
<p v-else>暂无发展方向记录</p>
<div>
  <el-button v-if="related.plans.length ? can('development-plans','update') : can('development-plans','create')"
    link type="primary" @click="editPlan">{{related.plans.length?'编辑发展方向':'新增发展方向'}}</el-button>
  <el-button v-if="related.plans.length && can('development-plans','manage')" link type="danger" @click="removePlan">删除发展方向</el-button>
  <el-button v-if="can('development-plans','import')" link @click="downloadTemplate('development-plans')">下载模板</el-button>
  <el-button v-if="can('development-plans','export')" link @click="openExport('development-plans')">导出</el-button>
  <el-button v-if="can('development-plans','import')" link @click="openImport('development-plans')">导入</el-button>
</div>
</section>
<template v-for="(items,key) in related" :key="key"><div v-if="active!=='members'||key!=='plans'"><h3>{{key==='projects'?'关联项目':key==='records'?'实际参赛记录':'成员发展规划'}}</h3><div v-if="!items.length" class="count">暂无记录</div><div v-for="item in items" :key="item.id"><el-button link type="primary" @click="openRelated(String(key),item)">{{item.name||item.member?.name||item.competition?.name||item.customCompetition||'查看记录'}}{{item.year?' · '+item.year:''}}</el-button></div></div></template></el-drawer>
<WorkbookExport v-if="exportTarget" :api="api" :target="exportTarget" @close="exportTarget=undefined" />
<el-dialog v-model="importOpen" title="导入 Excel" width="600"><p>请先下载模板并填写数据。预校验通过后，确认导入才会写入数据库。</p><p>仅新增会忽略表内 ID，确认导入后由系统分配新 ID。新增或更新时，填写的 ID 必须属于当前系统。</p><p style="margin:16px 0"><input type="file" accept=".xlsx" @change="importFile=($event.target as HTMLInputElement).files?.[0]||null;importResult=null"/></p><el-radio-group v-model="importMode" @change="importResult=null"><el-radio value="create">仅新增</el-radio><el-radio value="upsert">新增或更新</el-radio></el-radio-group><div v-if="importResult"><p style="margin:16px 0">有效数据 {{importResult.valid}} 条，错误 {{importResult.errors.length}} 条</p><el-table v-if="importResult.preview?.length" :data="importResult.preview" max-height="200"><el-table-column prop="row" label="行号" width="80"/><el-table-column label="有效数据"><template #default="scope">{{Object.entries(scope.row.values).filter(([,value])=>value).map(([key,value])=>`${key}：${value}`).join("；")}}</template></el-table-column></el-table><el-table :data="importResult.errors" max-height="240"><el-table-column prop="row" label="行号" width="80"/><el-table-column prop="field" label="字段" width="100"/><el-table-column prop="message" label="错误原因"/></el-table></div><template #footer><el-button @click="importOpen=false">取消</el-button><el-button :loading="busy" @click="runImport(true)">预校验</el-button><el-button type="primary" :loading="busy" :disabled="!importResult||importResult.errors.length>0" @click="runImport(false)">确认导入</el-button></template></el-dialog>
</template>

<style scoped>
.heading { flex-wrap: wrap; gap: 12px; }
.form-hint { width: 100%; color: var(--el-text-color-secondary); }
.module-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.module-actions .el-button + .el-button { margin-left: 0; }
</style>
