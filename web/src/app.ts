import type { FileInfo, Notification } from './types'

// Define the app function that Alpine.js will call
declare global {
  interface Window {
    app: () => AlpineApp;
  }
}

interface AlpineApp {
  files: FileInfo[];
  selectedFiles: string[];
  isLoading: boolean;
  isUploading: boolean;
  isCompressing: boolean;
  dragActive: boolean;
  compressOnUpload: boolean;
  notification: Notification | null;
  $nextTick?(callback: () => void): void;
  init(): void;
  showNotification(message: string, type?: 'success' | 'error'): void;
  fetchFiles(): Promise<void>;
  toggleFile(name: string): void;
  allSelected(): boolean;
  toggleAll(): void;
  handleUpload(files: FileList | null): Promise<void>;
  handleDrop(e: DragEvent): void;
  handleCompress(): Promise<void>;
  formatSize(bytes: number): string;
  formatDate(dateStr: string): string;
}

export function app(): AlpineApp {
  return {
    files: [],
    selectedFiles: [],
    isLoading: false,
    isUploading: false,
    isCompressing: false,
    dragActive: false,
    compressOnUpload: false,
    notification: null,

    init() {
      this.fetchFiles()
      // Re-initialize icons after Alpine renders
      if (this.$nextTick) {
        this.$nextTick(() => {
          setTimeout(() => (window as any).lucide?.createIcons(), 100)
        })
      } else {
        setTimeout(() => (window as any).lucide?.createIcons(), 100)
      }
    },

    showNotification(message: string, type: 'success' | 'error' = 'success') {
      this.notification = { message, type }
      setTimeout(() => this.notification = null, 3000)
    },

    async fetchFiles() {
      this.isLoading = true
      try {
        const res = await fetch('/api/files')
        const data = await res.json()
        this.files = data.data || []
        if (this.$nextTick) {
          this.$nextTick(() => {
            setTimeout(() => (window as any).lucide?.createIcons(), 100)
          })
        } else {
          setTimeout(() => (window as any).lucide?.createIcons(), 100)
        }
      } catch (e) {
        this.showNotification('获取列表失败', 'error')
      } finally {
        this.isLoading = false
      }
    },

    toggleFile(name: string) {
      if (this.selectedFiles.includes(name)) {
        this.selectedFiles = this.selectedFiles.filter(f => f !== name)
      } else {
        this.selectedFiles.push(name)
      }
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
    },

    async handleUpload(files: FileList | null) {
      if (!files || files.length === 0) return
      this.isUploading = true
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
      }
    },

    handleDrop(e: DragEvent) {
      this.dragActive = false
      if (e.dataTransfer?.files) this.handleUpload(e.dataTransfer.files)
    },

    async handleCompress() {
      if (this.selectedFiles.length === 0) return
      this.isCompressing = true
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
    }
  }
}

// Expose to window for Alpine.js
window.app = app;
