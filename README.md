# Go 文件服务 (File Server)

一个简洁、现代的 Go 语言开发的文件服务应用，支持目录浏览、拖拽上传、多文件选择压缩下载。采用全栈容器化架构，支持一键部署。

## 🛠 技术栈
- **All-in-One**: Go 1.25 + Gin Web Framework
- **Frontend**: Alpine.js + Tailwind CSS (CDN) + Lucide Icons (CDN)
- **Deployment**: Docker (Single stage build) + Docker Compose

## 🚀 启动指南 (How to Run)
1. 确保已安装并启动 Docker Desktop。
2. 在项目根目录执行以下命令：
   ```bash
   docker compose up --build
   ```
3. 等待容器构建并启动完成。

## 🔗 服务地址 (Services)
- **Web UI**: [http://localhost:8207](http://localhost:8207)
- **API 健康检查**: [http://localhost:8207/health](http://localhost:8207/health)
- **文件直链访问**: `http://localhost:8207/fs/{filename}`

## ✨ 核心功能
- **真正的单文件应用**: 所有的前后端逻辑都集成在 `main.go` 中，极简且易于维护。
- **现代化 UI**: 遵循 Apple 设计规范，具备毛玻璃效果、流畅动效及大标题导航。
- **拖拽上传**: 全局拖拽支持，可选择在上传多个文件时自动压缩为 `.zip`。
- **文件管理**: 支持多选文件一键压缩归档、文件预览（新窗口）及一键下载。
- **全响应式布局**: 适配从移动端到 4K 宽屏的所有显示设备，无横向滚动条。

---

## 🐳 Docker 镜像源配置 (Docker Registry Configuration)

### 推荐配置
本项项目在 `Dockerfile` 中已集成国内镜像源以加速构建：

#### 1. Docker 基础镜像
- 构建/运行: `golang:1.25-alpine` + `alpine:latest`

#### 2. Go 代理配置
构建过程中已自动配置 GOPROXY：
```dockerfile
RUN go env -w GOPROXY=https://goproxy.cn,direct
```

#### 3. 构建加速
- 采用单阶段构建或轻量级多阶段构建，最终生成的 Docker 镜像极小。

---

## 🧪 测试说明
- **上传测试**: 启动后，直接将本地文件拖入页面中心的虚线区域。
- **压缩测试**: 勾选列表中的多个文件，底部会弹出悬浮操作栏，点击“压缩并归档”。
- **自适应测试**: 尝试缩放浏览器窗口，观察表格列的自动隐藏与文件名截断效果。
