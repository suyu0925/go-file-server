package main

import (
	"archive/zip"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var serveDir string
var jwtSecret = []byte("your-secret-key-change-in-production")

type User struct {
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
}

type UserStore struct {
	sync.RWMutex
	users map[string]*User
}

var userStore = &UserStore{
	users: make(map[string]*User),
}

type Claims struct {
	Username string `json:"username"`
	jwt.RegisteredClaims
}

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

func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, ApiResponse{Code: 401, Message: "请先登录"})
			c.Abort()
			return
		}
		tokenString := strings.TrimPrefix(authHeader, "Bearer ")
		if tokenString == authHeader {
			c.JSON(http.StatusUnauthorized, ApiResponse{Code: 401, Message: "无效的认证格式"})
			c.Abort()
			return
		}
		token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
			return jwtSecret, nil
		})
		if err != nil || !token.Valid {
			c.JSON(http.StatusUnauthorized, ApiResponse{Code: 401, Message: "登录已过期，请重新登录"})
			c.Abort()
			return
		}
		claims, ok := token.Claims.(*Claims)
		if !ok {
			c.JSON(http.StatusUnauthorized, ApiResponse{Code: 401, Message: "无效的认证信息"})
			c.Abort()
			return
		}
		c.Set("username", claims.Username)
		c.Next()
	}
}

func getUserDir(username string) string {
	userDir := filepath.Join(serveDir, username)
	os.MkdirAll(userDir, 0755)
	return userDir
}

func hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func checkPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

func generateToken(username string) (string, error) {
	claims := &Claims{
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret)
}

func main() {
	if os.Getenv("GIN_MODE") == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.Default()
	r.Use(GlobalErrorHandler())
	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"*"},
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "运行中"})
	})

	auth := r.Group("/api/auth")
	{
		auth.POST("/register", register)
		auth.POST("/login", login)
	}

	api := r.Group("/api")
	api.Use(AuthMiddleware())
	{
		api.GET("/files", listFiles)
		api.POST("/upload", uploadFiles)
		api.POST("/compress", compressFiles)
		api.DELETE("/files/:filename", deleteFile)
	}

	r.GET("/fs/:username/*filename", serveFile)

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

func register(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "请求数据格式错误"})
		return
	}
	if req.Username == "" || req.Password == "" {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "用户名和密码不能为空"})
		return
	}
	if len(req.Username) < 3 || len(req.Username) > 20 {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "用户名长度需在3-20个字符之间"})
		return
	}
	if len(req.Password) < 6 {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "密码长度至少6个字符"})
		return
	}

	userStore.Lock()
	defer userStore.Unlock()

	if _, exists := userStore.users[req.Username]; exists {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "用户名已存在"})
		return
	}

	hashedPassword, err := hashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{Code: 500, Message: "密码加密失败"})
		return
	}

	userStore.users[req.Username] = &User{
		Username:     req.Username,
		PasswordHash: hashedPassword,
		CreatedAt:    time.Now(),
	}

	token, err := generateToken(req.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{Code: 500, Message: "生成令牌失败"})
		return
	}

	c.JSON(http.StatusOK, ApiResponse{
		Code:    200,
		Message: "注册成功",
		Data:    gin.H{"token": token, "username": req.Username},
	})
}

func login(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "请求数据格式错误"})
		return
	}

	userStore.RLock()
	user, exists := userStore.users[req.Username]
	userStore.RUnlock()

	if !exists || !checkPasswordHash(req.Password, user.PasswordHash) {
		c.JSON(http.StatusUnauthorized, ApiResponse{Code: 401, Message: "用户名或密码错误"})
		return
	}

	token, err := generateToken(req.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{Code: 500, Message: "生成令牌失败"})
		return
	}

	c.JSON(http.StatusOK, ApiResponse{
		Code:    200,
		Message: "登录成功",
		Data:    gin.H{"token": token, "username": req.Username},
	})
}

