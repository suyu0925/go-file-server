package main

import (
	"archive/zip"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

var serveDir string

const (
	MaxFileCount    = 5
	MaxTotalSize    = 10 * 1024 * 1024
	IPRecordTimeout = 24 * time.Hour
)

type UploadRecord struct {
	TotalSize int64
	FileCount int
	LastUsed  time.Time
}

var (
	ipUploadMap = make(map[string]*UploadRecord)
	mu          sync.RWMutex
)

func init() {
	serveDir = os.Getenv("SERVE_DIR")
	if serveDir == "" {
		serveDir = "./data"
	}
	if err := os.MkdirAll(serveDir, 0755); err != nil {
		log.Fatalf("Failed to create serve directory: %v", err)
	}
}

type ApiResponse struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
}

type FileInfo struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	IsDir   bool      `json:"isDir"`
}

func init() {
	go cleanupExpiredRecords()
}

func cleanupExpiredRecords() {
	ticker := time.NewTicker(1 * time.Hour)
	for range ticker.C {
		mu.Lock()
		now := time.Now()
		for ip, record := range ipUploadMap {
			if now.Sub(record.LastUsed) > IPRecordTimeout {
				delete(ipUploadMap, ip)
			}
		}
		mu.Unlock()
	}
}

func getClientIP(c *gin.Context) string {
	xff := c.GetHeader("X-Forwarded-For")
	if xff != "" {
		parts := strings.Split(xff, ",")
		ip := strings.TrimSpace(parts[0])
		if net.ParseIP(ip) != nil {
			return ip
		}
	}
	xRealIP := c.GetHeader("X-Real-IP")
	if xRealIP != "" {
		if net.ParseIP(xRealIP) != nil {
			return xRealIP
		}
	}
	ip, _, _ := net.SplitHostPort(c.Request.RemoteAddr)
	return ip
}

func GlobalErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("检测到异常: %v", err)
				c.JSON(http.StatusInternalServerError, ApiResponse{
					Code:    http.StatusInternalServerError,
					Message: "服务器内部错误",
					Error:   fmt.Sprintf("%v", err),
				})
				c.Abort()
			}
		}()
		c.Next()
	}
}

func main() {
	if os.Getenv("GIN_MODE") == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.Default()
	r.Use(GlobalErrorHandler())
	r.Use(cors.Default())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "运行中"})
	})

	api := r.Group("/api")
	{
		api.GET("/files", listFiles)
		api.POST("/upload", uploadFiles)
		api.POST("/compress", compressFiles)
	}

	r.StaticFS("/fs", http.Dir(serveDir))

	r.GET("/", func(c *gin.Context) {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.String(http.StatusOK, IndexHTML)
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8207"
	}

	log.Printf("服务已启动，端口: %s", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatal(err)
	}
}

func listFiles(c *gin.Context) {
	files, err := os.ReadDir(serveDir)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{Code: 500, Message: "读取目录失败", Error: err.Error()})
		return
	}
	var result []FileInfo
	for _, f := range files {
		info, _ := f.Info()
		result = append(result, FileInfo{
			Name:    f.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
			IsDir:   f.IsDir(),
		})
	}
	c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "获取成功", Data: result})
}

