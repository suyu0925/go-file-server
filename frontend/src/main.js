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
            const sizes = ['B', 'KB', 'MB', 'GB'];
            const i = Math.floor(Math.log(bytes) / Math.log(k));
            return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
        },

        formatDate(dateStr) {
            const date = new Date(dateStr);
            return date.toLocaleDateString('zh-CN', {
                year: 'numeric',
                month: '2-digit',
                day: '2-digit',
                hour: '2-digit',
                minute: '2-digit'
            });
        }
    };
}

window.app = app;
