export type QueryValue = string | number | boolean | (string | number)[] | null | undefined
export type QueryValues = Record<string, QueryValue>
type Choice = { label: string; value: string | boolean }

export type QueryField = {
  key: string
  label: string
  type: 'text' | 'select' | 'dictionary' | 'entity' | 'date-range' | 'number-range' | 'number'
  advanced?: boolean
  choices?: Choice[]
  source?: string
  multiple?: boolean
  endKey?: string
  timestamps?: boolean
  min?: number
  max?: number
  default?: QueryValue
  hiddenFor?: string[]
}

const text = (key: string, label: string, advanced = false): QueryField => ({ key, label, type: 'text', advanced })
const choose = (key: string, label: string, choices: Choice[], advanced = false): QueryField =>
  ({ key, label, type: 'select', choices, advanced })
const dictionary = (key: string, label: string, source: string, advanced = false): QueryField =>
  ({ key, label, type: 'dictionary', source, multiple: true, advanced })
const entity = (key: string, label: string, source: string, advanced = true): QueryField =>
  ({ key, label, type: 'entity', source, advanced })
const numberRange = (key: string, endKey: string, label: string, min: number, max?: number, advanced = true): QueryField =>
  ({ key, endKey, label, type: 'number-range', min, max, advanced })
const dateRange = (key: string, endKey: string, label: string, timestamps = false): QueryField =>
  ({ key, endKey, label, type: 'date-range', timestamps, advanced: true })
const hide = (field: QueryField, ...roles: string[]): QueryField => ({ ...field, hiddenFor: roles })
const value = (label: string, entry: Choice['value']): Choice => ({ label, value: entry })
const yesNo = [value('是', true), value('否', false)]
const inactivity = [value('启用', false), value('停用', true)]
const accountRoles = [value('负责人', 'ADMIN'), value('代理', 'AGENT'), value('教师', 'TEACHER'), value('普通成员', 'MEMBER')]
const identities = [value('成员', 'MEMBER'), value('教师', 'TEACHER')]
const id = value('记录 ID', 'id')
const sort = (...choices: Choice[]): QueryField[] => [
  choose('sort', '排序字段', [...choices, id], true),
  choose('order', '排序方向', [value('升序', 'asc'), value('降序', 'desc')], true),
]