func uploadFiles(c *gin.Context) {
	clientIP := getClientIP(c)
	compress := c.PostForm("compress") == "true"
	form, err := c.MultipartForm()
	if err != nil {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "表单数据无效"})
		return
	}
	files := form.File["files"]
	if len(files) == 0 {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "未选择文件"})
		return
	}

	var uploadFileCount int
	var uploadTotalSize int64
	if compress && len(files) > 1 {
		uploadFileCount = 1
		for _, file := range files {
			uploadTotalSize += file.Size
		}
	} else {
		uploadFileCount = len(files)
		for _, file := range files {
			uploadTotalSize += file.Size
		}
	}

	mu.RLock()
	record := ipUploadMap[clientIP]
	mu.RUnlock()

	if record != nil {
		if record.FileCount+uploadFileCount > MaxFileCount {
			c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: fmt.Sprintf("超过最大文件数限制：最多%d个文件", MaxFileCount)})
			return
		}
		if record.TotalSize+uploadTotalSize > MaxTotalSize {
			c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: fmt.Sprintf("超过最大大小限制：最多%dMB", MaxTotalSize/1024/1024)})
			return
		}
	}

	if compress && len(files) > 1 {
		zipFileName := fmt.Sprintf("upload_%s.zip", time.Now().Format("20060102150405"))
		zipPath := filepath.Join(serveDir, zipFileName)
		newZipFile, err := os.Create(zipPath)
		if err != nil {
			c.JSON(http.StatusInternalServerError, ApiResponse{Code: 500, Message: "创建压缩包失败", Error: err.Error()})
			return
		}
		defer newZipFile.Close()
		zipWriter := zip.NewWriter(newZipFile)
		defer zipWriter.Close()
		for _, file := range files {
			f, _ := file.Open()
			header := &zip.FileHeader{Name: file.Filename, Method: zip.Deflate}
			writer, _ := zipWriter.CreateHeader(header)
			io.Copy(writer, f)
			f.Close()
		}
		mu.Lock()
		if ipUploadMap[clientIP] == nil {
			ipUploadMap[clientIP] = &UploadRecord{LastUsed: time.Now()}
		}
		ipUploadMap[clientIP].TotalSize += uploadTotalSize
		ipUploadMap[clientIP].FileCount += uploadFileCount
		ipUploadMap[clientIP].LastUsed = time.Now()
		mu.Unlock()
		c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "文件已压缩并上传成功"})
		return
	}

	for _, file := range files {
		dst := filepath.Join(serveDir, filepath.Base(file.Filename))
		c.SaveUploadedFile(file, dst)
	}
	mu.Lock()
	if ipUploadMap[clientIP] == nil {
		ipUploadMap[clientIP] = &UploadRecord{LastUsed: time.Now()}
	}
	ipUploadMap[clientIP].TotalSize += uploadTotalSize
	ipUploadMap[clientIP].FileCount += uploadFileCount
	ipUploadMap[clientIP].LastUsed = time.Now()
	mu.Unlock()
	c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "上传成功"})
}

