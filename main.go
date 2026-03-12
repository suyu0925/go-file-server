package main

import (
	"archive/zip"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

var (
	serveDir  string
	db        *gorm.DB
	jwtSecret []byte
)

// User 用户模型
type User struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Username  string    `gorm:"uniqueIndex;not null" json:"username"`
	Password  string    `gorm:"not null" json:"-"`
	CreatedAt time.Time `json:"createdAt"`
}

// Claims JWT Claims
type Claims struct {
	UserID   uint   `json:"userId"`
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

	// 初始化 JWT Secret
	jwtSecretStr := os.Getenv("JWT_SECRET")
	if jwtSecretStr == "" {
		// 生成随机密钥
		secret := make([]byte, 32)
		rand.Read(secret)
		jwtSecret = secret
		log.Println("Warning: Using random JWT secret. Set JWT_SECRET env var for persistence.")
	} else {
		jwtSecret = []byte(jwtSecretStr)
	}

	// 初始化数据库
	initDB()
}

func initDB() {
	var err error
	db, err = gorm.Open(sqlite.Open(filepath.Join(serveDir, "users.db")), &gorm.Config{})
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	// 自动迁移
	if err := db.AutoMigrate(&User{}); err != nil {
		log.Fatalf("Failed to migrate database: %v", err)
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

// AuthRequest 登录/注册请求
type AuthRequest struct {
	Username string `json:"username" binding:"required,min=3,max=32"`
	Password string `json:"password" binding:"required,min=6,max=128"`
}

// AuthResponse 登录响应
type AuthResponse struct {
	Token    string `json:"token"`
	Username string `json:"username"`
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

// AuthMiddleware JWT认证中间件
func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, ApiResponse{
				Code:    http.StatusUnauthorized,
				Message: "未登录",
				Error:   "缺少认证信息",
			})
			c.Abort()
			return
		}

		// 提取 Bearer token
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.JSON(http.StatusUnauthorized, ApiResponse{
				Code:    http.StatusUnauthorized,
				Message: "认证格式错误",
				Error:   "Authorization header must be Bearer {token}",
			})
			c.Abort()
			return
		}

		tokenStr := parts[1]
		claims := &Claims{}
		token, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (interface{}, error) {
			return jwtSecret, nil
		})

		if err != nil || !token.Valid {
			c.JSON(http.StatusUnauthorized, ApiResponse{
				Code:    http.StatusUnauthorized,
				Message: "登录已过期",
				Error:   "无效的token",
			})
			c.Abort()
			return
		}

		// 将用户信息存入上下文
		c.Set("userId", claims.UserID)
		c.Set("username", claims.Username)
		c.Next()
	}
}

// getUserDir 获取用户专属目录
func getUserDir(username string) string {
	// 使用 base64 编码用户名作为目录名，避免特殊字符问题
	dirName := base64.URLEncoding.EncodeToString([]byte(username))
	userDir := filepath.Join(serveDir, "users", dirName)
	os.MkdirAll(userDir, 0755)
	return userDir
}

// generateToken 生成 JWT Token
func generateToken(user *User) (string, error) {
	claims := Claims{
		UserID:   user.ID,
		Username: user.Username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(7 * 24 * time.Hour)), // 7天过期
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
	
	// 配置 CORS，允许携带认证信息
	corsConfig := cors.DefaultConfig()
	corsConfig.AllowOrigins = []string{"*"}
	corsConfig.AllowHeaders = []string{"Origin", "Content-Type", "Accept", "Authorization"}
	r.Use(cors.New(corsConfig))

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "运行中"})
	})

	// 认证相关接口（公开）
	auth := r.Group("/api/auth")
	{
		auth.POST("/register", register)
		auth.POST("/login", login)
	}

	// 需要认证的文件操作接口
	api := r.Group("/api")
	api.Use(AuthMiddleware())
	{
		api.GET("/files", listFiles)
		api.POST("/upload", uploadFiles)
		api.POST("/compress", compressFiles)
		api.GET("/me", getCurrentUser)
	}

	// 静态文件服务（需要认证）
	r.GET("/fs/*filepath", AuthMiddleware(), serveFile)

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

