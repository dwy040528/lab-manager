<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { BarChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
echarts.use([BarChart, GridComponent, TooltipComponent, CanvasRenderer])
const props = defineProps<{ stats: Record<string, any> }>()
defineEmits<{ navigate: [module: string] }>()
const groups = [
  { key: 'members', title: '成员管理', subtitle: '人员构成', icon: '◉', metrics: [['members', '成员总数'], ['formal', '正式成员'], ['probation', '待考核成员'], ['plans', '发展规划']] },
  { key: 'assets', title: '资产管理', subtitle: '设备与资产', icon: '▣', metrics: [['assets', '资产总数']] },
  { key: 'projects', title: '项目管理', subtitle: '项目进度', icon: '◫', metrics: [['projects', '项目总数'], ['developing', '开发中'], ['completed', '已完成'], ['optimizing', '优化中']] },
  { key: 'competitions', title: '竞赛库', subtitle: '竞赛资源', icon: '◇', metrics: [['competitions', '竞赛总数'], ['focus', '重点关注']] },
  { key: 'competition-records', title: '竞赛情况', subtitle: '本年度参赛', icon: '♢', metrics: [['yearRecords', '参赛记录'], ['yearCompleted', '已完成竞赛']] },
]
const chartEl = ref<HTMLElement | null>(null)
const years = computed(() => [...(props.stats.recordsByYear || [])].sort((a, b) => a.year - b.year))
let chart: echarts.ECharts | undefined
let observer: ResizeObserver | undefined
function renderChart() {
  if (!chartEl.value || !years.value.length) { chart?.dispose(); chart = undefined; return }
  chart ||= echarts.init(chartEl.value)
  chart.setOption({ color: ['#36a58d'], tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' }, valueFormatter: (value: unknown) => `${value} 条` }, grid: { left: 35, right: 18, top: 15, bottom: 30, containLabel: true }, xAxis: { type: 'category', data: years.value.map(item => item.year + ' 年'), axisTick: { show: false }, axisLine: { lineStyle: { color: '#dce5e8' } }, axisLabel: { color: '#71808e' } }, yAxis: { type: 'value', minInterval: 1, axisLabel: { color: '#8a98a6' }, splitLine: { lineStyle: { color: '#edf2f3' } } }, series: [{ type: 'bar', data: years.value.map(item => item.count), barMaxWidth: 36, itemStyle: { borderRadius: [4, 4, 0, 0] } }] }, true)
}
watch(years, async () => { await nextTick(); renderChart() })
onMounted(() => { renderChart(); observer = new ResizeObserver(() => chart?.resize()); if (chartEl.value?.parentElement) observer.observe(chartEl.value.parentElement) })
onBeforeUnmount(() => { observer?.disconnect(); chart?.dispose() })
</script>
<template>
  <div class="heading"><div><div class="eyebrow">OVERVIEW</div><h1>首页概览</h1><p>按管理模块查看实验室的整体情况。</p></div></div>
  <div class="dashboard-grid"><section v-for="group in groups" :key="group.key" class="dashboard-card"><div class="card-heading"><div class="card-title"><span class="module-icon">{{ group.icon }}</span><div><h2>{{ group.title }}</h2><p>{{ group.subtitle }}</p></div></div><button class="module-link" @click="$emit('navigate', group.key)">查看详情 <span>→</span></button></div><div class="metric-grid"><div v-for="metric in group.metrics" :key="metric[0]" class="metric"><span>{{ metric[1] }}</span><strong>{{ stats[metric[0]!] ?? '—' }}</strong></div></div></section></div>
  <section class="panel dashboard-chart"><div class="chart-heading"><div><h2>历年参赛情况</h2><p>各年度实际参赛记录数量</p></div><button class="module-link" @click="$emit('navigate', 'competition-records')">查看竞赛情况 <span>→</span></button></div><div v-show="years.length" ref="chartEl" class="chart" role="img" :aria-label="'历年参赛记录：' + years.map(item => item.year + '年 ' + item.count + '条').join('，')"></div><div v-if="!years.length" class="chart-empty">暂无参赛记录</div></section>
</template>
