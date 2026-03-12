package main

import (
	"archive/zip"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

var serveDir string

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

	// Serve static files from web/dist directory
	staticDir := os.Getenv("STATIC_DIR")
	if staticDir == "" {
		staticDir = "./web/dist"
	}
	
	// Check if static directory exists
	if _, err := os.Stat(staticDir); err == nil {
		// Serve static files
		r.Static("/assets", filepath.Join(staticDir, "assets"))
		r.StaticFile("/vite.svg", filepath.Join(staticDir, "vite.svg"))
		
		// Serve index.html for root path and all non-API routes
		r.GET("/", func(c *gin.Context) {
			c.File(filepath.Join(staticDir, "index.html"))
		})
		
		// Fallback for SPA routes
		r.NoRoute(func(c *gin.Context) {
			path := c.Request.URL.Path
			// Don't fallback for API and fs routes
			if len(path) > 4 && (path[:4] == "/api" || path[:3] == "/fs") {
				c.JSON(http.StatusNotFound, gin.H{"error": "Not found"})
				return
			}
			c.File(filepath.Join(staticDir, "index.html"))
		})
	} else {
		log.Printf("Warning: Static directory %s not found, serving fallback message", staticDir)
		r.GET("/", func(c *gin.Context) {
			c.String(http.StatusOK, "Frontend not built. Please run 'npm run build' in the web directory.")
		})
	}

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
		c.JSON(http.StatusOK, ApiResponse{Code: 200, Message: "文件已压缩并上传成功"})
		return
	}

	for _, file := range files {
		dst := filepath.Join(serveDir, filepath.Base(file.Filename))
		c.SaveUploadedFile(file, dst)
	}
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