func compressFiles(c *gin.Context) {
	var req struct {
		Files []string `json:"files"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "请求数据格式错误"})
		return
	}
	zipFileName := fmt.Sprintf("archive_%s.zip", time.Now().Format("20060102150405"))
	zipPath := filepath.Join(serveDir, zipFileName)
	newZipFile, err := os.Create(zipPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{Code: 500, Message: "创建压缩包失败", Error: err.Error()})
		return
	}
	defer newZipFile.Close()
	zipWriter := zip.NewWriter(newZipFile)
	defer zipWriter.Close()
	for _, filename := range req.Files {
		f, err := os.Open(filepath.Join(serveDir, filename))
		if err != nil {
			continue
		}
		info, _ := f.Stat()
		header, _ := zip.FileInfoHeader(info)
		header.Name = filename
		header.Method = zip.Deflate
		writer, _ := zipWriter.CreateHeader(header)
		io.Copy(writer, f)
		f.Close()
	}
	c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "文件已归档成功"})
}

var IndexHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>极简文件服务</title>
    <script src="https://cdn.tailwindcss.com"></script>
    <script defer src="https://unpkg.com/alpinejs@3.x.x/dist/cdn.min.js"></script>
    <script src="https://unpkg.com/lucide@latest"></script>
    <style>
        [x-cloak] { display: none !important; }
        .glass { background: rgba(255, 255, 255, 0.7); backdrop-filter: blur(20px); border: 1px solid rgba(0, 0, 0, 0.05); }
        body { background-color: #F5F5F7; color: #1D1D1F; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif; }
    </style>
</head>
<body x-data="app()" x-init="init()" class="min-h-screen flex flex-col antialiased">
    <!-- Navbar -->
    <nav class="sticky top-0 z-50 glass">
        <div class="max-w-[1600px] mx-auto px-6 h-16 flex items-center justify-between">
            <div class="flex items-center space-x-3">
                <div class="bg-blue-500 p-2 rounded-xl text-white shadow-lg shadow-blue-200">
                    <i data-lucide="folder" class="w-5 h-5"></i>
                </div>
                <h1 class="text-xl font-bold tracking-tight">极简文件服务</h1>
            </div>
            <button @click="fetchFiles()" class="p-2 hover:bg-black/5 rounded-full transition-colors" :class="isLoading ? 'animate-spin' : ''">
                <i data-lucide="refresh-cw" class="w-5 h-5"></i>
            </button>
        </div>
    </nav>

    <!-- Notification -->
    <template x-if="notification">
        <div x-transition class="fixed top-6 left-1/2 -translate-x-1/2 z-[100] px-6 py-3 rounded-2xl shadow-2xl font-semibold text-sm flex items-center space-x-2 border glass"
             :class="notification.type === 'success' ? 'border-green-100 text-green-600' : 'border-red-100 text-red-600'">
            <div class="w-2 h-2 rounded-full" :class="notification.type === 'success' ? 'bg-green-500' : 'bg-red-500'"></div>
            <span x-text="notification.message"></span>
        </div>
    </template>

    <main class="flex-1 max-w-[1600px] mx-auto w-full p-6 md:p-12 space-y-10">
        <header class="space-y-2">
            <h2 class="text-4xl md:text-5xl font-bold tracking-tight">我的文件</h2>
            <p class="text-slate-500 text-lg font-medium">管理、预览和分享您的数字资产</p>
        </header>

        <!-- Upload Zone -->
        <div @dragover.prevent="dragActive = true" @dragleave.prevent="dragActive = false" @drop.prevent="handleDrop($event)"
             @click="$refs.fileInput.click()"
             class="relative group cursor-pointer transition-all duration-500 rounded-[2.5rem] border-2 border-dashed flex flex-col items-center justify-center p-12 space-y-6"
             :class="dragActive ? 'border-blue-500 bg-blue-50/50 scale-[1.01]' : 'border-black/[0.05] hover:border-black/[0.1] bg-white/50'">
            
            <input type="file" x-ref="fileInput" multiple class="hidden" @change="handleUpload($event.target.files); $event.target.value = ''">
            
            <div class="w-20 h-20 bg-blue-500/10 rounded-[2rem] flex items-center justify-center group-hover:scale-110 transition-transform duration-500 pointer-events-none">
                <i data-lucide="upload-cloud" class="w-10 h-10 text-blue-500"></i>
            </div>
            <div class="text-center space-y-2 pointer-events-none">
                <p class="text-2xl font-bold tracking-tight" x-text="isUploading ? '正在上传...' : '点击或拖拽文件到此处'"></p>
                <p class="text-slate-400 font-medium">支持单文件或多文件上传</p>
            </div>

            <!-- Compress Toggle -->
            <div class="flex items-center space-x-3 bg-white px-5 py-3 rounded-2xl shadow-sm border border-black/[0.05] hover:shadow-md transition-shadow relative z-10"
                 @click.stop="compressOnUpload = !compressOnUpload">
                <div class="w-5 h-5 rounded flex items-center justify-center transition-colors duration-200 pointer-events-none"
                     :class="compressOnUpload ? 'bg-blue-500 text-white' : 'bg-white border border-slate-300'">
                    <i data-lucide="check" class="w-3 h-3" x-show="compressOnUpload"></i>
                </div>
                <span class="text-sm font-medium pointer-events-none">上传多个文件时自动压缩为 ZIP</span>
            </div>
        </div>

        <!-- Action Toolbar -->
        <div x-show="selectedFiles.length > 0" x-transition
             class="fixed bottom-10 left-1/2 -translate-x-1/2 z-50 glass px-6 py-4 rounded-full shadow-2xl flex items-center space-x-6 min-w-[300px]">
            <div class="flex items-center space-x-2 border-r border-black/[0.05] pr-6">
                <span class="text-sm font-semibold">已选 <span x-text="selectedFiles.length"></span> 项</span>
                <button @click="selectedFiles = []" class="text-xs text-blue-500 font-bold hover:underline">取消</button>
            </div>
            <button @click="handleCompress()" :disabled="isCompressing"
                    class="bg-blue-500 text-white px-6 py-2 rounded-full text-sm font-semibold flex items-center space-x-2 shadow-lg shadow-blue-100 disabled:opacity-50 hover:bg-blue-600 transition-all">
                <i data-lucide="file-archive" class="w-4 h-4" x-show="!isCompressing"></i>
                <i data-lucide="refresh-cw" class="w-4 h-4 animate-spin" x-show="isCompressing"></i>
                <span>压缩并归档</span>
            </button>
        </div>

        <!-- File List -->
        <div class="glass rounded-[2.5rem] overflow-hidden">
            <div class="overflow-x-hidden">
                <table class="w-full text-left border-collapse table-fixed">
                    <thead>
                        <tr class="border-bottom border-black/[0.05] text-slate-400 text-xs font-bold uppercase tracking-widest">
                            <th class="px-4 md:px-8 py-6 w-12 md:w-20">
                                <div class="w-5 h-5 rounded border border-slate-300 flex items-center justify-center cursor-pointer"
                                     @click="toggleAll()">
                                    <div class="w-3 h-3 rounded-sm transition-colors" :class="allSelected() ? 'bg-blue-500' : ''"></div>
                                </div>
                            </th>
                            <th class="px-2 md:px-4 py-6">文件名</th>
                            <th class="px-4 py-6 w-24 hidden md:table-cell">大小</th>
                            <th class="px-4 py-6 w-40 hidden lg:table-cell">修改时间</th>
                            <th class="px-4 md:px-8 py-6 w-24 md:w-32 text-right">操作</th>
                        </tr>
                    </thead>
                    <tbody class="divide-y divide-black/[0.03]">
                        <template x-if="isLoading">
                            <template x-for="i in 3">
                                <tr>
                                    <td class="px-4 md:px-8 py-6"><div class="w-5 h-5 bg-slate-100 rounded animate-pulse"></div></td>
                                    <td class="px-2 md:px-4 py-6"><div class="h-6 bg-slate-100 rounded w-full animate-pulse"></div></td>
                                    <td class="px-4 py-6 hidden md:table-cell"><div class="h-6 bg-slate-100 rounded w-16 animate-pulse"></div></td>
                                    <td class="px-4 py-6 hidden lg:table-cell"><div class="h-6 bg-slate-100 rounded w-32 animate-pulse"></div></td>
                                    <td class="px-4 md:px-8 py-6"><div class="h-10 bg-slate-100 rounded-full w-16 md:w-24 ml-auto animate-pulse"></div></td>
                                </tr>
                            </template>
                        </template>
                        <template x-if="!isLoading && files.length === 0">
                            <tr>
                                <td colspan="5" class="px-8 py-20 text-center">
                                    <div class="flex flex-col items-center space-y-4 text-slate-400">
                                        <i data-lucide="inbox" class="w-12 h-12 opacity-20"></i>
                                        <p class="text-lg font-medium">暂无文件</p>
                                    </div>
                                </td>
                            </tr>
                        </template>
                        <template x-for="file in files" :key="file.name">
                            <tr class="group hover:bg-black/[0.01] transition-colors">
                                <td class="px-4 md:px-8 py-6">
                                    <div class="w-5 h-5 rounded border cursor-pointer flex items-center justify-center transition-colors"
                                         :class="selectedFiles.includes(file.name) ? 'bg-blue-500 border-blue-500' : 'border-slate-300 bg-white'"
                                         @click="toggleFile(file.name)">
                                        <i data-lucide="check" class="w-3 h-3 text-white" x-show="selectedFiles.includes(file.name)"></i>
                                    </div>
                                </td>
                                <td class="px-2 md:px-4 py-6 overflow-hidden">
                                    <div class="flex items-center space-x-2 md:space-x-3">
                                        <div class="p-2 bg-slate-100 rounded-lg text-slate-500 group-hover:bg-white group-hover:shadow-sm transition-all flex-shrink-0">
                                            <i data-lucide="file-text" class="w-4 h-4"></i>
                                        </div>
                                        <span class="font-semibold truncate w-full" x-text="file.name"></span>
                                    </div>
                                </td>
                                <td class="px-4 py-6 hidden md:table-cell text-slate-500 font-medium text-sm" x-text="formatSize(file.size)"></td>
                                <td class="px-4 py-6 hidden lg:table-cell text-slate-400 text-sm font-medium" x-text="formatDate(file.modTime)"></td>
                                <td class="px-4 md:px-8 py-6 text-right">
                                    <div class="flex items-center justify-end space-x-1 md:space-x-2">
                                        <a :href="'/fs/' + file.name" target="_blank" class="p-2 hover:bg-blue-50 text-blue-500 rounded-full transition-colors" title="预览">
                                            <i data-lucide="eye" class="w-4 h-4"></i>
                                        </a>
                                        <a :href="'/fs/' + file.name" :download="file.name" class="p-2 hover:bg-blue-50 text-blue-500 rounded-full transition-colors" title="下载">
                                            <i data-lucide="download" class="w-4 h-4"></i>
                                        </a>
                                    </div>
                                </td>
                            </tr>
                        </template>
                    </tbody>
                </table>
            </div>
        </div>

        <footer class="pt-10 pb-20 border-t border-black/[0.05] flex flex-col md:flex-row items-center justify-center text-slate-400 text-sm font-medium space-y-4 md:space-y-0">
            <div class="flex items-center space-x-2">
                <span>&copy; 2024</span>
                <span class="w-1 h-1 rounded-full bg-slate-300"></span>
                <span>极简文件服务</span>
            </div>
        </footer>
    </main>

    <script>
        function app() {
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
                    this.fetchFiles();
                    setTimeout(() => lucide.createIcons(), 100);
                },

                showNotification(message, type = 'success') {
                    this.notification = { message, type };
                    setTimeout(() => this.notification = null, 3000);
                },

                async fetchFiles() {
                    this.isLoading = true;
                    try {
                        const res = await fetch('/api/files');
                        const data = await res.json();
                        this.files = data.data || [];
                        this.$nextTick(() => lucide.createIcons());
                    } catch (e) {
                        this.showNotification('获取列表失败', 'error');
                    } finally {
                        this.isLoading = false;
                    }
                },

                toggleFile(name) {
                    if (this.selectedFiles.includes(name)) {
                        this.selectedFiles = this.selectedFiles.filter(f => f !== name);
                    } else {
                        this.selectedFiles.push(name);
                    }
                },

                allSelected() {
                    return this.files.length > 0 && this.selectedFiles.length === this.files.length;
                },

                toggleAll() {
                    if (this.allSelected()) {
                        this.selectedFiles = [];
                    } else {
                        this.selectedFiles = this.files.map(f => f.name);
                    }
                },

                async handleUpload(files) {
                    if (!files || files.length === 0) return;
                    this.isUploading = true;
                    const formData = new FormData();
                    for (let f of files) formData.append('files', f);
                    formData.append('compress', this.compressOnUpload);

                    try {
                        const res = await fetch('/api/upload', { method: 'POST', body: formData });
                        const data = await res.json();
                        this.showNotification(data.message || '上传成功');
                        await this.fetchFiles();
                    } catch (e) {
                        this.showNotification('上传失败', 'error');
                    } finally {
                        this.isUploading = false;
                    }
                },

                handleDrop(e) {
                    this.dragActive = false;
                    if (e.dataTransfer.files) this.handleUpload(e.dataTransfer.files);
                },

                async handleCompress() {
                    if (this.selectedFiles.length === 0) return;
                    this.isCompressing = true;
                    try {
                        const res = await fetch('/api/compress', {
                            method: 'POST',
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify({ files: this.selectedFiles })
                        });
                        const data = await res.json();
                        this.showNotification(data.message || '归档成功');
                        this.selectedFiles = [];
                        await this.fetchFiles();
                    } catch (e) {
                        this.showNotification('归档失败', 'error');
                    } finally {
                        this.isCompressing = false;
                    }
                },

                formatSize(bytes) {
                    if (bytes === 0) return '0 B';
                    const k = 1024;
                    const sizes = ['B', 'KB', 'MB', 'GB', 'TB'];
                    const i = Math.floor(Math.log(bytes) / Math.log(k));
                    return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
                },

                formatDate(dateStr) {
                    const date = new Date(dateStr);
                    return date.toLocaleDateString('zh-CN', { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
                }
            }
        }
    </script>
</body>
</html>`