// register 用户注册
func register(c *gin.Context) {
	var req AuthRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ApiResponse{
			Code:    http.StatusBadRequest,
			Message: "请求参数错误",
			Error:   err.Error(),
		})
		return
	}

	// 检查用户名是否已存在
	var existingUser User
	if result := db.Where("username = ?", req.Username).First(&existingUser); result.Error == nil {
		c.JSON(http.StatusConflict, ApiResponse{
			Code:    http.StatusConflict,
			Message: "注册失败",
			Error:   "用户名已存在",
		})
		return
	}

	// 加密密码
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{
			Code:    http.StatusInternalServerError,
			Message: "注册失败",
			Error:   "密码加密失败",
		})
		return
	}

	// 创建用户
	user := User{
		Username: req.Username,
		Password: string(hashedPassword),
	}
	if result := db.Create(&user); result.Error != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{
			Code:    http.StatusInternalServerError,
			Message: "注册失败",
			Error:   result.Error.Error(),
		})
		return
	}

	// 创建用户目录
	getUserDir(user.Username)

	c.JSON(http.StatusOK, ApiResponse{
		Code:    http.StatusOK,
		Message: "注册成功",
		Data:    gin.H{"username": user.Username},
	})
}

// login 用户登录
func login(c *gin.Context) {
	var req AuthRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ApiResponse{
			Code:    http.StatusBadRequest,
			Message: "请求参数错误",
			Error:   err.Error(),
		})
		return
	}

	// 查找用户
	var user User
	if result := db.Where("username = ?", req.Username).First(&user); result.Error != nil {
		c.JSON(http.StatusUnauthorized, ApiResponse{
			Code:    http.StatusUnauthorized,
			Message: "登录失败",
			Error:   "用户名或密码错误",
		})
		return
	}

	// 验证密码
	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		c.JSON(http.StatusUnauthorized, ApiResponse{
			Code:    http.StatusUnauthorized,
			Message: "登录失败",
			Error:   "用户名或密码错误",
		})
		return
	}

	// 生成 Token
	token, err := generateToken(&user)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ApiResponse{
			Code:    http.StatusInternalServerError,
			Message: "登录失败",
			Error:   "生成token失败",
		})
		return
	}

	c.JSON(http.StatusOK, ApiResponse{
		Code:    http.StatusOK,
		Message: "登录成功",
		Data: AuthResponse{
			Token:    token,
			Username: user.Username,
		},
	})
}

// getCurrentUser 获取当前登录用户信息
func getCurrentUser(c *gin.Context) {
	username, _ := c.Get("username")
	c.JSON(http.StatusOK, ApiResponse{
		Code:    http.StatusOK,
		Message: "获取成功",
		Data:    gin.H{"username": username},
	})
}

