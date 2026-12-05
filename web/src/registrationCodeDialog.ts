import { h, ref } from 'vue'
import { ElButton, ElMessage, ElMessageBox } from 'element-plus'

export async function showRegistrationCode(code: string) {
  const codeElement = ref<HTMLElement | null>(null)

  async function copyCode() {
    if (navigator.clipboard) {
      try {
        await navigator.clipboard.writeText(code)
        ElMessage.success('注册码已复制')
        return
      } catch {
        // Clipboard access can be denied even when the API is available.
      }
    }

    const selection = window.getSelection()
    if (selection && codeElement.value) {
      const range = document.createRange()
      range.selectNodeContents(codeElement.value)
      selection.removeAllRanges()
      selection.addRange(range)
      try {
        // Browsers may still support this on HTTP pages.
        if (document.execCommand('copy')) {
          selection.removeAllRanges()
          ElMessage.success('注册码已复制')
          return
        }
      } catch {
        // Leave the code selected for manual copying.
      }
    }
    ElMessage.warning('复制失败，请手动复制注册码')
  }

  try {
    await ElMessageBox.alert(
      () => h('div', { style: { display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: '12px' } }, [
        h('code', { ref: codeElement }, code),
        h(ElButton, { size: 'small', onClick: copyCode }, () => '复制注册码'),
      ]),
      '注册码仅显示一次，有效期 24 小时',
    )
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') throw error
  }
}
