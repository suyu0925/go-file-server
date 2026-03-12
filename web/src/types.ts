export interface FileInfo {
  name: string
  size: number
  modTime: string
  isDir: boolean
}

export interface Notification {
  message: string
  type: 'success' | 'error'
}

export interface ApiResponse {
  code: number
  message: string
  data?: FileInfo[]
  error?: string
}
