import { onMounted, onUnmounted } from 'vue'

// usePolling runs fn now and every ms while the tab is visible. Hidden tabs
// stop polling (no wasted API calls) and refresh immediately when shown again.
export function usePolling(fn: () => any, ms: number) {
  let timer: any = null
  const tick = () => { if (!document.hidden) fn() }
  const onVis = () => { if (!document.hidden) fn() }
  onMounted(() => { fn(); timer = setInterval(tick, ms); document.addEventListener('visibilitychange', onVis) })
  onUnmounted(() => { clearInterval(timer); document.removeEventListener('visibilitychange', onVis) })
}
