export function renderUploadZone(): string {
  return `
    <div id="upload-zone-container">
      <div @dragover.prevent="dragActive = true" @dragleave.prevent="dragActive = false" @drop.prevent="handleDrop($event)"
           onclick="document.getElementById('fileInput').click()"
           class="relative group cursor-pointer transition-all duration-500 rounded-[2.5rem] border-2 border-dashed flex flex-col items-center justify-center p-12 space-y-6"
           :class="dragActive ? 'border-blue-500 bg-blue-50/50 scale-[1.01]' : 'border-black/[0.05] hover:border-black/[0.1] bg-white/50'">
        
        <input type="file" id="fileInput" multiple class="hidden" @change="handleUpload($event.target.files); $event.target.value = ''">
        
        <div class="w-20 h-20 bg-blue-500/10 rounded-[2rem] flex items-center justify-center group-hover:scale-110 transition-transform duration-500 pointer-events-none">
          <i data-lucide="upload-cloud" class="w-10 h-10 text-blue-500"></i>
        </div>
        <div class="text-center space-y-2 pointer-events-none">
          <p class="text-2xl font-bold tracking-tight" x-text="isUploading ? '正在上传...' : '点击或拖拽文件到此处'"></p>
          <p class="text-slate-400 font-medium">支持单文件或多文件上传</p>
        </div>

        <div class="flex items-center space-x-3 bg-white px-5 py-3 rounded-2xl shadow-sm border border-black/[0.05] hover:shadow-md transition-shadow relative z-10"
             onclick="event.stopPropagation(); window.app().toggleCompressOnUpload()">
          <div class="w-5 h-5 rounded flex items-center justify-center transition-colors duration-200 pointer-events-none"
               :class="compressOnUpload ? 'bg-blue-500 text-white' : 'bg-white border border-slate-300'">
            <i data-lucide="check" class="w-3 h-3" x-show="compressOnUpload"></i>
          </div>
          <span class="text-sm font-medium pointer-events-none">上传多个文件时自动压缩为 ZIP</span>
        </div>
      </div>
    </div>
  `
}