func listFiles(c *gin.Context) {
	username := c.GetString("username")
	userDir := getUserDir(username)

	files, err := os.ReadDir(userDir)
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
	username := c.GetString("username")
	userDir := getUserDir(username)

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

	if compress && len(files) > 1 {
		zipFileName := fmt.Sprintf("upload_%s.zip", time.Now().Format("20060102150405"))
		zipPath := filepath.Join(userDir, zipFileName)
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
		c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "文件已压缩并上传成功"})
		return
	}

	for _, file := range files {
		dst := filepath.Join(userDir, filepath.Base(file.Filename))
		c.SaveUploadedFile(file, dst)
	}
	c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "上传成功"})
}

func compressFiles(c *gin.Context) {
	username := c.GetString("username")
	userDir := getUserDir(username)

	var req struct {
		Files []string `json:"files"`
	}
	if err := c.BindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ApiResponse{Code: 400, Message: "请求数据格式错误"})
		return
	}
	zipFileName := fmt.Sprintf("archive_%s.zip", time.Now().Format("20060102150405"))
	zipPath := filepath.Join(userDir, zipFileName)
	newZipFile, err := os.Create(zipPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{Code: 500, Message: "创建压缩包失败", Error: err.Error()})
		return
	}
	defer newZipFile.Close()
	zipWriter := zip.NewWriter(newZipFile)
	defer zipWriter.Close()
	for _, filename := range req.Files {
		f, err := os.Open(filepath.Join(userDir, filepath.Base(filename)))
		if err != nil {
			continue
		}
		info, _ := f.Stat()
		header, _ := zip.FileInfoHeader(info)
		header.Name = filepath.Base(filename)
		header.Method = zip.Deflate
		writer, _ := zipWriter.CreateHeader(header)
		io.Copy(writer, f)
		f.Close()
	}
	c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "文件已归档成功"})
}

func deleteFile(c *gin.Context) {
	username := c.GetString("username")
	userDir := getUserDir(username)
	filename := c.Param("filename")

	filePath := filepath.Join(userDir, filepath.Base(filename))
	if err := os.Remove(filePath); err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{Code: 500, Message: "删除失败", Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "删除成功"})
}

