import { renderNavbar } from './components/Navbar'
import { renderNotification } from './components/Notification'
import { renderHeader } from './components/Header'
import { renderUploadZone } from './components/UploadZone'
import { renderActionToolbar } from './components/ActionToolbar'
import { renderFileList } from './components/FileList'
import { renderFooter } from './components/Footer'
import type { FileInfo, Notification } from './types'

export function app() {
  return {
    files: [] as FileInfo[],
    selectedFiles: [] as string[],
    isLoading: false,
    isUploading: false,
    isCompressing: false,
    dragActive: false,
    compressOnUpload: false,
    notification: null as Notification | null,

    init() {
      this.render()
      this.fetchFiles()
      setTimeout(() => (window as any).lucide?.createIcons(), 100)
    },

    render() {
      const appEl = document.getElementById('app')
      if (!appEl) return

      appEl.innerHTML = `
        ${renderNavbar()}
        ${renderNotification()}
        <main class="flex-1 max-w-[1600px] mx-auto w-full p-6 md:p-12 space-y-10">
          ${renderHeader()}
          ${renderUploadZone()}
          ${renderActionToolbar()}
          ${renderFileList()}
          ${renderFooter()}
        </main>
      `
    },

    showNotification(message: string, type: 'success' | 'error' = 'success') {
      this.notification = { message, type }
      setTimeout(() => this.notification = null, 3000)
      this.updateNotification()
    },

    updateNotification() {
      const container = document.getElementById('notification-container')
      if (!container) return
      container.outerHTML = renderNotification()
    },

    async fetchFiles() {
      this.isLoading = true
      this.updateFileList()
      try {
        const res = await fetch('/api/files')
        const data = await res.json()
        this.files = data.data || []
        setTimeout(() => (window as any).lucide?.createIcons(), 100)
      } catch (e) {
        this.showNotification('获取列表失败', 'error')
      } finally {
        this.isLoading = false
        this.updateFileList()
      }
    },

    updateFileList() {
      const container = document.getElementById('file-list-container')
      if (!container) return
      container.outerHTML = renderFileList()
    },

    toggleFile(name: string) {
      if (this.selectedFiles.includes(name)) {
        this.selectedFiles = this.selectedFiles.filter(f => f !== name)
      } else {
        this.selectedFiles.push(name)
      }
      this.updateFileList()
      this.updateActionToolbar()
    },

    allSelected() {
      return this.files.length > 0 && this.selectedFiles.length === this.files.length
    },

    toggleAll() {
      if (this.allSelected()) {
        this.selectedFiles = []
      } else {
        this.selectedFiles = this.files.map(f => f.name)
      }
      this.updateFileList()
      this.updateActionToolbar()
    },

    updateActionToolbar() {
      const container = document.getElementById('action-toolbar-container')
      if (!container) return
      container.outerHTML = renderActionToolbar()
    },

    async handleUpload(files: FileList | null) {
      if (!files || files.length === 0) return
      this.isUploading = true
      this.updateUploadZone()
      const formData = new FormData()
      for (let f of files) formData.append('files', f)
      formData.append('compress', String(this.compressOnUpload))

      try {
        const res = await fetch('/api/upload', { method: 'POST', body: formData })
        const data = await res.json()
        this.showNotification(data.message || '上传成功')
        await this.fetchFiles()
      } catch (e) {
        this.showNotification('上传失败', 'error')
      } finally {
        this.isUploading = false
        this.updateUploadZone()
      }
    },

    updateUploadZone() {
      const container = document.getElementById('upload-zone-container')
      if (!container) return
      container.outerHTML = renderUploadZone()
    },

    handleDrop(e: DragEvent) {
      this.dragActive = false
      if (e.dataTransfer?.files) this.handleUpload(e.dataTransfer.files)
    },

    async handleCompress() {
      if (this.selectedFiles.length === 0) return
      this.isCompressing = true
      this.updateActionToolbar()
      try {
        const res = await fetch('/api/compress', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ files: this.selectedFiles })
        })
        const data = await res.json()
        this.showNotification(data.message || '归档成功')
        this.selectedFiles = []
        await this.fetchFiles()
      } catch (e) {
        this.showNotification('归档失败', 'error')
      } finally {
        this.isCompressing = false
        this.updateActionToolbar()
      }
    },

    formatSize(bytes: number): string {
      if (bytes === 0) return '0 B'
      const k = 1024
      const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
      const i = Math.floor(Math.log(bytes) / Math.log(k))
      return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i]
    },

    formatDate(dateStr: string): string {
      const date = new Date(dateStr)
      return date.toLocaleDateString('zh-CN', { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
    },

    toggleCompressOnUpload() {
      this.compressOnUpload = !this.compressOnUpload
      this.updateUploadZone()
    }
  }
}
