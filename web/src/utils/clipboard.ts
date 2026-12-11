import { Toast } from '@douyinfe/semi-ui';

/**
 * Copy text to system clipboard with automatic fallback for non-HTTPS (HTTP) origins
 * where navigator.clipboard is unavailable or blocked by browser security policies.
 */
export async function copyToClipboard(text: string, successMsg = '已复制到剪贴板'): Promise<boolean> {
  if (!text) {
    Toast.warning('无可复制内容');
    return false;
  }

  let copied = false;

  if (typeof window !== 'undefined' && window.isSecureContext && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      copied = true;
    } catch {
      copied = false;
    }
  }

  if (!copied && typeof document !== 'undefined') {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.top = '-9999px';
    ta.style.left = '-9999px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    try {
      ta.focus();
      ta.select();
      ta.setSelectionRange(0, text.length);
      copied = document.execCommand('copy');
    } catch {
      copied = false;
    } finally {
      document.body.removeChild(ta);
    }
  }

  if (copied) {
    if (successMsg) Toast.success(successMsg);
  } else {
    Toast.error('自动复制失败，请手动选中复制');
  }
  return copied;
}
