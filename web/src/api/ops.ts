// Server management through the agent: operations, uploads, downloads.
import { ApiError, post, requestStepUp } from './http'
import { useAuth } from '../store'

export const op = <T = any>(sid: number, name: string, args: any = {}) => post<T>(`/api/servers/${sid}/ops/${name}`, args)

export function joinPath(dir: string, name: string, sep = '/') {
  if (!dir) return name
  return dir.endsWith(sep) ? dir + name : dir + sep + name
}

export function baseName(p: string) {
  const parts = p.split(/[\\/]/).filter(Boolean)
  return parts[parts.length - 1] || p
}

// download asks for a one-time link and lets the browser stream the file.
export async function download(sid: number, path: string) {
  const r = await post<{ url: string }>(`/api/servers/${sid}/files/download`, { path })
  const a = document.createElement('a')
  a.href = r.url
  a.download = baseName(path)
  document.body.appendChild(a)
  a.click()
  a.remove()
}

// upload streams one file with progress; a 428 triggers re-verification and one retry.
export function upload(sid: number, path: string, file: File, overwrite: boolean, onProgress: (pct: number) => void) {
  return uploadTo(`/api/servers/${sid}/files/upload?path=${encodeURIComponent(path)}${overwrite ? '&overwrite=1' : ''}`, file, onProgress)
}

// uploadTo POSTs a file body to url with progress and step-up retry.
export async function uploadTo(url: string, file: File, onProgress: (pct: number) => void) {
  const send = () => new Promise<{ status: number; body: any }>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', url)
    xhr.setRequestHeader('Authorization', 'Bearer ' + useAuth().token)
    xhr.setRequestHeader('Content-Type', 'application/octet-stream')
    xhr.upload.onprogress = e => { if (e.lengthComputable) onProgress(Math.round(e.loaded * 100 / e.total)) }
    xhr.onload = () => { let b: any = null; try { b = JSON.parse(xhr.responseText) } catch {} resolve({ status: xhr.status, body: b }) }
    xhr.onerror = () => reject(new ApiError(0, '网络错误，上传中断'))
    xhr.send(file)
  })
  let r = await send()
  if (r.status === 428) {
    if (!(await requestStepUp())) throw new ApiError(428, '已取消二次验证')
    r = await send()
  }
  if (r.status >= 400) throw new ApiError(r.status, r.body?.error || '上传失败')
  return r.body
}

export const archiveRe = /\.(zip|tar\.gz|tgz|tar|gz)$/i