func serveFile(c *gin.Context) {
	username := c.Param("username")
	filename := c.Param("filename")

	tokenString := c.Query("token")
	if tokenString == "" {
		c.JSON(http.StatusUnauthorized, ApiResponse{Code: 401, Message: "缺少认证令牌"})
		return
	}

	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		return jwtSecret, nil
	})
	if err != nil || !token.Valid {
		c.JSON(http.StatusUnauthorized, ApiResponse{Code: 401, Message: "无效的认证令牌"})
		return
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || claims.Username != username {
		c.JSON(http.StatusForbidden, ApiResponse{Code: 403, Message: "无权访问此文件"})
		return
	}

	userDir := getUserDir(username)
	filePath := filepath.Join(userDir, filename)

	http.ServeFile(c.Writer, c.Request, filePath)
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
    <!-- Auth Screen -->
    <template x-if="!isLoggedIn">
        <div class="min-h-screen flex items-center justify-center p-6">
            <div class="w-full max-w-md">
                <div class="glass rounded-[2.5rem] p-10 space-y-8">
                    <div class="text-center space-y-3">
                        <div class="inline-flex bg-blue-500 p-3 rounded-2xl text-white shadow-lg shadow-blue-200">
                            <i data-lucide="folder" class="w-8 h-8"></i>
                        </div>
                        <h1 class="text-3xl font-bold tracking-tight">极简文件服务</h1>
                        <p class="text-slate-500" x-text="isRegisterMode ? '创建新账户' : '登录您的账户'"></p>
                    </div>

                    <form @submit.prevent="handleAuth()" class="space-y-5">
                        <div class="space-y-2">
                            <label class="text-sm font-semibold text-slate-600">用户名</label>
                            <input type="text" x-model="authForm.username" required
                                   class="w-full px-5 py-4 rounded-2xl border border-black/[0.05] bg-white/50 focus:outline-none focus:ring-2 focus:ring-blue-500/20 focus:border-blue-500 transition-all"
                                   placeholder="请输入用户名">
                        </div>
                        <div class="space-y-2">
                            <label class="text-sm font-semibold text-slate-600">密码</label>
                            <input type="password" x-model="authForm.password" required
                                   class="w-full px-5 py-4 rounded-2xl border border-black/[0.05] bg-white/50 focus:outline-none focus:ring-2 focus:ring-blue-500/20 focus:border-blue-500 transition-all"
                                   placeholder="请输入密码">
                        </div>
                        <button type="submit" :disabled="isAuthLoading"
                                class="w-full bg-blue-500 text-white py-4 rounded-2xl font-semibold text-lg shadow-lg shadow-blue-100 hover:bg-blue-600 disabled:opacity-50 transition-all flex items-center justify-center space-x-2">
                            <i data-lucide="refresh-cw" class="w-5 h-5 animate-spin" x-show="isAuthLoading"></i>
                            <span x-text="isRegisterMode ? '注册' : '登录'"></span>
                        </button>
                    </form>

                    <div class="text-center">
                        <button @click="isRegisterMode = !isRegisterMode" class="text-blue-500 font-semibold hover:underline">
                            <span x-text="isRegisterMode ? '已有账户？立即登录' : '没有账户？立即注册'"></span>
                        </button>
                    </div>
                </div>
            </div>
        </div>
    </template>

    <!-- Main App -->
    <template x-if="isLoggedIn">
        <div>
            <!-- Navbar -->
            <nav class="sticky top-0 z-50 glass">
                <div class="max-w-[1600px] mx-auto px-6 h-16 flex items-center justify-between">
                    <div class="flex items-center space-x-3">
                        <div class="bg-blue-500 p-2 rounded-xl text-white shadow-lg shadow-blue-200">
                            <i data-lucide="folder" class="w-5 h-5"></i>
                        </div>
                        <h1 class="text-xl font-bold tracking-tight">极简文件服务</h1>
                    </div>
                    <div class="flex items-center space-x-4">
                        <div class="flex items-center space-x-2 text-sm font-medium text-slate-600">
                            <i data-lucide="user" class="w-4 h-4"></i>
                            <span x-text="username"></span>
                        </div>
                        <button @click="fetchFiles()" class="p-2 hover:bg-black/5 rounded-full transition-colors" :class="isLoading ? 'animate-spin' : ''">
                            <i data-lucide="refresh-cw" class="w-5 h-5"></i>
                        </button>
                        <button @click="logout()" class="p-2 hover:bg-red-50 text-red-500 rounded-full transition-colors" title="退出登录">
                            <i data-lucide="log-out" class="w-5 h-5"></i>
                        </button>
                    </div>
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
                    <button @click="handleDelete()" :disabled="isDeleting"
                            class="bg-red-500 text-white px-6 py-2 rounded-full text-sm font-semibold flex items-center space-x-2 shadow-lg shadow-red-100 disabled:opacity-50 hover:bg-red-600 transition-all">
                        <i data-lucide="trash-2" class="w-4 h-4" x-show="!isDeleting"></i>
                        <i data-lucide="refresh-cw" class="w-4 h-4 animate-spin" x-show="isDeleting"></i>
                        <span>删除</span>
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
                                                <a :href="getFileUrl(file.name)" target="_blank" class="p-2 hover:bg-blue-50 text-blue-500 rounded-full transition-colors" title="预览">
                                                    <i data-lucide="eye" class="w-4 h-4"></i>
                                                </a>
                                                <a :href="getFileUrl(file.name)" :download="file.name" class="p-2 hover:bg-blue-50 text-blue-500 rounded-full transition-colors" title="下载">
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
        </div>
    </template>

    <script>
        function app() {
            return {
                isLoggedIn: false,
                username: '',
                token: '',
                isRegisterMode: false,
                authForm: { username: '', password: '' },
                isAuthLoading: false,
                files: [],
                selectedFiles: [],
                isLoading: false,
                isUploading: false,
                isCompressing: false,
                isDeleting: false,
                dragActive: false,
                compressOnUpload: false,
                notification: null,

                init() {
                    const token = localStorage.getItem('token');
                    const username = localStorage.getItem('username');
                    if (token && username) {
                        this.token = token;
                        this.username = username;
                        this.isLoggedIn = true;
                    }
                    setTimeout(() => lucide.createIcons(), 100);
                },

                showNotification(message, type = 'success') {
                    this.notification = { message, type };
                    setTimeout(() => this.notification = null, 3000);
                },

                async handleAuth() {
                    this.isAuthLoading = true;
                    const endpoint = this.isRegisterMode ? '/api/auth/register' : '/api/auth/login';
                    try {
                        const res = await fetch(endpoint, {
                            method: 'POST',
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify(this.authForm)
                        });
                        const data = await res.json();
                        if (data.code === 200) {
                            this.token = data.data.token;
                            this.username = data.data.username;
                            localStorage.setItem('token', this.token);
                            localStorage.setItem('username', this.username);
                            this.isLoggedIn = true;
                            this.authForm = { username: '', password: '' };
                            this.showNotification(data.message);
                            this.$nextTick(() => {
                                this.fetchFiles();
                                lucide.createIcons();
                            });
                        } else {
                            this.showNotification(data.message || '操作失败', 'error');
                        }
                    } catch (e) {
                        this.showNotification('网络错误', 'error');
                    } finally {
                        this.isAuthLoading = false;
                    }
                },

                logout() {
                    this.isLoggedIn = false;
                    this.token = '';
                    this.username = '';
                    this.files = [];
                    localStorage.removeItem('token');
                    localStorage.removeItem('username');
                    this.showNotification('已退出登录');
                    setTimeout(() => lucide.createIcons(), 100);
                },

                authFetch(url, options = {}) {
                    return fetch(url, {
                        ...options,
                        headers: {
                            ...options.headers,
                            'Authorization': 'Bearer ' + this.token
                        }
                    });
                },

                getFileUrl(filename) {
                    return '/fs/' + encodeURIComponent(this.username) + '/' + encodeURIComponent(filename) + '?token=' + encodeURIComponent(this.token);
                },

                async fetchFiles() {
                    this.isLoading = true;
                    try {
                        const res = await this.authFetch('/api/files');
                        const data = await res.json();
                        if (data.code === 401) {
                            this.logout();
                            return;
                        }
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
                        const res = await this.authFetch('/api/upload', { method: 'POST', body: formData });
                        const data = await res.json();
                        if (data.code === 401) {
                            this.logout();
                            return;
                        }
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
                        const res = await this.authFetch('/api/compress', {
                            method: 'POST',
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify({ files: this.selectedFiles })
                        });
                        const data = await res.json();
                        if (data.code === 401) {
                            this.logout();
                            return;
                        }
                        this.showNotification(data.message || '归档成功');
                        this.selectedFiles = [];
                        await this.fetchFiles();
                    } catch (e) {
                        this.showNotification('归档失败', 'error');
                    } finally {
                        this.isCompressing = false;
                    }
                },

                async handleDelete() {
                    if (this.selectedFiles.length === 0) return;
                    if (!confirm('确定要删除选中的 ' + this.selectedFiles.length + ' 个文件吗？')) return;
                    this.isDeleting = true;
                    try {
                        let failed = 0;
                        for (const filename of this.selectedFiles) {
                            const res = await this.authFetch('/api/files/' + encodeURIComponent(filename), { method: 'DELETE' });
                            const data = await res.json();
                            if (data.code !== 200) failed++;
                        }
                        if (failed > 0) {
                            this.showNotification(failed + ' 个文件删除失败', 'error');
                        } else {
                            this.showNotification('删除成功');
                        }
                        this.selectedFiles = [];
                        await this.fetchFiles();
                    } catch (e) {
                        this.showNotification('删除失败', 'error');
                    } finally {
                        this.isDeleting = false;
                    }
                },

                formatSize(bytes) {
                    if (bytes === 0) return '0 B';
                    const k = 1024;
                    const sizes = ['B', 'KB', 'MB', 'GB'];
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