const configs: Record<string, QueryField[]> = {
  members: [
    text('name', '姓名'), text('studentNo', '学号'), text('major', '专业'), dictionary('roles', '职责', 'members.role'),
    hide(dictionary('goals', '发展目标', 'members.goals', true), 'TEACHER'),
    hide(text('direction', '技术方向', true), 'TEACHER'), hide(text('skills', '技能', true), 'TEACHER'),
    choose('inactive', '档案状态', inactivity, true), entity('projectIds', '参与项目', 'projects'),
    ...sort(value('学号', 'studentNo'), value('姓名', 'name')),
  ],
  assets: [
    text('name', '资产名称'), text('model', '品牌型号'), hide(text('usage', '使用情况', true), 'MEMBER'),
    numberRange('minQuantity', 'maxQuantity', '数量', 0), hide(dateRange('stockFrom', 'stockTo', '入库日期'), 'MEMBER'),
    ...sort(value('资产名称', 'name'), value('数量', 'quantity')),
  ],
  projects: [
    text('name', '项目名称'), dictionary('progressValues', '项目进度', 'projects.progress'), entity('leaderIds', '负责人', 'members', false),
    entity('memberIds', '项目成员', 'members'), entity('teacherIds', '指导老师', 'teachers'),
    hide(dictionary('natures', '项目性质', 'projects.natures', true), 'MEMBER'),
    hide(entity('competitionIds', '关联竞赛', 'competitions'), 'MEMBER'), ...sort(value('项目名称', 'name')),
  ],
  competitions: [
    text('name', '竞赛名称'), text('track', '赛道'), text('level', '校内认定级别'), text('catalog', '全国竞赛目录', true),
    text('department', '校内负责单位', true), text('organizer', '主办单位', true), choose('focus', '重点关注', yesNo, true),
    dictionary('majorModes', '适配专业方向', 'competitions.majorMode', true),
    dictionary('grades', '建议年级', 'competitions.grades', true), ...sort(value('竞赛名称', 'name'), value('赛道', 'track')),
  ],
  'competition-records': [
    entity('competitionIds', '库内竞赛', 'competitions', false), dictionary('statuses', '参赛状态', 'competition-records.status'),
    numberRange('yearFrom', 'yearTo', '参赛年份', 1900, 9999, false), text('competitionName', '比赛名称', true),
    entity('memberIds', '参赛成员', 'members'), entity('teacherIds', '指导老师', 'teachers'),
    hide(entity('projectIds', '关联项目', 'projects'), 'MEMBER'),
    hide(dictionary('projectModes', '项目关联方式', 'competition-records.projectMode', true), 'MEMBER'),
    text('level', '竞赛级别', true), text('result', '比赛成绩', true), choose('hasResult', '已填写成绩', yesNo, true),
    ...sort(value('参赛年份', 'year')),
  ],
  teachers: [
    text('name', '姓名'), text('college', '学院'), text('direction', '指导方向'),
    text('staffNo', '工号', true), text('title', '职称', true), text('email', '邮箱', true), text('phone', '手机号', true),
    hide(choose('labTeacher', '实验室指导老师', yesNo, true), 'MEMBER'),
    hide(choose('inactive', '档案状态', inactivity, true), 'MEMBER'),
    ...sort(value('姓名', 'name'), value('学院', 'college')),
  ],
  'development-plans': [
    entity('memberIds', '成员', 'members', false), entity('projectIds', '计划项目', 'projects'),
    entity('competitionIds', '计划参加竞赛', 'competitions'), ...sort(value('成员 ID', 'memberId')),
  ],
  accounts: [
    text('username', '用户名'), text('name', '绑定档案姓名'),
    { ...choose('role', '账号角色', accountRoles), multiple: true },
    choose('status', '账号状态', [value('启用', 'ACTIVE'), value('停用', 'DISABLED')]),
    choose('identityType', '身份类型', [...identities, value('未绑定', 'UNBOUND')], true),
    text('identityNumber', '学号或工号', true), dateRange('createdFrom', 'createdBefore', '注册日期', true),
    dateRange('loginFrom', 'loginBefore', '最近登录日期', true),
    ...sort(value('用户名', 'username'), value('注册时间', 'createdAt'), value('最近登录', 'lastLoginAt')),
  ],
  audit: [
    text('actor', '操作人'), text('module', '模块'),
    choose('result', '结果', [value('成功', 'success'), value('失败', 'failure')]),
    text('action', '操作名称', true), { ...choose('role', '操作人角色', accountRoles, true), multiple: true },
    { key: 'objectId', label: '对象 ID', type: 'number', min: 0, advanced: true },
    dateRange('createdFrom', 'createdBefore', '操作日期', true), ...sort(value('操作时间', 'createdAt'), value('操作人', 'actor')),
  ],
  'registration-codes': [
    { ...hide(choose('identityType', '对象类型', identities), 'AGENT'), default: 'MEMBER' },
    text('q', '姓名或编号'),
    choose('status', '发放状态', [value('未发放', 'UNISSUED'), value('已发放', 'ISSUED'), value('已注册', 'REGISTERED')]),
    choose('inactive', '档案状态', inactivity, true), dateRange('expiresFrom', 'expiresBefore', '有效期日期', true),
    ...sort(value('姓名', 'name'), value('有效期', 'expiresAt')),
  ],
  dictionary: [
    text('label', '显示名称'), text('value', '字典值'),
    choose('enabled', '启用状态', [value('启用', true), value('停用', false)]), ...sort(value('排序权重', 'order'), value('显示名称', 'label')),
  ],
}

export function queryFields(module: string, role = ''): QueryField[] {
  const fields = (configs[module] || []).filter(field => !field.hiddenFor?.includes(role))
  if (role === 'MEMBER' && module === 'members') {
    return fields.map(field => ['goals', 'skills', 'direction'].includes(field.key) ? { ...field, label: field.label + '（本人）' } : field)
  }
  return fields
}

export function queryParams(values: QueryValues): URLSearchParams {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(values)) {
    for (const item of Array.isArray(value) ? value : [value]) {
      if (item !== null && item !== undefined && String(item).trim() !== '') params.append(key, String(item))
    }
  }
  return params
}