func listFiles(c *gin.Context) {
	username, _ := c.Get("username")
	userDir := getUserDir(username.(string))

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
	username, _ := c.Get("username")
	userDir := getUserDir(username.(string))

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
	username, _ := c.Get("username")
	userDir := getUserDir(username.(string))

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
		f, err := os.Open(filepath.Join(userDir, filename))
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

// serveFile 提供文件下载服务（带认证）
func serveFile(c *gin.Context) {
	username, _ := c.Get("username")
	userDir := getUserDir(username.(string))
	
	filePath := c.Param("filepath")
	// 移除开头的 /
	filePath = strings.TrimPrefix(filePath, "/")
	
	// 安全检查：确保文件路径在用户目录内
	fullPath := filepath.Join(userDir, filePath)
	absPath, _ := filepath.Abs(fullPath)
	absUserDir, _ := filepath.Abs(userDir)
	
	if !strings.HasPrefix(absPath, absUserDir) {
		c.JSON(http.StatusForbidden, ApiResponse{
			Code:    http.StatusForbidden,
			Message: "访问被拒绝",
			Error:   "无权访问该文件",
		})
		return
	}
	
	// 检查文件是否存在
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		c.JSON(http.StatusNotFound, ApiResponse{
			Code:    http.StatusNotFound,
			Message: "文件不存在",
		})
		return
	}
	
	c.File(fullPath)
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
        .auth-input { @apply w-full px-4 py-3 rounded-xl border border-gray-200 focus:border-blue-500 focus:ring-2 focus:ring-blue-200 outline-none transition-all; }
        .auth-btn { @apply w-full py-3 rounded-xl bg-blue-500 text-white font-semibold hover:bg-blue-600 active:scale-[0.98] transition-all shadow-lg shadow-blue-200; }
        .auth-tab { @apply flex-1 py-3 text-center font-medium text-gray-500 border-b-2 border-transparent cursor-pointer transition-all; }
        .auth-tab.active { @apply text-blue-500 border-blue-500; }
    </style>
</head>
<body x-data="app()" x-init="init()" class="min-h-screen flex flex-col antialiased">
    <!-- Notification -->
    <template x-if="notification">
        <div x-transition class="fixed top-6 left-1/2 -translate-x-1/2 z-[100] px-6 py-3 rounded-2xl shadow-2xl font-semibold text-sm flex items-center space-x-2 border glass"
             :class="notification.type === 'success' ? 'border-green-100 text-green-600' : notification.type === 'info' ? 'border-blue-100 text-blue-600' : 'border-red-100 text-red-600'">
            <div class="w-2 h-2 rounded-full" :class="notification.type === 'success' ? 'bg-green-500' : notification.type === 'info' ? 'bg-blue-500' : 'bg-red-500'"></div>
            <span x-text="notification.message"></span>
        </div>
    </template>

    <!-- 登录/注册页面 -->
    <div x-show="!isLoggedIn" x-cloak class="min-h-screen flex items-center justify-center p-6">
        <div class="w-full max-w-md">
            <div class="glass rounded-[2rem] p-8 shadow-2xl">
                <!-- Logo -->
                <div class="text-center mb-8">
                    <div class="w-16 h-16 bg-blue-500 rounded-2xl flex items-center justify-center mx-auto mb-4 shadow-lg shadow-blue-200">
                        <i data-lucide="folder-lock" class="w-8 h-8 text-white"></i>
                    </div>
                    <h1 class="text-2xl font-bold">极简文件服务</h1>
                    <p class="text-gray-500 mt-1">安全、私有的文件存储</p>
                </div>

                <!-- 标签切换 -->
                <div class="flex mb-6">
                    <div @click="authTab = 'login'" class="auth-tab" :class="{ 'active': authTab === 'login' }">登录</div>
                    <div @click="authTab = 'register'" class="auth-tab" :class="{ 'active': authTab === 'register' }">注册</div>
                </div>

                <!-- 登录表单 -->
                <form x-show="authTab === 'login'" @submit.prevent="handleLogin()" class="space-y-4">
                    <div>
                        <label class="block text-sm font-medium text-gray-700 mb-1">用户名</label>
                        <input type="text" x-model="loginForm.username" class="auth-input" placeholder="请输入用户名" required minlength="3">
                    </div>
                    <div>
                        <label class="block text-sm font-medium text-gray-700 mb-1">密码</label>
                        <input type="password" x-model="loginForm.password" class="auth-input" placeholder="请输入密码" required minlength="6">
                    </div>
                    <button type="submit" class="auth-btn" :disabled="isAuthLoading">
                        <span x-show="!isAuthLoading">登录</span>
                        <span x-show="isAuthLoading" class="flex items-center justify-center space-x-2">
                            <i data-lucide="refresh-cw" class="w-4 h-4 animate-spin"></i>
                            <span>登录中...</span>
                        </span>
                    </button>
                </form>

                <!-- 注册表单 -->
                <form x-show="authTab === 'register'" @submit.prevent="handleRegister()" class="space-y-4">
                    <div>
                        <label class="block text-sm font-medium text-gray-700 mb-1">用户名</label>
                        <input type="text" x-model="registerForm.username" class="auth-input" placeholder="3-32位字符" required minlength="3" maxlength="32">
                    </div>
                    <div>
                        <label class="block text-sm font-medium text-gray-700 mb-1">密码</label>
                        <input type="password" x-model="registerForm.password" class="auth-input" placeholder="至少6位字符" required minlength="6">
                    </div>
                    <div>
                        <label class="block text-sm font-medium text-gray-700 mb-1">确认密码</label>
                        <input type="password" x-model="registerForm.confirmPassword" class="auth-input" placeholder="再次输入密码" required minlength="6">
                    </div>
                    <button type="submit" class="auth-btn" :disabled="isAuthLoading">
                        <span x-show="!isAuthLoading">注册</span>
                        <span x-show="isAuthLoading" class="flex items-center justify-center space-x-2">
                            <i data-lucide="refresh-cw" class="w-4 h-4 animate-spin"></i>
                            <span>注册中...</span>
                        </span>
                    </button>
                </form>
            </div>
        </div>
    </div>

    <!-- 主应用页面 -->
    <template x-if="isLoggedIn">
        <div class="min-h-screen flex flex-col">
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
                        <div class="flex items-center space-x-2 text-sm text-gray-600">
                            <i data-lucide="user" class="w-4 h-4"></i>
                            <span x-text="currentUser"></span>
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
                                                <p class="text-sm">拖拽文件到上方区域开始上传</p>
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
        </div>
    </template>

    <script>
        function app() {
            return {
                // 认证相关
                isLoggedIn: false,
                currentUser: '',
                authTab: 'login',
                isAuthLoading: false,
                loginForm: { username: '', password: '' },
                registerForm: { username: '', password: '', confirmPassword: '' },
                token: localStorage.getItem('token') || '',

                // 文件相关
                files: [],
                selectedFiles: [],
                isLoading: false,
                isUploading: false,
                isCompressing: false,
                dragActive: false,
                compressOnUpload: false,
                notification: null,

                async init() {
                    // 检查本地存储的token
                    if (this.token) {
                        // 验证token有效性
                        try {
                            const res = await fetch('/api/me', {
                                headers: { 'Authorization': 'Bearer ' + this.token }
                            });
                            if (res.ok) {
                                const data = await res.json();
                                this.currentUser = data.data.username;
                                this.isLoggedIn = true;
                                this.fetchFiles();
                            } else {
                                // token无效，清除
                                this.logout();
                            }
                        } catch (e) {
                            this.logout();
                        }
                    }
                    setTimeout(() => lucide.createIcons(), 100);
                },

                showNotification(message, type = 'success') {
                    this.notification = { message, type };
                    setTimeout(() => this.notification = null, 3000);
                },

                // 登录
                async handleLogin() {
                    this.isAuthLoading = true;
                    try {
                        const res = await fetch('/api/auth/login', {
                            method: 'POST',
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify(this.loginForm)
                        });
                        const data = await res.json();
                        if (res.ok) {
                            this.token = data.data.token;
                            this.currentUser = data.data.username;
                            localStorage.setItem('token', this.token);
                            this.isLoggedIn = true;
                            this.loginForm = { username: '', password: '' };
                            this.showNotification('登录成功', 'success');
                            this.fetchFiles();
                        } else {
                            this.showNotification(data.error || '登录失败', 'error');
                        }
                    } catch (e) {
                        this.showNotification('网络错误', 'error');
                    } finally {
                        this.isAuthLoading = false;
                    }
                },

                // 注册
                async handleRegister() {
                    if (this.registerForm.password !== this.registerForm.confirmPassword) {
                        this.showNotification('两次输入的密码不一致', 'error');
                        return;
                    }
                    this.isAuthLoading = true;
                    try {
                        const res = await fetch('/api/auth/register', {
                            method: 'POST',
                            headers: { 'Content-Type': 'application/json' },
                            body: JSON.stringify({
                                username: this.registerForm.username,
                                password: this.registerForm.password
                            })
                        });
                        const data = await res.json();
                        if (res.ok) {
                            this.showNotification('注册成功，请登录', 'success');
                            this.authTab = 'login';
                            this.loginForm.username = this.registerForm.username;
                            this.registerForm = { username: '', password: '', confirmPassword: '' };
                        } else {
                            this.showNotification(data.error || '注册失败', 'error');
                        }
                    } catch (e) {
                        this.showNotification('网络错误', 'error');
                    } finally {
                        this.isAuthLoading = false;
                    }
                },

                // 退出登录
                logout() {
                    this.token = '';
                    this.currentUser = '';
                    this.isLoggedIn = false;
                    this.files = [];
                    localStorage.removeItem('token');
                    this.showNotification('已退出登录', 'info');
                },

                // 获取文件列表
                async fetchFiles() {
                    this.isLoading = true;
                    try {
                        const res = await fetch('/api/files', {
                            headers: { 'Authorization': 'Bearer ' + this.token }
                        });
                        if (res.status === 401) {
                            this.logout();
                            this.showNotification('登录已过期，请重新登录', 'error');
                            return;
                        }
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
                        const res = await fetch('/api/upload', {
                            method: 'POST',
                            headers: { 'Authorization': 'Bearer ' + this.token },
                            body: formData
                        });
                        if (res.status === 401) {
                            this.logout();
                            this.showNotification('登录已过期，请重新登录', 'error');
                            return;
                        }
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
                            headers: {
                                'Content-Type': 'application/json',
                                'Authorization': 'Bearer ' + this.token
                            },
                            body: JSON.stringify({ files: this.selectedFiles })
                        });
                        if (res.status === 401) {
                            this.logout();
                            this.showNotification('登录已过期，请重新登录', 'error');
                            return;
                        }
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
