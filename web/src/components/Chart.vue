<template><div ref="el" :style="{ height: height + 'px' }" /></template>
<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
echarts.use([LineChart, GridComponent, TooltipComponent, LegendComponent, CanvasRenderer])

const p = withDefaults(defineProps<{ series: { name: string; data: [number, number][] }[]; unit?: string; max?: number; height?: number; fmt?: (v: number) => string }>(), { height: 200, unit: '' })
const el = ref<HTMLDivElement>()
let chart: echarts.ECharts | null = null
const colors = ['#18a058', '#2080f0', '#f0a020', '#d03050']

function render() {
  if (!chart) return
  const f = p.fmt || ((v: number) => v.toFixed(1) + p.unit)
  chart.setOption({
    color: colors, animation: false,
    grid: { left: 56, right: 16, top: 28, bottom: 24 },
    legend: { top: 0, right: 0, textStyle: { color: '#999' }, itemHeight: 8 },
    tooltip: { trigger: 'axis', valueFormatter: (v: any) => f(Number(v)) },
    xAxis: { type: 'time', splitNumber: 5, axisLabel: { color: '#999', hideOverlap: true, formatter: { hour: '{HH}:{mm}', minute: '{HH}:{mm}', day: '{MM}-{dd}' } }, splitLine: { show: false } },
    yAxis: { type: 'value', max: p.max, min: 0, axisLabel: { color: '#999', formatter: (v: number) => f(v) }, splitLine: { lineStyle: { color: 'rgba(128,128,128,.15)' } } },
    series: p.series.map(s => ({ name: s.name, type: 'line', showSymbol: false, smooth: true, data: [...s.data].sort((a, b) => a[0] - b[0]), lineStyle: { width: 1.5 }, areaStyle: { opacity: .08 } })),
  }, true)
}
onMounted(() => { chart = echarts.init(el.value!); render(); window.addEventListener('resize', resize) })
onUnmounted(() => { window.removeEventListener('resize', resize); chart?.dispose() })
function resize() { chart?.resize() }
watch(() => p.series, render, { deep: true })
</script>
